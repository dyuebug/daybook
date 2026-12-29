package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type ReminderRule struct {
	Value   int    `json:"value"`
	Unit    string `json:"unit"`
	Clock   string `json:"clock"`
	Channel string `json:"channel"`
}

type Reminder struct {
	ReminderRule
	ID, ActiveFrom int64
	EventID        string
}

func HasReminders(tx *sql.Tx, id string) (bool, error) {
	var active bool
	err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM calendar_event_reminders WHERE event_id=? AND enabled=1)", id).Scan(&active)
	return active, err
}

// 仅在配对端读取候选集合的启用标记，不传出渠道、规则或历史。
func RestrictedEvents(ctx context.Context, tx *sql.Tx, events []Candidate) (map[string]bool, error) {
	ids := make([]string, 0, len(events))
	for _, e := range events {
		ids = append(ids, e.ID)
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT event_id FROM calendar_event_reminders
 WHERE enabled=1 AND event_id IN (SELECT value FROM json_each(?))`, string(data))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	blocked := map[string]bool{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		blocked[id] = true
	}
	return blocked, rows.Err()
}

func ActiveReminders(tx *sql.Tx, id string) ([]Reminder, error) {
	q := "SELECT id,event_id,offset_value,offset_unit,local_clock,channel,active_from FROM calendar_event_reminders WHERE enabled=1"
	var args []any
	if id != "" {
		q += " AND event_id=?"
		args = append(args, id)
	}
	rows, err := tx.Query(q+" ORDER BY id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Reminder
	for rows.Next() {
		var r Reminder
		if err = rows.Scan(&r.ID, &r.EventID, &r.Value, &r.Unit, &r.Clock, &r.Channel, &r.ActiveFrom); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// 提前自然日按原时区回退日期。分钟、小时从实际瞬间回退，保留回拨日选定的偏移。
func (r ReminderRule) Fire(t Timing, zone string) (time.Time, error) {
	clock := r.Clock
	if !t.AllDay {
		zone, clock = t.Timezone, t.StartTime
	}
	loc, err := Zone(zone)
	if err != nil {
		return time.Time{}, err
	}
	var value time.Time
	if !t.AllDay && (r.Unit != "day" || r.Value == 0) {
		if t.StartAt == nil {
			return value, ErrInvalid
		}
		value = time.Unix(*t.StartAt, 0).In(loc)
	} else {
		day, err := civilDay(t.StartDate, false)
		if err != nil {
			return value, err
		}
		if r.Unit == "day" {
			day = day.AddDate(0, 0, -r.Value)
		}
		wall := day.Format(time.DateOnly) + " " + clock
		value, err = time.ParseInLocation(wallLayout, wall, loc)
		if err != nil {
			return value, err
		}
		if value.Format(wallLayout) != wall {
			value = afterGap(value, wall)
		} else {
			value = firstWall(value)
		}
	}
	switch r.Unit {
	case "minute":
		value = value.Add(-time.Duration(r.Value) * time.Minute)
	case "hour":
		value = value.Add(-time.Duration(r.Value) * time.Hour)
	case "day":
	default:
		return value, ErrInvalid
	}
	return value, nil
}

type saveReminders struct {
	command
	OccurrenceID string         `json:"occurrenceId"`
	Rules        []ReminderRule `json:"rules"`
	ctx          context.Context
}

func (m *saveReminders) apply(tx *sql.Tx, _ string, now int64) (string, error) {
	if m.Rules == nil || len(m.Rules) > 8 || m.OccurrenceID == "" {
		return "", invalid("需要实例标识及最多八条提醒，清除请提交空数组")
	}
	if _, _, err := target(m.ctx, tx, m.command, "one", m.OccurrenceID); err != nil {
		return "", err
	}
	old, err := ActiveReminders(tx, m.ID)
	if err != nil {
		return "", err
	}
	since := map[ReminderRule]int64{}
	for _, r := range old {
		since[r.ReminderRule] = r.ActiveFrom
	}
	if _, err = tx.Exec("UPDATE calendar_event_reminders SET enabled=0 WHERE event_id=? AND enabled=1", m.ID); err != nil {
		return "", err
	}
	seen := map[ReminderRule]bool{}
	for _, r := range m.Rules {
		if r.Clock == "" {
			r.Clock = "09:00"
		}
		limit, ok := map[string]int{"minute": 43200, "hour": 720, "day": 30}[r.Unit]
		if !ok || r.Value < 0 || r.Value > limit || !validClock(r.Clock) {
			return "", invalid("请检查提醒时刻及提前量，最多提前 30 天")
		}
		key := r
		if key.Unit == "hour" {
			key.Unit = "minute"
			key.Value *= 60
		}
		if key.Value == 0 {
			key.Unit = "minute"
		}
		if seen[key] {
			return "", invalid("请移除重复的提醒")
		}
		seen[key] = true
		var connected bool
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM channels WHERE kind=?)", r.Channel).Scan(&connected); err != nil {
			return "", err
		}
		if !connected {
			return "", invalid("请先在本机设置中绑定该通知渠道")
		}
		active, found := since[r]
		if !found {
			active = now - now%60
		}
		_, err = tx.Exec(`INSERT INTO calendar_event_reminders(event_id,offset_value,offset_unit,local_clock,channel,enabled,active_from)
 VALUES(?,?,?,?,?,1,?) ON CONFLICT(event_id,offset_value,offset_unit,local_clock,channel)
 DO UPDATE SET enabled=1,active_from=excluded.active_from`, m.ID, r.Value, r.Unit, r.Clock, r.Channel, active)
		if err != nil {
			return "", err
		}
	}
	return m.ID, updated(tx.Exec("UPDATE calendar_events SET updated_at=?,version=version+1 WHERE id=? AND version=? AND deleted_at IS NULL", now, m.ID, m.Version))
}

// 所有调度读都经过相同的实例筛选，移入的例外也适用。
func ReminderCandidates(ctx context.Context, tx *sql.Tx, w Window) ([]Candidate, error) {
	w.remindersOnly = true
	return Candidates(ctx, tx, w, nil)
}

// 队列只保存触发标识。每次领取都按最新日程和例外重新取标题并核对实际时刻。
func CheckReminder(ctx context.Context, tx *sql.Tx, row int64) (EventFields, int64, error) {
	var rule ReminderRule
	var id, key string
	var fire int64
	err := tx.QueryRow(`SELECT d.event_id,d.original_key,d.fire_at,r.offset_value,r.offset_unit,r.local_clock
 FROM calendar_deliveries d JOIN calendar_event_reminders r ON r.id=d.rule_id AND r.event_id=d.event_id AND r.channel=d.channel
 WHERE d.rowid=? AND r.enabled=1 AND d.fire_at>=r.active_from AND d.state='queued'`, row).Scan(&id, &key, &fire, &rule.Value, &rule.Unit, &rule.Clock)
	if err == sql.ErrNoRows {
		return EventFields{}, 0, ErrNotFound
	}
	if err != nil {
		return EventFields{}, 0, err
	}
	e, err := Detail(tx, id)
	if err != nil {
		return EventFields{}, 0, err
	}
	actual, _, err := Selected(ctx, tx, e, key)
	if err != nil {
		return EventFields{}, 0, err
	}
	p, err := GetPreferences(tx)
	if err != nil {
		return EventFields{}, 0, err
	}
	at, err := rule.Fire(actual.Timing, p.Timezone)
	if err != nil {
		return EventFields{}, 0, err
	}
	if at.Unix() != fire {
		return EventFields{}, 0, ErrNotFound
	}
	return actual, e.Version, nil
}

// 修改时同步取消失效待发，不影响仅改标题时的退避。已领取的请求保留真实回执。
func reconcileReminders(ctx context.Context, tx *sql.Tx, op, src, dst string, now int64) error {
	query := "SELECT rowid FROM calendar_deliveries WHERE state='queued'"
	var args []any
	switch op {
	case "events/update", "events/delete", "reminders":
		if op == "events/update" && src != dst {
			_, err := tx.Exec(`INSERT INTO calendar_event_reminders(event_id,offset_value,offset_unit,local_clock,channel,enabled,active_from)
 SELECT ?,offset_value,offset_unit,local_clock,channel,1,? FROM calendar_event_reminders WHERE enabled=1 AND event_id=?`, dst, now, src)
			if err != nil {
				return err
			}
		}
		query += " AND event_id=?"
		args = append(args, src)
	case "calendars/restore":
		_, err := tx.Exec(`UPDATE calendar_event_reminders SET active_from=? WHERE enabled=1 AND event_id IN
 (SELECT id FROM calendar_events WHERE calendar_id=? UNION SELECT event_id FROM calendar_event_exceptions WHERE json_extract(override_fields,'$.calendarId')=?)`, now, src, src)
		return err
	case "calendars/archive", "preferences":
	default:
		return nil
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err = RecheckReminder(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

func RecheckReminder(ctx context.Context, tx *sql.Tx, id int64) error {
	_, version, err := CheckReminder(ctx, tx, id)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalid) {
		_, err = tx.Exec("UPDATE calendar_deliveries SET state='cancelled' WHERE rowid=? AND state='queued'", id)
	} else if err == nil {
		_, err = tx.Exec("UPDATE calendar_deliveries SET event_version=? WHERE rowid=? AND state='queued'", version, id)
	}
	return err
}
