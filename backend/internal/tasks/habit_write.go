package tasks

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

type habitRequest struct {
	EventID    int64     `json:"eventId,omitempty"`
	Metric     string    `json:"metric,omitempty"`
	Mode       string    `json:"mode,omitempty"`
	ValidFrom  string    `json:"validFrom,omitempty"`
	OccurredAt string    `json:"occurredAt,omitempty"`
	Instance   string    `json:"instance"`
	RequestID  string    `json:"requestId"`
	ID         int64     `json:"id"`
	Version    int64     `json:"version"`
	Action     string    `json:"action"`
	Date       string    `json:"date"`
	Habit      *habitDef `json:"habit"`
	Amount     *float64  `json:"amount"`
	Note       *string   `json:"note"`
	DetailID   *int64    `json:"detailId,omitempty"`
	Offset     int       `json:"offset,omitempty"`
	Home       bool      `json:"home,omitempty"`
}

func (r habitRequest) save(tx *sql.Tx, now time.Time) (int64, error) {
	if r.Instance == "" || !requestKey.MatchString(r.RequestID) {
		return 0, ErrInvalid
	}
	// habitHTTP 已在同一事务内核对实例，写请求还必须携带非空实例号。
	// 首页、详情选择和历史页只改变响应投影，不参与请求去重。
	r.DetailID, r.Offset, r.Home = nil, 0, false
	raw, err := json.Marshal(r)
	if err != nil {
		return 0, err
	}
	sum := sha256.Sum256(append([]byte("habits:"), raw...))
	var seen []byte
	var id int64
	err = tx.QueryRow("SELECT fingerprint,result_id FROM task_requests WHERE request_id=?", r.RequestID).Scan(&seen, &id)
	if err == nil {
		if !bytes.Equal(seen, sum[:]) {
			return 0, ErrConflict
		}
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	if (r.Action == "create" || r.Action == "update") != (r.Habit != nil) {
		return 0, ErrInvalid
	}
	if err = r.validateAction(); err != nil {
		return 0, err
	}
	if r.Action == "create" {
		if r.ID != 0 || r.Version != 0 {
			return 0, ErrInvalid
		}
		id, err = r.Habit.write(tx, nil, now)
	} else if r.ID <= 0 {
		return 0, ErrInvalid
	} else if r.Action == "read" || r.Action == "dismiss" {
		id = r.ID
		state := "read"
		if r.Action == "dismiss" {
			state = "dismissed"
		}
		err = checkChange(tx.Exec("UPDATE habit_notices SET state=? WHERE id=? AND state='unread'", state, id))
	} else {
		list, e := readHabitForWrite(tx, r.ID, r.Action, r.Date)
		if e != nil {
			return 0, e
		}
		if len(list) == 0 {
			return 0, ErrNotFound
		}
		h := list[0]
		if r.Version != h.Version {
			return 0, fmt.Errorf("%w：习惯已更新，请刷新再操作", ErrConflict)
		}
		id = h.ID
		err = h.apply(tx, r, now)
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec("INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES(?,?,?,0)", r.RequestID, sum[:], id)
	return id, err
}

func readHabitForWrite(tx *sql.Tx, id int64, action, date string) ([]*habit, error) {
	if id <= 0 {
		return nil, ErrInvalid
	}
	// 修改定义及归档需要知道已有打卡的日期边界。单日操作只需读当天的数量和备注。
	opt := habitRead{}
	if eventAction(action) {
		opt.entryDate = date
	}
	return readHabitData(tx, id, opt)
}

func (h *habit) apply(tx *sql.Tx, r habitRequest, now time.Time) error {
	if h.Deleted {
		if r.Action != "undelete" {
			return ErrNotFound
		}
		return checkChange(tx.Exec("UPDATE habit_meta SET deleted_at=NULL,version=version+1,remind_from=? WHERE record_id=?", now.Unix(), h.ID))
	}
	if h.Archived && r.Action != "restore" && r.Action != "delete" {
		return habitInvalid("请先恢复已归档的习惯")
	}
	switch r.Action {
	case "update":
		_, err := r.Habit.write(tx, h, now)
		return err
	case "archive", "restore":
		if r.Action == "restore" && !h.Archived {
			return ErrConflict
		}
		if h.Paused {
			return habitInvalid("请先结束暂停")
		}
		return h.archive(tx, now, false)
	case "pause", "resume":
		if h.Paused != (r.Action == "resume") {
			return ErrConflict
		}
		return h.archive(tx, now, true)
	case "link", "unlink":
		return h.changeLink(tx, r, now)
	case "delete":
		return softDeleteHabit(tx, h.ID, h.Version, now)
	case "up", "down":
		return h.move(tx, r.Action == "up")
	case "check", "set", "cancel", "confirm", "skip", "editEvent", "revokeEvent":
		return h.check(tx, r, now)
	}
	return ErrInvalid
}

func (d *habitDef) write(tx *sql.Tx, h *habit, now time.Time) (int64, error) {
	if err := d.validate(tx, h); err != nil {
		return 0, err
	}
	var id int64
	var err error
	if h == nil {
		err = tx.QueryRow(`INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
  VALUES('habit',?,?,'',?,'',0,0,0,0,0,?) RETURNING id`, d.Name, d.StartDate, d.Description, now.Unix()).Scan(&id)
	} else {
		id = h.ID
		for day := range h.entries {
			if day < d.StartDate || d.EndDate != "" && day > d.EndDate {
				return 0, habitInvalid("习惯周期不能排除已有打卡")
			}
		}
		// 保留旧版独立设置的外部渠道提醒及标签。
		err = checkChange(tx.Exec("UPDATE records SET title=?,date=?,body=?,updated=? WHERE id=? AND kind='habit'", d.Name, d.StartDate, d.Description, now.Unix(), id))
	}
	if err != nil {
		return 0, err
	}
	reminders, _ := json.Marshal(d.Reminders)
	err = checkChange(tx.Exec(`UPDATE habit_meta SET icon=?,color=?,task_id=nullif(?,0),reminders=?,
 category=?,pinned=?,step=?,end_date=?,remind_from=CASE WHEN reminders<>? THEN ? ELSE remind_from END WHERE record_id=?`, d.Icon, d.Color, d.TaskID, string(reminders), d.Category, d.Pinned, habitUnits(d.Step), d.EndDate, string(reminders), now.Truncate(time.Minute).Unix(), id))
	if err != nil {
		return 0, err
	}
	if err := d.Goal.save(tx, h, id, habitISO(now)); err != nil {
		return 0, err
	}
	if h == nil {
		return id, nil
	}
	if d.StartDate != h.StartDate || d.EndDate != h.EndDate || !d.Goal.same(h.Goal) {
		from := habitISO(now)
		if d.StartDate < h.StartDate {
			from = min(from, d.StartDate)
		}
		if h.EndDate != "" && (d.EndDate == "" || d.EndDate > h.EndDate) {
			from = min(from, h.EndDate)
		}
		if err := refreshLinkedPlan(tx, id, from, now); err != nil {
			return 0, err
		}
	}
	// 同一时刻只投递一次。修改其他时刻时保留仍符合计划的未读项。
	_, err = tx.Exec(`UPDATE habit_notices AS hn SET state='cancelled'
 WHERE hn.record_id=? AND hn.state='unread' AND (hn.date<? OR NOT EXISTS(
 SELECT 1 FROM json_each(?) alarm JOIN json_each(alarm.value,'$.weekdays') day
 WHERE json_extract(alarm.value,'$.time')=hn.time
 AND day.value=(CAST(strftime('%w',hn.date) AS INTEGER)+6)%7+1)
 OR NOT `+HabitScheduledSQL("hn.record_id", "hn.date")+")", id, d.StartDate, string(reminders))
	return id, err
}

func (g habitGoal) same(b habitGoal) bool {
	return g.Direction == b.Direction && g.RecordType == b.RecordType && g.Kind == b.Kind && g.Target == b.Target && g.Unit == b.Unit && habitMask(g.Weekdays) == habitMask(b.Weekdays)
}

// 跨时区回到前一天时，已写入的打卡仍属于原日期，不能改用新单位或被归档区间覆盖。
func (h *habit) protectedThrough(today string) string {
	for date := range h.entries {
		today = max(today, date)
	}
	return today
}

func (g habitGoal) save(tx *sql.Tx, h *habit, id int64, today string) error {
	since := firstHabitGoal
	if h != nil {
		if g.same(h.Goal) {
			return nil
		}
		// 只覆盖尚未生效且没有打卡的计划，周目标从保护期后的周一开始。
		through := h.protectedThrough(today)
		if _, err := tx.Exec("DELETE FROM habit_goals WHERE record_id=? AND effective>?", id, through); err != nil {
			return err
		}
		current := h.goalAt(through)
		if g.same(current) {
			return validateLinkedGoals(tx, id, habitISO(habitDate(through).AddDate(0, 0, 1)))
		}
		since = through
		if current.Kind == "weekly" || g.Kind == "weekly" {
			since = habitISO(habitMonday(habitDate(through)).AddDate(0, 0, 7))
		} else if _, exists := h.entries[through]; exists {
			since = habitISO(habitDate(through).AddDate(0, 0, 1))
		}
	}
	target := habitUnits(g.Target)
	var limit any
	if g.limited() {
		limit = target
		target = 1000
	}
	_, err := tx.Exec(`INSERT INTO habit_goals(record_id,effective,kind,target,unit,weekdays,direction,record_type,limit_value) VALUES(?,?,?,?,?,?,?,?,?)
 ON CONFLICT(record_id,effective) DO UPDATE SET kind=excluded.kind,target=excluded.target,unit=excluded.unit,weekdays=excluded.weekdays,direction=excluded.direction,record_type=excluded.record_type,limit_value=excluded.limit_value`,
		id, since, g.Kind, target, g.Unit, habitMask(g.Weekdays), g.Direction, g.RecordType, limit)
	if err != nil || h == nil {
		return err
	}
	return validateLinkedGoals(tx, id, since)
}

func cancelHabitNotices(tx *sql.Tx, id int64) error {
	_, err := tx.Exec("UPDATE habit_notices SET state='cancelled' WHERE record_id=? AND state='unread'", id)
	return err
}
func (h *habit) archive(tx *sql.Tx, now time.Time, pause bool) error {
	today := habitISO(now)
	if h.Archived || h.Paused {
		// 归档当日已有打卡时暂停从明天生效。立即恢复时尚无暂停日。
		if _, err := tx.Exec("DELETE FROM habit_pauses WHERE record_id=? AND until_day IS NULL AND since>=?", h.ID, today); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE habit_pauses SET until_day=? WHERE record_id=? AND until_day IS NULL", today, h.ID); err != nil {
			return err
		}
		if err := checkChange(tx.Exec("UPDATE habit_meta SET version=version+1,archived_at=NULL,remind_from=? WHERE record_id=?", now.Truncate(time.Minute).Unix(), h.ID)); err != nil {
			return err
		}
		return refreshLinkedPlan(tx, h.ID, today, now)
	}
	since := h.protectedThrough(today)
	if _, exists := h.entries[since]; exists {
		since = habitISO(habitDate(since).AddDate(0, 0, 1))
	}
	reason := "archive"
	var archived any = now.Unix()
	if pause {
		reason = "pause"
		archived = nil
	}
	if _, err := tx.Exec("INSERT INTO habit_pauses(record_id,since,reason) VALUES(?,?,?) ON CONFLICT(record_id,since) DO UPDATE SET until_day=NULL,reason=excluded.reason", h.ID, since, reason); err != nil {
		return err
	}
	if err := cancelHabitNotices(tx, h.ID); err != nil {
		return err
	}
	return checkChange(tx.Exec("UPDATE habit_meta SET version=version+1,archived_at=? WHERE record_id=?", archived, h.ID))
}

func (h *habit) move(tx *sql.Tx, up bool) error {
	q := "sort_order>? ORDER BY sort_order ASC"
	if up {
		q = "sort_order<? ORDER BY sort_order DESC"
	}
	var other, order int64
	err := tx.QueryRow("SELECT record_id,sort_order FROM habit_meta WHERE archived_at IS NULL AND deleted_at IS NULL AND pinned=? AND "+q+" LIMIT 1", h.Pinned, h.order).Scan(&other, &order)
	if err == sql.ErrNoRows {
		return habitInvalid("已在边界位置")
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE habit_meta SET sort_order=CASE record_id WHEN ? THEN ? ELSE ? END,version=version+1 WHERE record_id IN (?,?)", h.ID, order, h.order, h.ID, other)
	return err
}

// MarkHabit 保留旧打卡接口的幂等布尔语义。已有超额数量和备注不因重复勾选而丢失。
func MarkHabit(tx *sql.Tx, id int64, date string, done bool) error {
	loc, err := Location(tx)
	if err != nil {
		return err
	}
	now := time.Now().In(loc)
	list, err := readHabitForWrite(tx, id, "check", date)
	if err != nil {
		return err
	}
	if len(list) == 0 || list[0].Archived || list[0].Deleted {
		return ErrNotFound
	}
	h := list[0]
	if !ValidDate(date) || date > habitISO(now) || date < h.StartDate {
		return habitInvalid("只能在开始日到今天之间打卡")
	}
	if h.goalAt(date).RecordType != "" || h.entries[date].skipped || h.goalAt(date).Kind != "daily" || h.goalAt(date).Target != 1 || h.entries[date].amount > 1000 || h.entries[date].note != "" {
		return habitInvalid("请在习惯面板修改数量或打卡备注")
	}
	if done == (h.entries[date].amount > 0) {
		return nil
	}
	r := habitRequest{Date: date, Action: "cancel"}
	if done {
		val := 1.0
		r.Action, r.Amount = "set", &val
	}
	return h.check(tx, r, now)
}
