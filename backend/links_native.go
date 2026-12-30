package backend

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/tasks"
)

// 关系仍由原业务维护，统一工作区只查询当前可见的双向引用。
func (s linkScope) Native(ctx context.Context, tx *sql.Tx, ref EntityRef) ([]RefView, error) {
	if _, err := s.Resolve(ctx, tx, ref); err != nil {
		return nil, err
	}
	var query string
	var args []any
	switch ref.Kind {
	case "task":
		query = `SELECT 'document',document_id,instance,'' FROM task_documents WHERE record_id=? AND instance=?
   UNION ALL SELECT 'focus',id,'','' FROM focus_sessions WHERE task_id=? AND ` + linkFocusVisible
		args = []any{ref.ID, s.KnowledgeInstance, ref.ID}
	case "event":
		query = `SELECT 'note',target_id,'','' FROM calendar_event_relations
    WHERE event_id=?1 AND original_key=?2 AND target_kind='note' AND target_instance=?3
   UNION ALL SELECT 'document',target_id,target_instance,'' FROM calendar_event_relations
    WHERE event_id=?1 AND original_key=?2 AND target_kind='knowledge' AND target_instance=?4
   UNION ALL SELECT 'focus',session_id,'','' FROM focus_event_links JOIN focus_sessions ON id=session_id
    WHERE event_id=?1 AND original_key=?2 AND ` + linkFocusVisible
		args = []any{ref.ID, ref.OccurrenceID, s.Instance, s.KnowledgeInstance}
	case "document", "note":
		query = `SELECT 'event',event_id,'',original_key FROM calendar_event_relations
    WHERE target_kind=?1 AND target_instance=?2 AND target_id=?3`
		args = []any{"note", s.Instance, ref.ID}
		if ref.Kind == "document" {
			query += ` UNION ALL SELECT 'task',record_id,'','' FROM task_documents WHERE instance=?2 AND document_id=?3`
			args = []any{"knowledge", s.KnowledgeInstance, ref.ID}
		}
	case "focus":
		query = `SELECT 'task',task_id,'','' FROM focus_sessions WHERE id=?1 AND task_id IS NOT NULL
    UNION ALL SELECT 'event',event_id,'',original_key FROM focus_event_links WHERE session_id=?1`
		args = []any{ref.ID}
	default:
		return []RefView{}, nil
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var refs []EntityRef
	for rows.Next() {
		r := EntityRef{Instance: s.Instance}
		if err = rows.Scan(&r.Kind, &r.ID, &r.KnowledgeInstance, &r.OccurrenceID); err != nil {
			rows.Close()
			return nil, err
		}
		refs = append(refs, r)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	out := []RefView{}
	for _, r := range refs {
		v, err := s.Resolve(ctx, tx, r)
		// 重复规则变更后，旧实例键可能已经不适用于当前系列。
		if errors.Is(err, calendar.ErrNotFound) || errors.Is(err, calendar.ErrInstance) || errors.Is(err, calendar.ErrInvalid) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// FocusSeconds 以会话为唯一计量单位。任务、日程或直接关联同一会话只算一次。
func (s linkScope) FocusSeconds(ctx context.Context, tx *sql.Tx, refs []EntityRef) (int64, error) {
	seen := map[int64]bool{}
	var seconds int64
	for _, ref := range refs {
		var filter string
		var args []any
		switch ref.Kind {
		case "task":
			filter = "task_id=?"
			args = []any{ref.ID}
		case "event":
			filter = "id IN (SELECT session_id FROM focus_event_links WHERE event_id=? AND original_key=?)"
			args = []any{ref.ID, ref.OccurrenceID}
		case "focus":
			filter = "id=?"
			args = []any{ref.ID}
		default:
			continue
		}
		if _, err := s.Resolve(ctx, tx, ref); err != nil {
			return 0, err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,elapsed FROM focus_sessions WHERE `+linkFocusVisible+` AND `+filter, args...)
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			var id, elapsed int64
			if err = rows.Scan(&id, &elapsed); err != nil {
				rows.Close()
				return 0, err
			}
			if !seen[id] {
				seen[id] = true
				seconds += elapsed
			}
		}
		if err = rows.Close(); err != nil {
			return 0, err
		}
		if err = rows.Err(); err != nil {
			return 0, err
		}
	}
	return seconds, nil
}

// HabitProgress 按个人时区和有效计划，统计每个习惯在闭区间内有记录且达标的天数。
// 复用习惯投影中的健康合并结果，不再累加健康流水。
func (s linkScope) HabitProgress(ctx context.Context, tx *sql.Tx, refs []EntityRef, start, end string) (int64, error) {
	ids := map[int64]bool{}
	for _, r := range refs {
		if r.Kind != "habit" {
			continue
		}
		if _, err := s.Resolve(ctx, tx, r); err != nil {
			return 0, err
		}
		id, _ := strconv.ParseInt(r.ID, 10, 64)
		ids[id] = true
	}
	if len(ids) == 0 {
		return 0, nil
	}
	if !validDiscoveryDay(start) || !validDiscoveryDay(end) || end < start {
		return 0, calendar.ErrInvalid
	}
	zone, err := tasks.Location(tx)
	if err != nil {
		return 0, err
	}
	now := time.Now().In(zone)
	end = min(end, now.Format(time.DateOnly))
	if end < start {
		return 0, nil
	}
	last, _ := time.Parse(time.DateOnly, end)
	until := last.AddDate(0, 0, 1).Format(time.DateOnly)
	snapshot, err := tasks.ReadCalendarHabits(ctx, tx, start, until, now)
	if err != nil {
		return 0, err
	}
	var count int64
	err = snapshot.Visit(ctx, func(id, version int64, name, color string, item tasks.CalendarHabit) error {
		if ids[id] && item.Day.Done && item.Day.Recorded {
			count++
		}
		return nil
	})
	return count, err
}
