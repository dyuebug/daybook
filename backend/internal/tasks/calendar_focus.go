package tasks

import (
	"context"
	"database/sql"
)

// CalendarFocusSpan 复用效率复盘的有效片段，仅保留可见关联，不取任务正文或专注备注。
type CalendarFocusSpan struct {
	ID, Start, End, TaskID                        int64
	Mode, State, TaskTitle, EventID, OccurrenceID string
}

func CalendarFocusSpans(ctx context.Context, tx *sql.Tx, start, end, now int64, density bool) ([]CalendarFocusSpan, error) {
	end = min(end, now)
	if start >= end {
		return nil, nil
	}
	query := insightFocusSpans + `SELECT p.sid,p.a,p.b,s.mode,s.state,coalesce(r.id,0),coalesce(r.title,''),
 coalesce(cast(e.id AS TEXT),''),CASE WHEN e.id IS NULL THEN '' ELSE l.original_key END
 FROM parts p JOIN focus_sessions s ON s.id=p.sid
 LEFT JOIN task_meta m ON m.record_id=s.task_id AND m.deleted_at IS NULL AND m.archived_at IS NULL
 LEFT JOIN records r ON r.id=m.record_id AND r.kind='task'
 LEFT JOIN focus_event_links l ON l.session_id=s.id
 LEFT JOIN calendar_events e ON e.id=l.event_id AND e.deleted_at IS NULL
 AND EXISTS(SELECT 1 FROM calendars WHERE id=e.calendar_id AND archived_at IS NULL)
 AND NOT EXISTS(SELECT 1 FROM calendar_event_exceptions x
 WHERE x.event_id=e.id AND x.original_key=l.original_key AND x.action='cancel')
 LIMIT 10001`
	if density {
		query = insightFocusSpans + `SELECT a,b FROM parts LIMIT 100001`
	}
	rows, err := tx.QueryContext(ctx, query, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var spans []CalendarFocusSpan
	for rows.Next() {
		var s CalendarFocusSpan
		if density {
			err = rows.Scan(&s.Start, &s.End)
		} else {
			err = rows.Scan(&s.ID, &s.Start, &s.End, &s.Mode, &s.State, &s.TaskID, &s.TaskTitle, &s.EventID, &s.OccurrenceID)
		}
		if err != nil {
			return nil, err
		}
		spans = append(spans, s)
	}
	return spans, rows.Err()
}
