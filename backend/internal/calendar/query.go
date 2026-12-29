package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// Candidate 只含投影需要的列，不把描述和地点带进范围响应。
type Candidate struct {
	Timing
	ID, CalendarID, Title, Color string
	Busy                         bool
	Version                      int64
}

// 分开查全天、定时和系列，使每条分支可使用对应的部分索引。
// 即使母项早已结束，也要在释放读事务后按窗口计算系列实例。
const candidateSelect = `SELECT e.id,e.calendar_id,e.title,coalesce(nullif(e.color,''),c.color),e.busy,e.version,
 e.all_day,e.start_date,e.end_date,e.start_time,e.end_time,e.tzid,e.start_offset,e.end_offset,e.start_at,e.end_at,e.rule
 FROM calendars c JOIN calendar_events e `

func candidateQuery(w Window, ids []string) (string, []any, error) {
	args := []any{w.Until, w.From, w.End, w.Start}
	filter := " ON c.id=e.calendar_id WHERE c.archived_at IS NULL AND e.deleted_at IS NULL "
	if len(ids) > 0 {
		marks := make([]string, len(ids))
		for i, id := range ids {
			if !ValidID(id) {
				return "", nil, ErrInvalid
			}
			marks[i] = fmt.Sprintf("?%d", i+5)
			args = append(args, id)
		}
		// 复用带编号的参数，使三段 SQL 使用同一过滤条件。
		filter += " AND c.id IN (" + strings.Join(marks, ",") + ") "
	}
	base := candidateSelect + filter
	// 通用计数索引也能按 calendar_id 查找，但会遍历该日历的每个单次日程。
	series := candidateSelect + " INDEXED BY calendar_events_series " + filter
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
	return events, rows.Err()
}
