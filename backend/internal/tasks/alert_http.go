package tasks

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"time"

	"daybook/backend/internal/webapi"
)

type alertItem struct {
	ID        int64  `json:"id"`
	TaskID    int64  `json:"taskId"`
	Version   int64  `json:"version"`
	Revision  int64  `json:"revision"`
	Title     string `json:"title"`
	Kind      string `json:"kind"`
	Minutes   int    `json:"minutes"`
	At        int64  `json:"at"`
	SentAt    int64  `json:"sentAt"`
	Date      string `json:"date"`
	Time      string `json:"time"`
	State     string `json:"state"`
	Read      bool   `json:"read"`
	Dismissed bool   `json:"dismissed"`
	Snoozed   bool   `json:"snoozed"`
	Reason    string `json:"reason"`
}

type alertPage struct {
	Medicines []medicineNotice `json:"medicines,omitempty"`
	Habits    []HabitNotice    `json:"habits,omitempty"`
	Focus     *FocusArrival    `json:"focus,omitempty"`
	Items     []alertItem      `json:"items"`
	Instance  string           `json:"instance"`
	Version   int64            `json:"version"`
	Timezone  string           `json:"timezone"`
	NowUnix   int64            `json:"nowUnix"`
}

func (a alertItem) group() int {
	switch {
	case a.State == "sent" && !a.Read:
		return 0
	case a.State == "sent":
		return 1
	case a.State == "failed":
		return 2
	default:
		return 3
	}
}

func alertGet(db *sql.DB, id int64, unreadOnly bool) (any, error) {
	result, err := transaction(db, func(tx *sql.Tx) (alertPage, error) {
		page := alertPage{Items: []alertItem{}, NowUnix: time.Now().Unix()}
		loc, err := Location(tx)
		if err != nil {
			return page, err
		}
		page.Timezone = loc.String()
		if page.Instance, err = instanceID(tx); err != nil {
			return page, err
		}
		q := `SELECT a.id,a.record_id,m.version,a.revision,r.title,a.kind,a.minutes,a.fire_at,a.sent_at,
          a.state,a.is_read,a.dismissed,a.snoozed,a.reason,a.dirty,m.due_date,m.due_time
          FROM task_alerts a`
		if id == 0 && unreadOnly {
			q += " INDEXED BY task_alerts_unread"
		}
		q += ` JOIN task_meta m ON a.record_id=m.record_id
          JOIN records r ON r.id=a.record_id WHERE a.enabled=1`
		var args []any
		if id == 0 {
			q += ` AND a.dismissed=0 AND a.state<>'cancelled' AND m.status<>'done'
              AND m.deleted_at IS NULL AND m.archived_at IS NULL`
			if unreadOnly {
				q += " AND a.state='sent' AND a.is_read=0"
			}
		} else {
			if err = tx.QueryRow("SELECT version FROM task_meta WHERE record_id=?", id).Scan(&page.Version); err == sql.ErrNoRows {
				return page, ErrNotFound
			}
			if err != nil {
				return page, err
			}
			q += " AND a.record_id=?"
			args = append(args, id)
		}
		if id == 0 && unreadOnly {
			q += " ORDER BY a.sent_at DESC,a.fire_at,a.id"
		}
		rows, err := tx.Query(q, args...)
		if err != nil {
			return page, err
		}
		defer rows.Close()
		for rows.Next() {
			var item alertItem
			var dirty bool
			var date, clock string
			if err = rows.Scan(&item.ID, &item.TaskID, &item.Version, &item.Revision, &item.Title, &item.Kind, &item.Minutes,
				&item.At, &item.SentAt, &item.State, &item.Read, &item.Dismissed, &item.Snoozed, &item.Reason, &dirty, &date, &clock); err != nil {
				return page, err
			}
			// 改期后立即完成任务可能留下 fire_at=0 的暂停定义。按当前排期
			// 展示这类相对提醒，不改变已发送、固定或临时延后的实际时刻。
			if dirty || (item.State == "cancelled" && item.Kind == "relative" && !item.Snoozed && date != "") {
				if item.At, err = relativeAt(date, clock, item.Minutes, loc); err != nil {
					// 等到调度事务确认失败后才显示延后或关闭操作。
					item.Reason = "时区变更后等待重新核对时间"
					page.Items = append(page.Items, item)
					continue
				}
			}
			if item.State == "cancelled" && date == "" && item.Kind == "relative" {
				item.Reason = "已暂停，重新设置截止日期后恢复"
			} else if item.State != "failed" || item.At != 0 {
				at := time.Unix(item.At, 0).In(loc)
				item.Date, item.Time = at.Format(time.DateOnly), at.Format("15:04")
			}
			page.Items = append(page.Items, item)
		}
		// 非轮询列表需要按投影后的时间排序，数据库里的 fire_at 可能尚未重算。
		if id != 0 || !unreadOnly {
			sort.Slice(page.Items, func(i, j int) bool {
				a, b := &page.Items[i], &page.Items[j]
				if ga, gb := a.group(), b.group(); ga != gb {
					return ga < gb
				}
				if a.SentAt != b.SentAt {
					return a.SentAt > b.SentAt
				}
				if a.At != b.At {
					return a.At < b.At
				}
				return a.ID < b.ID
			})
		}
		if err := rows.Err(); err != nil {
			return page, err
		}
		if id == 0 {
			page.Habits, err = HabitNotices(tx)
			if err == nil {
				page.Medicines, err = medicineNotices(tx, time.Unix(page.NowUnix, 0).In(loc))
			}
		}
		return page, err
	})
	if err == nil && id == 0 {
		result.Focus, err = FocusNotice(db)
	}
	return result, err
}

type alertRequest struct {
	Instance  string `json:"instance"`
	RequestID string `json:"requestId"`
	Version   int64  `json:"version"`
	Action    string `json:"action"`
	AlertID   int64  `json:"alertId"`
	Revision  int64  `json:"revision"`
	Kind      string `json:"kind"`
	Minutes   int    `json:"minutes"`
	Date      string `json:"date"`
	Time      string `json:"time"`
}

type alertResult struct {
	ID      int64 `json:"id"`
	Version int64 `json:"version"`
	OK      bool  `json:"ok"`
}

func alertPost(db *sql.DB, w http.ResponseWriter, r *http.Request, id int64) (any, error) {
	var a alertRequest
	if err := webapi.Decode(w, r, &a); err != nil {
		return nil, fmt.Errorf("%w：%s", ErrInvalid, err)
	}
	if a.Version < 1 || a.Instance == "" || !requestKey.MatchString(a.RequestID) {
		return nil, ErrInvalid
	}
	raw, err := json.Marshal([]any{"alerts", id, a})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return transaction(db, func(tx *sql.Tx) (alertResult, error) {
		res := alertResult{OK: true, Version: a.Version, ID: a.AlertID}
		if err := checkInstance(tx, a.Instance); err != nil {
			return res, err
		}
		var seen []byte
		err := tx.QueryRow("SELECT fingerprint,result_id,result_version FROM task_requests WHERE request_id=?", a.RequestID).Scan(&seen, &res.ID, &res.Version)
		if err == nil {
			if !bytes.Equal(seen, sum[:]) {
				return res, ErrConflict
			}
			return res, nil
		}
		if err != sql.ErrNoRows {
			return res, err
		}
		if err = a.apply(tx, id, &res); err != nil {
			return res, err
		}
		_, err = tx.Exec("INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES(?,?,?,?)", a.RequestID, sum[:], res.ID, res.Version)
		return res, err
	})
}

func (a alertRequest) apply(tx *sql.Tx, id int64, res *alertResult) error {
	if a.Action == "add" {
		if a.AlertID != 0 || a.Revision != 0 || id == 0 {
			return ErrInvalid
		}
	} else {
		if a.AlertID <= 0 || a.Revision <= 0 || a.Kind != "" || a.Date != "" || a.Time != "" ||
			(a.Action != "snooze" && a.Minutes != 0) {
			return ErrInvalid
		}
		var owner, revision int64
		err := tx.QueryRow("SELECT record_id,revision FROM task_alerts WHERE id=? AND enabled=1", a.AlertID).Scan(&owner, &revision)
		if err == sql.ErrNoRows || (err == nil && id != 0 && id != owner) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if revision != a.Revision {
			return fmt.Errorf("%w：提醒已更新，请刷新后重试", ErrConflict)
		}
		id = owner
	}
	var version int64
	var date, clock string
	err := tx.QueryRow(`SELECT version,due_date,due_time FROM task_meta WHERE record_id=?
      AND deleted_at IS NULL AND archived_at IS NULL AND status<>'done'`, id).Scan(&version, &date, &clock)
	if err == sql.ErrNoRows {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if version != a.Version {
		return ErrConflict
	}
	switch a.Action {
	case "add":
		res.ID, err = a.add(tx, id, date, clock)
	case "cancel":
		err = checkChange(tx.Exec(`UPDATE task_alerts SET state='cancelled',revision=revision+1,enabled=0,dirty=0 WHERE id=?`, a.AlertID))
	case "read":
		return checkChange(tx.Exec(`UPDATE task_alerts SET is_read=1,revision=revision+1 WHERE id=? AND state='sent' AND dismissed=0`, a.AlertID))
	case "dismiss":
		return checkChange(tx.Exec(`UPDATE task_alerts SET is_read=1,dismissed=1,revision=revision+1
          WHERE id=? AND state IN ('sent','failed') AND dismissed=0`, a.AlertID))
	case "snooze":
		if a.Minutes < 1 || a.Minutes > 10080 {
			return ErrInvalid
		}
		return checkChange(tx.Exec(`UPDATE task_alerts SET state='pending',snoozed=1,fire_at=unixepoch()+?,sent_at=0,
          dirty=0,is_read=0,dismissed=0,reason='',revision=revision+1
          WHERE id=? AND state IN ('sent','failed') AND dismissed=0`, a.Minutes*60, a.AlertID))
	default:
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	res.Version++
	if err = checkChange(tx.Exec("UPDATE task_meta SET version=version+1 WHERE record_id=? AND version=?", id, version)); err != nil {
		return err
	}
	return checkChange(tx.Exec("UPDATE records SET updated=unixepoch() WHERE id=?", id))
}

func (a alertRequest) add(tx *sql.Tx, id int64, date, clock string) (int64, error) {
	loc, err := Location(tx)
	if err != nil {
		return 0, err
	}
	var fixed, at int64
	switch a.Kind {
	case "relative":
		if a.Minutes < 0 || a.Minutes > 525600 || a.Date != "" || a.Time != "" {
			return 0, ErrInvalid
		}
		at, err = relativeAt(date, clock, a.Minutes, loc)
		if err != nil {
			return 0, err
		}
	case "fixed":
		if a.Minutes != 0 {
			return 0, ErrInvalid
		}
		point, err := TimePoint(a.Date, a.Time, loc)
		if err != nil {
			return 0, err
		}
		fixed, at = point.Unix(), point.Unix()
	default:
		return 0, ErrInvalid
	}
	var newID int64
	err = tx.QueryRow(`INSERT INTO task_alerts(record_id,kind,minutes,fixed_at,fire_at,state)
       SELECT ?1,?2,?3,?4,?5,'pending' WHERE (SELECT count(*) FROM task_alerts WHERE record_id=?1 AND enabled=1)<32
       ON CONFLICT DO NOTHING RETURNING id`, id, a.Kind, a.Minutes, fixed, at).Scan(&newID)
	if err == sql.ErrNoRows {
		return 0, fmt.Errorf("%w：相同提醒已存在或已达到 32 个提醒上限", ErrInvalid)
	}
	return newID, err
}
