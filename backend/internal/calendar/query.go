package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Candidate 只含投影需要的列，不把描述和地点带进范围响应。
type Candidate struct {
	Timing
	ID, CalendarID, Title, Color string
	Busy                         bool
	Version                      int64
	suppressed                   map[string]bool
	overrides                    []Occurrence
	onlyOverrides                bool
}

func (e Candidate) Occurrences(ctx context.Context, w Window, limit int) ([]Occurrence, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []Occurrence
	if !e.onlyOverrides {
		var err error
		out, err = e.Timing.Occurrences(ctx, w, limit+len(e.suppressed))
		if err != nil {
			return nil, err
		}
		out = slices.DeleteFunc(out, func(o Occurrence) bool { return e.suppressed[o.Key] })
	}
	for _, o := range e.overrides {
		if o.overlaps(w) {
			out = append(out, o)
		}
	}
	if len(out) > limit {
		return nil, ErrLimit
	}
	return out, nil
}

func calendarIDFilter(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	marks := make([]string, len(ids))
	for i := range ids {
		marks[i] = fmt.Sprintf("?%d", i+5)
	}
	return " AND c.id IN (" + strings.Join(marks, ",") + ") "
}

// 分开查全天、定时和系列，使每条分支可使用对应的部分索引。
// 即使母项早已结束，也要在释放读事务后按窗口计算系列实例。
const candidateSelect = `SELECT e.id,e.calendar_id,e.title,coalesce(nullif(e.color,''),c.color),e.busy,e.version,
 e.all_day,e.start_date,e.end_date,e.start_time,e.end_time,e.tzid,e.start_offset,e.end_offset,e.start_at,e.end_at,e.rule
 FROM calendars c JOIN calendar_events e `

func candidateFilter(w Window, ids []string) string {
	if w.remindersOnly {
		return " AND EXISTS (SELECT 1 FROM calendar_event_reminders r WHERE r.event_id=e.id AND r.enabled=1) "
	}
	return calendarIDFilter(ids)
}

func candidateQuery(w Window, ids []string) (string, []any, error) {
	args := []any{w.Until, w.From, w.End, w.Start}
	filter := " ON c.id=e.calendar_id WHERE c.archived_at IS NULL AND e.deleted_at IS NULL "
	for _, id := range ids {
		if !ValidID(id) {
			return "", nil, ErrInvalid
		}
		args = append(args, id)
	}
	filter += candidateFilter(w, ids)
	columns := candidateSelect
	if w.summary {
		columns = strings.Replace(columns, "e.title", "''", 1)
	}
	base := columns + filter
	// 通用计数索引也能按 calendar_id 查找，但会遍历该日历的每个单次日程。
	series := columns + " INDEXED BY calendar_events_series " + filter
	const once = ` AND json_extract(e.rule,'$.frequency')='none' `
	query := base + ` AND e.all_day=1 AND e.start_date<?1 AND e.end_date>?2 ` + once +
		" UNION ALL " + base + ` AND e.all_day=0 AND e.start_at<?3 AND e.end_at>?4 ` + once +
		" UNION ALL " + series + ` AND json_extract(e.rule,'$.frequency')<>'none'
 AND ((e.all_day=1 AND e.start_date<?1) OR (e.all_day=0 AND e.start_at<?3)) LIMIT 10001`
	return query, args, nil
}

func Candidates(ctx context.Context, tx *sql.Tx, w Window, ids []string) ([]Candidate, error) {
	if ids != nil && len(ids) == 0 {
		return nil, nil
	}
	const maxRows = 10000
	query, args, err := candidateQuery(w, ids)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []Candidate
	for rows.Next() {
		if len(events) >= maxRows {
			return nil, ErrLimit
		}
		var e Candidate
		var rule string
		if err = rows.Scan(&e.ID, &e.CalendarID, &e.Title, &e.Color, &e.Busy, &e.Version, &e.AllDay, &e.StartDate, &e.EndDate, &e.StartTime, &e.EndTime,
			&e.Timezone, &e.StartOffset, &e.EndOffset, &e.StartAt, &e.EndAt, &rule); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(rule), &e.Rule); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return withExceptions(ctx, tx, w, events, candidateFilter(w, ids), args)
}

// 分别按母项日历和实际日历过滤。原键命中即隐藏原时间，例外可独立移入窗口。
func withExceptions(ctx context.Context, tx *sql.Tx, w Window, events []Candidate, filter string, args []any) ([]Candidate, error) {
	byID := map[string]int{}
	for i, e := range events {
		if e.Rule.Frequency != "none" {
			byID[e.ID] = i
		}
	}
	if len(byID) > 0 {
		if err := suppressOriginals(ctx, tx, events, byID, filter, args); err != nil {
			return nil, err
		}
	}
	title := "json_extract(x.override_fields,'$.title')"
	if w.summary {
		title = "''"
	}
	columns := `SELECT e.id,e.version,x.original_key,c.id,` + title + `,
 coalesce(nullif(json_extract(x.override_fields,'$.color'),''),c.color),json_extract(x.override_fields,'$.busy'),
 x.actual_start_at,x.actual_end_at,x.actual_start_date,x.actual_end_date,
 coalesce(json_extract(x.override_fields,'$.startTime'),''),coalesce(json_extract(x.override_fields,'$.endTime'),''),
 coalesce(json_extract(x.override_fields,'$.timezone'),''),json_extract(x.override_fields,'$.startOffset'),json_extract(x.override_fields,'$.endOffset')
 FROM calendar_event_exceptions x JOIN calendar_events e ON x.event_id=e.id
 JOIN calendars parent ON parent.id=e.calendar_id JOIN calendars c ON c.id=json_extract(x.override_fields,'$.calendarId')
 WHERE parent.archived_at IS NULL AND c.archived_at IS NULL AND e.deleted_at IS NULL AND x.action='override' ` + filter
	query := columns + ` AND x.actual_start_at IS NULL AND x.actual_start_date<?1 AND x.actual_end_date>?2
 UNION ALL ` + columns + ` AND x.actual_start_at IS NOT NULL AND x.actual_start_at<?3 AND x.actual_end_at>?4 LIMIT 10001`
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for n := 0; rows.Next(); n++ {
		if n >= 10000 {
			return nil, ErrLimit
		}
		var f EventFields
		var id, key string
		var version int64
		if err = rows.Scan(&id, &version, &key, &f.CalendarID, &f.Title, &f.Color, &f.Busy,
			&f.StartAt, &f.EndAt, &f.StartDate, &f.EndDate, &f.StartTime, &f.EndTime, &f.Timezone, &f.StartOffset, &f.EndOffset); err != nil {
			return nil, err
		}
		f.AllDay = f.StartAt == nil
		f.Rule = Rule{Frequency: "none"}
		i, ok := byID[id]
		if !ok {
			if len(events) >= 10000 {
				return nil, ErrLimit
			}
			i = len(events)
			byID[id] = i
			events = append(events, Candidate{ID: id, Version: version, onlyOverrides: true})
		}
		events[i].overrides = append(events[i].overrides, Occurrence{Key: key, Timing: f.Timing, Override: &f})
	}
	return events, rows.Err()
}

func suppressOriginals(ctx context.Context, tx *sql.Tx, events []Candidate, byID map[string]int, filter string, args []any) error {
	// 按母项跨度回溯。原时区与显示时区的日期最多相差两日。
	query := `SELECT x.event_id,x.original_key FROM calendar_event_exceptions x
 JOIN calendar_events e ON e.id=x.event_id JOIN calendars c ON c.id=e.calendar_id
 WHERE e.deleted_at IS NULL AND c.archived_at IS NULL
 AND x.original_key<date(?1,'+2 days') AND x.original_key>=date(julianday(?2)-2-(julianday(e.end_date)-julianday(e.start_date)))
 AND ((e.all_day=1 AND e.start_date<?1) OR (e.all_day=0 AND e.start_at<?3 AND ?4<?3)) ` + filter + ` LIMIT 10001`
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for n := 0; rows.Next(); n++ {
		if n >= 10000 {
			return ErrLimit
		}
		var id, key string
		if err = rows.Scan(&id, &key); err != nil {
			return err
		}
		if i, ok := byID[id]; ok {
			if events[i].suppressed == nil {
				events[i].suppressed = map[string]bool{}
			}
			events[i].suppressed[key] = true
		}
	}
	return rows.Err()
}
