package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Selected 按事件原时区的原始起始日期定位，返回实际字段和从 1 开始的有效序号。
func Selected(ctx context.Context, tx *sql.Tx, event Event, key string) (EventFields, int, error) {
	if err := ctx.Err(); err != nil {
		return EventFields{}, 0, err
	}
	if event.Rule.Frequency == "none" {
		if key != "single" {
			return EventFields{}, 0, ErrNotFound
		}
		return event.EventFields, 1, nil
	}
	if _, err := civilDay(key, false); err != nil {
		return EventFields{}, 0, ErrInvalid
	}
	fields := event.EventFields
	ordinal := 0
	err := event.Timing.walkKeys(ctx, []remap{{key: key}}, false, func(v Timing, n int) bool {
		if v.StartDate == key {
			fields.Timing = v
			fields.Rule = Rule{Frequency: "none"}
			ordinal = n
		}
		return v.StartDate < key
	})
	if err != nil {
		return EventFields{}, 0, err
	}
	if ordinal == 0 {
		return EventFields{}, 0, ErrNotFound
	}
	var action, raw string
	var override EventFields
	err = tx.QueryRowContext(ctx, `SELECT action,override_fields,actual_start_at,actual_end_at
 FROM calendar_event_exceptions WHERE event_id=? AND original_key=?`, event.ID, key).
		Scan(&action, &raw, &override.StartAt, &override.EndAt)
	if err == sql.ErrNoRows {
		return fields, ordinal, nil
	}
	if err != nil {
		return EventFields{}, 0, err
	}
	if action == "cancel" {
		return EventFields{}, 0, ErrNotFound
	}
	if err = json.Unmarshal([]byte(raw), &override); err != nil {
		return EventFields{}, 0, err
	}
	if err = activeCalendar(tx, override.CalendarID); err != nil {
		return EventFields{}, 0, err
	}
	return override, ordinal, nil
}

func (e Event) changeOne(tx *sql.Tx, key string, override *EventFields, now int64) error {
	action, raw := "cancel", "{}"
	var value Timing
	if override != nil {
		data, err := json.Marshal(override)
		if err != nil {
			return err
		}
		action, raw, value = "override", string(data), override.Timing
	}
	if err := updated(tx.Exec(`UPDATE calendar_events SET updated_at=?,version=version+1
 WHERE id=? AND version=? AND deleted_at IS NULL`, now, e.ID, e.Version)); err != nil {
		return err
	}
	_, err := tx.Exec(`INSERT INTO calendar_event_exceptions
 (event_id,original_key,action,override_fields,actual_start_at,actual_end_at,actual_start_date,actual_end_date,version)
 VALUES(?,?,?,?,?,?,?,?,1) ON CONFLICT(event_id,original_key) DO UPDATE SET
 action=excluded.action,override_fields=excluded.override_fields,actual_start_at=excluded.actual_start_at,
 actual_end_at=excluded.actual_end_at,actual_start_date=excluded.actual_start_date,actual_end_date=excluded.actual_end_date,
 version=version+1`, e.ID, key, action, raw, value.StartAt, value.EndAt, value.StartDate, value.EndDate)
	return err
}

func (e Event) truncate(tx *sql.Tx, key string, n int, now int64) error {
	rule := e.Rule
	if rule.Count > 0 {
		rule.Count = n - 1
	} else {
		day, err := civilDay(key, false)
		if err != nil {
			return err
		}
		rule.Until = day.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	raw, err := json.Marshal(rule)
	if err != nil {
		return err
	}
	return updated(tx.Exec(`UPDATE calendar_events SET rule=?,updated_at=?,version=version+1
 WHERE id=? AND version=? AND deleted_at IS NULL`, string(raw), now, e.ID, e.Version))
}

type remap struct {
	key, next string
	ordinal   int
	exception bool
}

// 固定时区或全天的等间隔系列可直接换算原键与序号，跨越数十年也无需逐日扫描。
// 时区有跳变、多星期及月末等不规则情况，复用有预算的有效序号遍历。
func (t Timing) walkKeys(ctx context.Context, keys []remap, byOrdinal bool, visit func(Timing, int) bool) error {
	step := t.Rule.Interval
	if t.Rule.Frequency == "weekly" && len(t.Rule.Weekdays) == 1 {
		step *= 7
	} else if t.Rule.Frequency != "daily" {
		return t.walk(ctx, nil, visit)
	}
	if step <= 0 {
		return t.walk(ctx, nil, visit)
	}
	var loc *time.Location
	if !t.AllDay {
		if t.StartAt == nil || t.EndAt == nil {
			return ErrInvalid
		}
		var err error
		loc, err = Zone(t.Timezone)
		if err != nil {
			return err
		}
		a, b := time.Unix(*t.StartAt, 0).In(loc).ZoneBounds()
		if !a.IsZero() || !b.IsZero() {
			return t.walk(ctx, nil, visit)
		}
	}
	anchor, _ := civilDay(t.StartDate, false)
	end, _ := civilDay(t.EndDate, true)
	last, _ := civilDay(lastBoundary, true)
	if !t.AllDay && t.EndTime != "00:00" {
		last = last.AddDate(0, 0, -1)
	}
	maxIndex := civilDays(end, last) / step
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return err
		}
		index := k.ordinal - 1
		if !byOrdinal {
			day, err := civilDay(k.key, false)
			if err != nil {
				return ErrInvalid
			}
			days := civilDays(anchor, day)
			if days%step != 0 {
				return nil
			}
			index = days / step
		}
		if index < 0 || index > maxIndex || t.Rule.Count > 0 && index >= t.Rule.Count {
			return nil
		}
		day := anchor.AddDate(0, 0, index*step)
		if day.Year() > 9998 || t.Rule.Until != "" && day.Format(time.DateOnly) > t.Rule.Until {
			return nil
		}
		v, err := t.onDate(day, civilDays(anchor, end), loc)
		if err != nil {
			return err
		}
		if !visit(v, index+1) {
			break
		}
	}
	return nil
}

// 例外和关联按相同的有效序号重排。拆分起点本身的例外被覆盖，内容关联仍要跟随后段。
func remapKeys(ctx context.Context, tx *sql.Tx, old Event, from string, skip int, next Timing) ([]remap, error) {
	rows, err := tx.QueryContext(ctx, `WITH keys AS (
 SELECT original_key FROM calendar_event_exceptions WHERE event_id=?1 AND original_key>?2
 UNION SELECT original_key FROM calendar_event_relations l WHERE event_id=?1 AND original_key>=?2 AND `+activeRelation+`
 ORDER BY original_key LIMIT 10001)
 SELECT k.original_key,x.event_id IS NOT NULL,m.old_key IS NOT NULL FROM keys k
 LEFT JOIN calendar_event_exceptions x ON x.event_id=?1 AND x.original_key=k.original_key AND k.original_key>?2
 LEFT JOIN calendar_occurrence_map m ON m.old_event_id=x.event_id AND m.old_key=x.original_key
 ORDER BY k.original_key`, old.ID, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []remap
	for rows.Next() {
		var item remap
		var alreadySplit bool
		if err = rows.Scan(&item.key, &item.exception, &alreadySplit); err != nil {
			return nil, err
		}
		if skip > 0 && alreadySplit {
			return nil, invalid("例外原键已关联其他后段，不能重复拆分")
		}
		keys = append(keys, item)
	}
	if err = rows.Err(); err != nil || len(keys) == 0 {
		return nil, err
	}
	if len(keys) > 10000 {
		return nil, ErrLimit
	}
	ambiguous := invalid("新规则无法保留全部单次例外、取消记录或内容关联，请调整重复规则")
	i := 0
	err = old.Timing.walkKeys(ctx, keys, false, func(v Timing, n int) bool {
		if v.StartDate > keys[i].key {
			return false
		}
		if v.StartDate == keys[i].key {
			keys[i].ordinal = n - skip
			i++
		}
		return i < len(keys)
	})
	if err != nil {
		return nil, err
	}
	if i != len(keys) {
		return nil, ambiguous
	}
	if next.Rule.Frequency == "none" {
		if len(keys) != 1 || keys[0].exception || keys[0].ordinal != 1 {
			return nil, ambiguous
		}
		keys[0].next = "single"
		return keys, nil
	}
	i = 0
	err = next.walkKeys(ctx, keys, true, func(v Timing, n int) bool {
		if n == keys[i].ordinal {
			keys[i].next = v.StartDate
			i++
		}
		return i < len(keys)
	})
	if err != nil {
		return nil, err
	}
	if i != len(keys) {
		return nil, ambiguous
	}
	return keys, nil
}

// 预览与写入共用只读校验。显式后段修改会替换起点本身的例外。
func (e *saveEvent) planSeries(tx *sql.Tx, old Event, n int) ([]remap, error) {
	from, skip := "", 0
	if e.Scope == "following" {
		from, skip = e.OccurrenceID, n-1
		if skip > 0 && old.Rule.Count > 0 && e.Rule.Frequency != "none" && (e.Rule.Count == 0 || e.Rule.Count > old.Rule.Count-skip) {
			return nil, invalid("后段重复次数不能超过原系列剩余次数")
		}
	}
	return remapKeys(e.ctx, tx, old, from, skip, e.Timing)
}

func (e *saveEvent) replaceSeries(tx *sql.Tx, old Event, n int, now int64) (string, error) {
	keys, err := e.planSeries(tx, old, n)
	if err != nil {
		return "", err
	}
	split := e.Scope == "following" && n > 1
	if e.Scope == "following" {
		if _, err = tx.Exec("DELETE FROM calendar_event_exceptions WHERE event_id=? AND original_key=?", old.ID, e.OccurrenceID); err != nil {
			return "", err
		}
		if _, err = tx.Exec("DELETE FROM calendar_occurrence_map WHERE new_event_id=? AND new_key=?", old.ID, e.OccurrenceID); err != nil {
			return "", err
		}
	}
	if split {
		if err = old.truncate(tx, e.OccurrenceID, n, now); err != nil {
			return "", err
		}
	}
	id, err := e.save(tx, split, now)
	if err != nil {
		return "", err
	}
	if err = moveOccurrences(tx, old.ID, id, keys); err != nil {
		return "", err
	}
	return id, nil
}

// 新旧键均严格递增。同系列先向前正序移动、再向后逆序移动，避免中间键冲突。
func moveOccurrences(tx *sql.Tx, src, dst string, keys []remap) error {
	for _, k := range keys {
		if src != dst || k.next < k.key {
			if err := moveOccurrence(tx, src, dst, k); err != nil {
				return err
			}
		}
	}
	if src == dst {
		for i := len(keys) - 1; i >= 0; i-- {
			k := keys[i]
			if k.next > k.key {
				if err := moveOccurrence(tx, src, dst, k); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func moveOccurrence(tx *sql.Tx, src, dst string, k remap) error {
	if _, err := tx.Exec(`UPDATE calendar_event_relations AS l SET event_id=?,original_key=?
 WHERE event_id=? AND original_key=? AND `+activeRelation, dst, k.next, src, k.key); err != nil || !k.exception {
		return err
	}
	if err := updated(tx.Exec(`UPDATE calendar_event_exceptions SET event_id=?,original_key=?,version=version+1
 WHERE event_id=? AND original_key=?`, dst, k.next, src, k.key)); err != nil {
		return err
	}
	if src == dst {
		// 整组仍是同一 UID，已拆分的例外同步更新其落点。
		_, err := tx.Exec(`UPDATE calendar_occurrence_map SET new_key=? WHERE new_event_id=? AND new_key=?`, k.next, src, k.key)
		return err
	}
	_, err := tx.Exec(`INSERT INTO calendar_occurrence_map(old_event_id,old_key,new_event_id,new_key)
 VALUES(?,?,?,?)`, src, k.key, dst, k.next)
	return err
}
