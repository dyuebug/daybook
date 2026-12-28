package tasks

import (
	"database/sql"
	"time"
)

// 以习惯版本保护整个事件序列。历史补录只知道日期时，不伪造发生时刻。
type habitEvent struct {
	ID         int64   `json:"id"`
	Action     string  `json:"action"`
	Amount     float64 `json:"amount"`
	Note       string  `json:"note"`
	NoteSet    bool    `json:"noteSet"`
	OccurredAt *int64  `json:"occurredAt"`
	Timezone   string  `json:"timezone"`
	Updated    *int64  `json:"updated"`
	Version    int64   `json:"version"`
}

func eventAction(action string) bool {
	switch action {
	case "check", "set", "cancel", "confirm", "skip", "editEvent", "revokeEvent":
		return true
	}
	return false
}

func (r habitRequest) validateAction() error {
	if r.Action != "link" && (r.Metric != "" || r.Mode != "") || r.ValidFrom != "" && r.Action != "link" && r.Action != "unlink" {
		return ErrInvalid
	}
	if r.EventID < 0 || (r.Action == "editEvent" || r.Action == "revokeEvent") != (r.EventID > 0) {
		return ErrInvalid
	}
	switch r.Action {
	case "check": // 未指定数量时使用习惯的单次步长。
	case "set", "editEvent":
		if r.Amount == nil {
			return ErrInvalid
		}
	case "confirm", "skip":
		if r.Amount != nil && *r.Amount != 0 {
			return ErrInvalid
		}
	default:
		if r.Amount != nil || r.Note != nil || r.OccurredAt != "" {
			return ErrInvalid
		}
	}
	if r.Note != nil && !habitNoteOK(*r.Note) {
		return ErrInvalid
	}
	return nil
}

func readDayEvents(tx *sql.Tx, id int64, date string) ([]habitEvent, error) {
	rows, err := tx.Query(`SELECT id,action,amount,note,note_set,occurred_at,timezone,updated,version
 FROM habit_events WHERE record_id=? AND date=? AND revoked_at IS NULL ORDER BY id`, id, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []habitEvent{}
	for rows.Next() {
		var e habitEvent
		var amount int64
		if err = rows.Scan(&e.ID, &e.Action, &amount, &e.Note, &e.NoteSet, &e.OccurredAt, &e.Timezone, &e.Updated, &e.Version); err != nil {
			return nil, err
		}
		e.Amount = float64(amount) / 1000
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r habitRequest) changeEvent(tx *sql.Tx, h *habit, g habitGoal, now time.Time) error {
	id := h.ID
	current, exists := h.entries[r.Date]
	switch r.Action {
	case "cancel":
		_, err := tx.Exec("UPDATE habit_events SET revoked_at=?,version=version+1 WHERE record_id=? AND date=? AND revoked_at IS NULL", now.Unix(), id, r.Date)
		return err
	case "revokeEvent":
		return checkChange(tx.Exec("UPDATE habit_events SET revoked_at=?,version=version+1 WHERE record_id=? AND date=? AND id=? AND revoked_at IS NULL", now.Unix(), id, r.Date, r.EventID))
	}
	var occurred any
	if r.OccurredAt != "" {
		t, err := time.Parse(time.RFC3339, r.OccurredAt)
		if err != nil || t.After(now) || habitISO(t.In(now.Location())) != r.Date {
			return habitInvalid("发生时刻不属于指定日期或晚于当前时间")
		}
		occurred = t.Unix()
	} else if r.Action != "editEvent" && r.Date == habitISO(now) {
		occurred = now.Unix()
	}
	var amount int64
	if r.Action == "confirm" {
		if current.amount > 0 {
			return habitInvalid("请先撤销当天的非零记录")
		}
		if !g.limited() && g.RecordType != "boolean" {
			return habitInvalid("该目标不支持显式零确认")
		}
	} else if r.Action != "skip" {
		if !g.validAmount(*r.Amount) || *r.Amount <= 0 || g.RecordType == "boolean" && *r.Amount != 1 {
			return habitInvalid("打卡数量无效")
		}
		amount = habitUnits(*r.Amount)
	}
	if r.Action == "editEvent" {
		return checkChange(tx.Exec(`UPDATE habit_events SET amount=?,note=coalesce(?,note),note_set=CASE WHEN ? IS NULL THEN note_set ELSE 1 END,occurred_at=coalesce(?,occurred_at),
    timezone=CASE WHEN ? IS NULL THEN timezone ELSE ? END,updated=?,version=version+1
    WHERE id=? AND record_id=? AND date=? AND revoked_at IS NULL AND action NOT IN ('confirm','skip')`,
			amount, r.Note, r.Note, occurred, occurred, now.Location().String(), now.Unix(), r.EventID, id, r.Date))
	}
	if r.Action == "skip" && current.amount > 0 {
		return habitInvalid("请先撤销当天记录，再跳过")
	}
	if current.skipped {
		return habitInvalid("请先撤销跳过记录")
	}
	repeatBoolean := (r.Action == "check" || r.Action == "set") && g.RecordType == "boolean" && current.amount > 0
	if repeatBoolean || r.Action == "confirm" && exists {
		// 重复确认布尔完成或显式零只改备注，避免撤销后再次出现先前的标记。
		if r.Note == nil || *r.Note == current.note {
			return nil
		}
		return checkChange(tx.Exec(`UPDATE habit_events SET note=?,note_set=1,updated=?,version=version+1
            WHERE id=(SELECT id FROM habit_events WHERE record_id=? AND date=? AND revoked_at IS NULL ORDER BY id DESC LIMIT 1)`, *r.Note, now.Unix(), id, r.Date))
	}
	if r.Action == "check" && g.RecordType == "boolean" {
		r.Action = "set"
	}
	_, err := tx.Exec(`INSERT INTO habit_events(record_id,date,action,amount,note,note_set,occurred_at,timezone,updated)
 VALUES(?,?,?,?,coalesce(?,''),?,?,?,?)`, id, r.Date, r.Action, amount, r.Note, r.Note != nil, occurred, now.Location().String(), now.Unix())
	return err
}

func (h *habit) check(tx *sql.Tx, r habitRequest, now time.Time) error {
	if !ValidDate(r.Date) || r.Date > habitISO(now) || r.Date < h.StartDate {
		return habitInvalid("只能在开始日到今天之间打卡")
	}
	g := h.goalAt(r.Date)
	if r.Action != "cancel" && r.Action != "revokeEvent" && !h.planned(r.Date, g) {
		return habitInvalid("所选日期不在执行计划内")
	}
	link, err := activeHealthLink(tx, h.ID, r.Date)
	if err != nil {
		return err
	}
	if link != nil {
		return habitInvalid("关联日请按原始健康记录新增、修改或撤销")
	}
	if r.Action == "check" && r.Amount == nil {
		step := h.stepFor(g)
		r.Amount = &step
	}
	if err = r.changeEvent(tx, h, g, now); err != nil {
		return err
	}
	events, err := readDayEvents(tx, h.ID, r.Date)
	if err != nil {
		return err
	}
	// 校正覆盖此前总量。撤销校正后，之前的增量仍能重放。
	var e habitEntry
	for _, v := range events {
		if v.Action != "check" {
			e.amount = 0
		}
		e.amount += habitUnits(v.Amount)
		e.skipped = v.Action == "skip"
		if v.NoteSet {
			e.note = v.Note
		}
	}
	if e.amount > 999999000 {
		return habitInvalid("数量超出范围")
	}
	if err = saveHabitProjection(tx, h.ID, r.Date, g, e, len(events) > 0, now); err != nil {
		return err
	}
	return finishHabitChange(tx, h.ID, now)
}

// 正数汇总与旧版布尔标记均可从权威事件重建。明确的零记录由视图保留。
func saveHabitProjection(tx *sql.Tx, id int64, date string, g habitGoal, e habitEntry, recorded bool, now time.Time) error {
	var err error
	if e.amount > 0 {
		_, err = tx.Exec(`INSERT INTO habit_entries(record_id,date,amount,note,updated) VALUES(?,?,?,?,?)
  ON CONFLICT(record_id,date) DO UPDATE SET amount=excluded.amount,note=excluded.note,updated=excluded.updated`, id, date, e.amount, e.note, now.Unix())
	} else {
		_, err = tx.Exec("DELETE FROM habit_entries WHERE record_id=? AND date=?", id, date)
	}
	if err != nil {
		return err
	}
	if !e.skipped && (g.met(e.amount, recorded) || g.Kind == "weekly" && e.amount > 0) {
		_, err = tx.Exec("INSERT OR IGNORE INTO checks(record,date) VALUES(?,?)", id, date)
	} else {
		_, err = tx.Exec("DELETE FROM checks WHERE record=? AND date=?", id, date)
	}
	return err
}

func finishHabitChange(tx *sql.Tx, id int64, now time.Time) error {
	_, err := tx.Exec(`UPDATE habit_notices AS hn SET state='cancelled' WHERE hn.record_id=?1 AND hn.state='unread' AND (NOT `+HabitScheduledSQL("hn.record_id", "hn.date")+" OR "+HabitMetUntilSQL("hn.record_id", "hn.date", "?2")+")", id, habitISO(now))
	if err != nil {
		return err
	}
	return checkChange(tx.Exec("UPDATE habit_meta SET version=version+1 WHERE record_id=?", id))
}

func softDeleteHabit(tx *sql.Tx, id, version int64, now time.Time) error {
	if err := checkChange(tx.Exec("UPDATE habit_meta SET deleted_at=?,version=version+1 WHERE record_id=? AND deleted_at IS NULL AND (?=0 OR version=?)", now.Unix(), id, version, version)); err != nil {
		return err
	}
	return cancelHabitNotices(tx, id)
}

// SoftDeleteHabit 所有旧入口均只标记删除，不能通过省略版本级联清空记录。
func SoftDeleteHabit(db *sql.DB, id, version int64) error {
	_, err := transaction(db, func(tx *sql.Tx) (int, error) { return 0, softDeleteHabit(tx, id, version, time.Now()) })
	return err
}
