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
	Instance  string    `json:"instance"`
	RequestID string    `json:"requestId"`
	ID        int64     `json:"id"`
	Version   int64     `json:"version"`
	Action    string    `json:"action"`
	Date      string    `json:"date"`
	Habit     *habitDef `json:"habit"`
	Amount    *float64  `json:"amount"`
	Note      *string   `json:"note"`
	DetailID  *int64    `json:"detailId,omitempty"`
	Offset    int       `json:"offset,omitempty"`
}

func (r habitRequest) save(tx *sql.Tx, now time.Time) (int64, error) {
	if r.Instance == "" || !requestKey.MatchString(r.RequestID) {
		return 0, ErrInvalid
	}
	// habitHTTP 已在同一事务内核对实例，写请求还必须携带非空实例号。
	// 详情选择和历史页只改变响应投影，不参与请求去重。
	r.DetailID, r.Offset = nil, 0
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
	if (r.Action == "check" || r.Action == "set") != (r.Amount != nil) || r.Note != nil && (r.Amount == nil || !habitNoteOK(*r.Note)) {
		return 0, ErrInvalid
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
	if action == "check" || action == "set" || action == "cancel" {
		opt.entryDate = date
	}
	return readHabitData(tx, id, opt)
}

func (h *habit) apply(tx *sql.Tx, r habitRequest, now time.Time) error {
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
		return h.archive(tx, now)
	case "delete":
		return checkChange(tx.Exec("DELETE FROM records WHERE id=? AND kind='habit'", h.ID))
	case "up", "down":
		return h.move(tx, r.Action == "up")
	case "check", "set", "cancel":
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
			if day < d.StartDate {
				return 0, habitInvalid("开始日不能晚于已有打卡")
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
 remind_from=CASE WHEN reminders<>? THEN ? ELSE remind_from END WHERE record_id=?`, d.Icon, d.Color, d.TaskID, string(reminders), string(reminders), now.Truncate(time.Minute).Unix(), id))
	if err != nil {
		return 0, err
	}
	if err := d.Goal.save(tx, h, id, habitISO(now)); err != nil {
		return 0, err
	}
	if h == nil {
		return id, nil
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
	return g.Kind == b.Kind && g.Target == b.Target && g.Unit == b.Unit && habitMask(g.Weekdays) == habitMask(b.Weekdays)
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
			return nil
		}
		since = through
		if current.Kind == "weekly" || g.Kind == "weekly" {
			since = habitISO(habitMonday(habitDate(through)).AddDate(0, 0, 7))
		} else if h.entries[through].amount > 0 {
			since = habitISO(habitDate(through).AddDate(0, 0, 1))
		}
	}
	_, err := tx.Exec(`INSERT INTO habit_goals(record_id,effective,kind,target,unit,weekdays) VALUES(?,?,?,?,?,?)
 ON CONFLICT(record_id,effective) DO UPDATE SET kind=excluded.kind,target=excluded.target,unit=excluded.unit,weekdays=excluded.weekdays`,
		id, since, g.Kind, habitUnits(g.Target), g.Unit, habitMask(g.Weekdays))
	return err
}

func cancelHabitNotices(tx *sql.Tx, id int64) error {
	_, err := tx.Exec("UPDATE habit_notices SET state='cancelled' WHERE record_id=? AND state='unread'", id)
	return err
}
func (h *habit) archive(tx *sql.Tx, now time.Time) error {
	today := habitISO(now)
	if h.Archived {
		// 归档当日已有打卡时暂停从明天生效。立即恢复时尚无暂停日。
		if _, err := tx.Exec("DELETE FROM habit_pauses WHERE record_id=? AND until_day IS NULL AND since>=?", h.ID, today); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE habit_pauses SET until_day=? WHERE record_id=? AND until_day IS NULL", today, h.ID); err != nil {
			return err
		}
		return checkChange(tx.Exec("UPDATE habit_meta SET version=version+1,archived_at=NULL,remind_from=? WHERE record_id=?", now.Truncate(time.Minute).Unix(), h.ID))
	}
	since := h.protectedThrough(today)
	if h.entries[since].amount > 0 {
		since = habitISO(habitDate(since).AddDate(0, 0, 1))
	}
	if _, err := tx.Exec("INSERT INTO habit_pauses(record_id,since) VALUES(?,?) ON CONFLICT(record_id,since) DO UPDATE SET until_day=NULL", h.ID, since); err != nil {
		return err
	}
	if err := cancelHabitNotices(tx, h.ID); err != nil {
		return err
	}
	return checkChange(tx.Exec("UPDATE habit_meta SET version=version+1,archived_at=? WHERE record_id=?", now.Unix(), h.ID))
}

func (h *habit) move(tx *sql.Tx, up bool) error {
	q := "sort_order>? ORDER BY sort_order ASC"
	if up {
		q = "sort_order<? ORDER BY sort_order DESC"
	}
	var other, order int64
	err := tx.QueryRow("SELECT record_id,sort_order FROM habit_meta WHERE archived_at IS NULL AND "+q+" LIMIT 1", h.order).Scan(&other, &order)
	if err == sql.ErrNoRows {
		return habitInvalid("已在边界位置")
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE habit_meta SET sort_order=CASE record_id WHEN ? THEN ? ELSE ? END,version=version+1 WHERE record_id IN (?,?)", h.ID, order, h.order, h.ID, other)
	return err
}

func (h *habit) check(tx *sql.Tx, r habitRequest, now time.Time) error {
	if !ValidDate(r.Date) || r.Date > habitISO(now) || r.Date < h.StartDate {
		return habitInvalid("只能在开始日到今天之间打卡")
	}
	g := h.goalAt(r.Date)
	e := h.entries[r.Date]
	if r.Action == "cancel" {
		e = habitEntry{}
	} else {
		if !h.planned(r.Date, g) {
			return habitInvalid("所选日期不在执行计划内")
		}
		if !validHabitValue(*r.Amount, g.Kind) || *r.Amount <= 0 {
			return habitInvalid("打卡数量无效")
		}
		if r.Action == "check" {
			e.amount += habitUnits(*r.Amount)
		} else {
			e.amount = habitUnits(*r.Amount)
		}
		if e.amount > 999999000 {
			return habitInvalid("数量超出范围")
		}
		if r.Note != nil {
			e.note = *r.Note
		}
	}
	var err error
	if e.amount > 0 {
		_, err = tx.Exec(`INSERT INTO habit_entries(record_id,date,amount,note,updated) VALUES(?,?,?,?,?)
  ON CONFLICT(record_id,date) DO UPDATE SET amount=excluded.amount,note=excluded.note,updated=excluded.updated`, h.ID, r.Date, e.amount, e.note, now.Unix())
	} else {
		_, err = tx.Exec("DELETE FROM habit_entries WHERE record_id=? AND date=?", h.ID, r.Date)
	}
	if err != nil {
		return err
	}
	// 旧版按日显示是否达标，周次数型则显示当天是否有贡献。
	if e.amount >= habitUnits(g.Target) || g.Kind == "weekly" && e.amount > 0 {
		_, err = tx.Exec("INSERT OR IGNORE INTO checks(record,date) VALUES(?,?)", h.ID, r.Date)
	} else {
		_, err = tx.Exec("DELETE FROM checks WHERE record=? AND date=?", h.ID, r.Date)
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(`UPDATE habit_notices AS hn SET state='cancelled' WHERE hn.record_id=?1 AND state='unread' AND `+HabitMetUntilSQL("hn.record_id", "hn.date", "?2"), h.ID, habitISO(now)); err != nil {
		return err
	}
	return checkChange(tx.Exec("UPDATE habit_meta SET version=version+1 WHERE record_id=?", h.ID))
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
	if len(list) == 0 || list[0].Archived {
		return ErrNotFound
	}
	h := list[0]
	if !ValidDate(date) || date > habitISO(now) || date < h.StartDate {
		return habitInvalid("只能在开始日到今天之间打卡")
	}
	if h.goalAt(date).Kind != "daily" || h.goalAt(date).Target != 1 || h.entries[date].amount > 1000 || h.entries[date].note != "" {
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
