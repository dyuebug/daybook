package backend

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
	"daybook/internal/apierror"
)

type notification struct {
	ID            string `json:"id"`
	Revision      int64  `json:"revision"`
	Module        string `json:"module"`
	Title         string `json:"title"`
	Detail        string `json:"detail"`
	At            int64  `json:"at"`
	State         string `json:"state"`
	Channel       string `json:"channel"`
	Attempts      int    `json:"attempts,omitempty"`
	RetryAt       int64  `json:"retryAt,omitempty"`
	Read          bool   `json:"read"`
	Pending       bool   `json:"pending"`
	Until         int64  `json:"until"`
	Route         string `json:"route"`
	TaskID        int64  `json:"taskId,omitempty"`
	TaskVersion   int64  `json:"taskVersion,omitempty"`
	Archived      bool   `json:"archived,omitempty"`
	AlertID       int64  `json:"alertId,omitempty"`
	AlertRevision int64  `json:"alertRevision,omitempty"`
	HabitID       int64  `json:"habitId,omitempty"`
	EventID       int64  `json:"eventId,omitempty"`
	OriginalKey   string `json:"originalKey,omitempty"`
	CountdownID   int64  `json:"countdownId,omitempty"`
	NoteID        int64  `json:"noteId,omitempty"`
	Date          string `json:"date,omitempty"`
	habitNotice   int64
}

type notificationChange struct {
	Instance, Action, ID string
	Revision, Minutes    int64
}

func (c notificationChange) valid() bool {
	if c.Action == "readAll" {
		return c.ID == "" && c.Revision == 0 && c.Minutes == 0
	}
	if c.ID == "" || c.Revision < 1 {
		return false
	}
	if c.Action == "snooze" {
		return c.Minutes >= 1 && c.Minutes <= 1440
	}
	return c.Minutes == 0 && (c.Action == "read" || c.Action == "unread" || c.Action == "delete")
}

func (a *App) notificationsHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !a.local {
		apierror.Reply(w, 403, apierror.Forbidden, "通知中心仅限本机")
		return
	}
	var c notificationChange
	if r.Method == http.MethodPost && (webapi.Decode(w, r, &c) != nil || !c.valid()) {
		apierror.Reply(w, 400, apierror.Invalid, "请检查通知操作、版本与延后时长")
		return
	}
	unavailable := func() { apierror.Reply(w, 503, apierror.Unavailable, "通知暂不可用，请刷新核对") }
	now := time.Now()
	instance := storage.Pref(a.db, "tasks.instance")
	if instance == "" {
		unavailable()
		return
	}
	if c.Action != "" && c.Instance != instance {
		apierror.Reply(w, 409, apierror.InstanceConflict, "数据实例已变化，请刷新")
		return
	}
	items := a.notificationSnapshots(instance, now)
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		unavailable()
		return
	}
	defer tx.Rollback()
	var current string
	if tx.QueryRow("SELECT value FROM prefs WHERE key='tasks.instance'").Scan(&current) != nil {
		unavailable()
		return
	}
	if current != instance {
		apierror.Reply(w, 409, apierror.InstanceConflict, "数据实例已变化，请刷新")
		return
	}
	for _, source := range []func(*sql.Tx) ([]notification, error){taskNotifications, habitNotifications, deliveryNotifications, calendarNotifications, automationNotifications} {
		group, err := source(tx)
		if err != nil {
			unavailable()
			return
		}
		items = append(items, group...)
	}
	items, err = applyNotificationMarks(tx, items, now.Unix())
	if err != nil {
		unavailable()
		return
	}
	if c.Action != "" {
		found := c.Action == "readAll"
		for i := range items {
			n := &items[i]
			if c.Action == "readAll" {
				if n.Read || n.Until > now.Unix() {
					continue
				}
			} else {
				if c.ID != n.ID {
					continue
				}
				if c.Revision != n.Revision {
					break
				}
				found = true
			}
			if err = n.update(tx, c, now.Unix()); err != nil {
				unavailable()
				return
			}
			if c.Action == "delete" {
				items = append(items[:i], items[i+1:]...)
				break
			}
		}
		if !found {
			apierror.Reply(w, 409, apierror.VersionConflict, "通知已变化或不再可用，请先刷新")
			return
		}
	}
	if tx.Commit() != nil {
		unavailable()
		return
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].At > items[j].At })
	webapi.Reply(w, map[string]any{"instance": instance, "items": items})
}

// 只查本次投影中的标记。投递状态变化后使用新键，避免已读的排队记录吞掉失败通知。
func applyNotificationMarks(tx *sql.Tx, items []notification, now int64) ([]notification, error) {
	ids := make([]string, len(items))
	for i, n := range items {
		ids[i] = n.ID
	}
	raw, _ := json.Marshal(ids)
	rows, err := tx.Query(`SELECT id,is_read,deleted,until_at,revision FROM notification_marks WHERE id IN (SELECT value FROM json_each(?))`, string(raw))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type mark struct {
		read, deleted   bool
		until, revision int64
	}
	marks := map[string]mark{}
	for rows.Next() {
		var m mark
		var id string
		if err = rows.Scan(&id, &m.read, &m.deleted, &m.until, &m.revision); err != nil {
			return nil, err
		}
		marks[id] = m
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	out := make([]notification, 0, len(items))
	for _, n := range items {
		n.setRevision(marks[n.ID].revision)
		if n.Attempts == 0 || (n.State != "pending" && !(n.Module == "automation" && n.State == "failed")) {
			n.RetryAt = 0
		}
		if n.Channel == "" {
			n.Channel = "local"
		}
		if n.State == "failed" || n.State == "unknown" {
			n.Pending = true
		}
		if n.State == "cancelled" || n.State == "expired" || n.State == "pending" || n.State == "sending" {
			n.Read = true
		}
		if m, ok := marks[n.ID]; ok {
			if m.deleted {
				continue
			}
			if !n.nativeRead() {
				n.Read = m.read
			}
			if m.until > now {
				n.Until = m.until
			} else if m.until != 0 {
				n.Read = false
			}
		}
		if n.habitNotice != 0 {
			n.Pending = n.State == "sent" && !n.Archived && !n.Read
		}
		out = append(out, n)
	}
	return out, nil
}

func (n notification) nativeRead() bool {
	return n.State == "sent" && (n.AlertID != 0 || n.habitNotice != 0 && !n.Archived)
}

func (n *notification) setRevision(mark int64) {
	n.Revision = 1 + n.AlertRevision + mark
	// 习惯原入口可直接从未读变已读，表中没有独立版本号。
	// 每个中心版本依次保留未读、已读、归档三种状态。归档后只使用中心标记。
	if n.habitNotice != 0 {
		n.Revision += 2 * mark
		if n.Archived {
			n.Revision += 2
		} else if n.Read {
			n.Revision++
		}
	}
}

func (n *notification) update(tx *sql.Tx, c notificationChange, now int64) error {
	n.Read = c.Action != "unread"
	n.Until = 0
	if c.Action == "snooze" {
		n.Until = now + c.Minutes*60
	}
	// 仅同步已有站内已读位。绝不改变投递队列、任务排期或微信回执。
	if n.nativeRead() && n.AlertID != 0 {
		if _, err := tx.Exec("UPDATE task_alerts SET is_read=?,revision=revision+1 WHERE id=?", n.Read, n.AlertID); err != nil {
			return err
		}
		n.AlertRevision++
	}
	if n.nativeRead() && n.habitNotice != 0 {
		n.Pending = !n.Read
		state := "read"
		if !n.Read {
			state = "unread"
		}
		if _, err := tx.Exec("UPDATE habit_notices SET state=? WHERE id=?", state, n.habitNotice); err != nil {
			return err
		}
	}
	var mark int64
	err := tx.QueryRow(`INSERT INTO notification_marks(id,is_read,deleted,until_at,revision) VALUES(?,?,?,?,1)
 ON CONFLICT(id) DO UPDATE SET is_read=excluded.is_read, deleted=excluded.deleted, until_at=excluded.until_at,revision=revision+1
 RETURNING revision`, n.ID, n.Read, c.Action == "delete", n.Until).Scan(&mark)
	if err != nil {
		return err
	}
	n.setRevision(mark)
	return nil
}
