package tasks

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// 参数仅限调用方写死的 SQL 列名或绑定占位符，不拼接任何用户文本。
func HabitScheduledSQL(id, date string) string {
	return fmt.Sprintf(`EXISTS(SELECT 1 FROM habit_meta hm JOIN habit_goals hg ON hg.record_id=hm.record_id
 WHERE hm.record_id=%[1]s AND hm.deleted_at IS NULL AND (hm.end_date='' OR hm.end_date>=%[2]s)
 AND hg.effective=(
 SELECT max(hg2.effective) FROM habit_goals hg2 WHERE hg2.record_id=hm.record_id AND hg2.effective<=%[2]s)
 AND (hg.kind!='weekdays' OR hg.weekdays & (1 << ((CAST(strftime('%%w',%[2]s) AS INTEGER)+6)%%7)))
 AND NOT EXISTS(SELECT 1 FROM habit_special_days sd WHERE sd.record_id=hm.record_id AND sd.date=%[2]s AND sd.action='skip')
 AND NOT EXISTS(SELECT 1 FROM habit_pauses hp WHERE hp.record_id=hm.record_id
 AND hp.since<=%[2]s AND (hp.until_day IS NULL OR hp.until_day>%[2]s)))`, id, date)
}

// 调度只累计到触发日，避免切换时区后把明天的记录提前算入本周。
func HabitMetSQL(id, date string) string {
	return HabitMetUntilSQL(id, date, date)
}

// HabitMetUntilSQL 供首页回看和补卡核销使用。周目标累计到本地今天或当周周日，日目标保留原始日期。
func HabitMetUntilSQL(id, date, until string) string {
	return fmt.Sprintf(`EXISTS(SELECT 1 FROM habit_goals hg JOIN habit_meta hm ON hm.record_id=hg.record_id
 WHERE hg.record_id=%[1]s AND hm.deleted_at IS NULL AND %[2]s<=%[3]s
 AND hg.effective=(SELECT max(hg2.effective) FROM habit_goals hg2
 WHERE hg2.record_id=hg.record_id AND hg2.effective<=%[2]s)
 AND CASE WHEN hg.limit_value IS NOT NULL THEN
   EXISTS(SELECT 1 FROM habit_special_days sd WHERE sd.record_id=hg.record_id AND sd.date=%[2]s AND sd.action='confirm')
   OR EXISTS(SELECT 1 FROM habit_entries he WHERE he.record_id=hg.record_id AND he.date=%[2]s AND he.amount<=hg.limit_value)
 ELSE hg.target<=(SELECT sum(he.amount) FROM habit_entries he WHERE he.record_id=hg.record_id
 AND he.date BETWEEN CASE WHEN hg.kind='weekly' THEN date(%[2]s,'-6 days','weekday 1') ELSE %[2]s END
 AND CASE WHEN hg.kind='weekly' THEN min(%[3]s,date(%[2]s,'weekday 0')) ELSE %[2]s END) END)`, id, date, until)
}

type HabitNotice struct {
	ID      int64  `json:"id"`
	HabitID int64  `json:"habitId"`
	Title   string `json:"title"`
	Date    string `json:"date"`
	Time    string `json:"time"`
	At      int64  `json:"at"`
}
type habitReader interface {
	Query(string, ...any) (*sql.Rows, error)
}

func HabitNotices(db habitReader) ([]HabitNotice, error) {
	rows, err := db.Query(`SELECT n.id,n.record_id,r.title,n.date,n.time,n.fire_at
 FROM habit_notices n JOIN records r ON r.id=n.record_id JOIN habit_meta h ON h.record_id=n.record_id
 WHERE n.state='unread' AND h.deleted_at IS NULL ORDER BY n.fire_at DESC,n.id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HabitNotice{}
	for rows.Next() {
		var n HabitNotice
		if err := rows.Scan(&n.ID, &n.HabitID, &n.Title, &n.Date, &n.Time, &n.At); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// 只补发个人时区内今天尚未达标的到点提醒。唯一键保留投递凭证，重复调度不会重复入箱。
func DispatchHabitAlerts(db *sql.DB, now time.Time) error {
	_, err := transaction(db, func(tx *sql.Tx) (int, error) {
		loc, err := Location(tx)
		if err != nil {
			return 0, err
		}
		today := habitISO(now.In(loc))
		weekday := habitWeekday(now.In(loc))
		rows, err := tx.Query(`SELECT h.record_id,a.value,h.remind_from FROM habit_meta h
  JOIN records r ON h.record_id=r.id
  CROSS JOIN json_each(CASE WHEN r.remind=1 AND r.time!='' THEN json_insert(h.reminders,'$[#]',json_object('time',r.time)) ELSE h.reminders END) a
  WHERE h.archived_at IS NULL AND (h.reminders!='[]' OR r.remind=1) AND r.date<=?1
  AND json_extract(a.value,'$.time')<=?2
  AND NOT EXISTS(SELECT 1 FROM habit_notices n WHERE n.record_id=h.record_id AND n.date=?1 AND n.time=json_extract(a.value,'$.time'))
  AND `+HabitScheduledSQL("h.record_id", "?1")+" AND NOT "+HabitMetSQL("h.record_id", "?1"), today, now.In(loc).Format("15:04"))
		if err != nil {
			return 0, err
		}
		defer rows.Close()
		var due []HabitNotice
		for rows.Next() {
			var id, from int64
			var raw string
			var r habitReminder
			if err := rows.Scan(&id, &raw, &from); err != nil {
				return 0, err
			}
			if err := json.Unmarshal([]byte(raw), &r); err != nil {
				return 0, err
			}
			if len(r.Weekdays) > 0 && !slices.Contains(r.Weekdays, weekday) {
				continue
			}
			at, err := TimePoint(today, r.Time, loc)
			if err != nil || at.Unix() < from || at.After(now) {
				continue
			}
			due = append(due, HabitNotice{HabitID: id, Time: r.Time, At: at.Unix()})
		}
		if err := rows.Err(); err != nil {
			return 0, err
		}
		for _, n := range due {
			if _, err := tx.Exec(`INSERT INTO habit_notices(record_id,date,time,fire_at)
   VALUES(?,?,?,?)
   ON CONFLICT(record_id,date,time) DO NOTHING`, n.HabitID, today, n.Time, n.At); err != nil {
				return 0, err
			}
		}
		return len(due), nil
	})
	return err
}
