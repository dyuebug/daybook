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

// 开始与截止是任务时区的日期标记，执行块独立按实际秒查询。
// 不读取 records.date 的兼容投影，避免漏掉无截止任务或把截止当成执行时间。
func readCalendarTasks(ctx context.Context, tx *sql.Tx, f calendarFilter) (calendarProjection, error) {
	w := f.window
	loc, err := tasks.Location(tx)
	if err != nil {
		return nil, err
	}
	marks, err := taskDateMarks(ctx, tx, f, loc.String())
	if err != nil {
		return nil, err
	}
	now := time.Now().In(loc)
	var previews []tasks.CalendarPreview
	var counts map[string]int
	var blocks []tasks.Task
	var spans []tasks.TimeBlock
	if f.density != nil {
		counts, err = tasks.CalendarPreviewDays(ctx, tx, w.From, w.Until, now)
		if err == nil {
			spans, err = tasks.TimeBlockSpans(ctx, tx, w.Start, w.End)
		}
	} else {
		previews, err = tasks.CalendarPreviews(ctx, tx, w.From, w.Until, now)
		if err == nil {
			blocks, err = tasks.TimeBlocks(ctx, tx, w.Start, w.End)
		}
	}
	if errors.Is(err, tasks.ErrInvalid) {
		return nil, calendar.ErrLimit
	}
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, limit int) ([]calendarItem, error) {
		if f.density != nil {
			for day, n := range counts {
				f.density[day] += n
			}
			days := w.Days()
			for _, b := range spans {
				countCalendarSpan(f.density, days, calendar.Occurrence{Timing: calendar.Timing{StartAt: &b.StartAt, EndAt: &b.EndAt}})
			}
		}
		for _, p := range previews {
			day, clock := p.Legacy()
			if day < w.From || day >= w.Until {
				continue
			}
			if len(marks) >= limit {
				return nil, calendar.ErrLimit
			}
			item := taskCalendarItem(p.Task, "preview", p.SourceID)
			item.TimeKind = "preview"
			item.Ordinal = p.Ordinal
			item.Key += ":" + strconv.Itoa(p.Ordinal)
			item.OccurrenceID = "preview:" + strconv.Itoa(p.Ordinal)
			item.day, item.StartDate, item.Clock, item.Timezone = day, day, clock, loc.String()
			item.Capabilities = calendarCapabilities{View: true, OpenSource: true}
			marks = append(marks, item)
		}
		for _, t := range blocks {
			b := t.TimeBlock
			if len(marks) >= limit {
				return nil, calendar.ErrLimit
			}
			item := taskCalendarItem(t, "block", t.ID)
			item.BlockID = t.BlockID
			if !t.IsPrimaryBlock() {
				item.Key += ":" + strconv.FormatInt(t.BlockID, 10)
			}
			item.AllDay, item.TimeKind, item.Timezone = false, "planned", b.Timezone
			start := time.Unix(b.StartAt, 0).In(w.Location)
			item.Start, item.End = start.Format(time.RFC3339), time.Unix(b.EndAt, 0).In(w.Location).Format(time.RFC3339)
			item.day, item.unix = max(w.From, start.Format(time.DateOnly)), b.StartAt
			item.Capabilities.Move, item.Capabilities.Resize = t.Status != tasks.Done, t.Status != tasks.Done
			marks = append(marks, item)
		}
		if len(marks) > limit {
			return nil, calendar.ErrLimit
		}
		return marks, ctx.Err()
	}, nil
}

func taskCalendarItem(t tasks.Task, role string, id int64) calendarItem {
	source := strconv.FormatInt(id, 10)
	status := t.Status
	if status == tasks.Todo {
		status = "pending"
	}
	return calendarItem{
		Key: "task:" + source + ":" + role, Source: "task", SourceID: source, OccurrenceID: role,
		Priority: &t.Priority, Title: t.Title, Status: status, Version: t.Version, Recurring: t.SeriesID > 0,
		Icon: "task", AllDay: true, TimeKind: role, Navigation: calendarNavigation{"task", source},
		Capabilities: calendarCapabilities{View: true, OpenSource: true, Edit: true, Complete: true, Focus: t.Status != tasks.Done},
	}
}

func taskDateMarks(ctx context.Context, tx *sql.Tx, f calendarFilter, zone string) ([]calendarItem, error) {
	// 分开查两个端点，同一任务同日开始和截止也各有明确角色。
	const dates = `WITH dates(id,day,clock,role) AS (
 SELECT record_id,due_date,due_time,'deadline' FROM task_meta
 WHERE deleted_at IS NULL AND archived_at IS NULL AND due_date>=?1 AND due_date<?2
 UNION ALL
 SELECT record_id,start_date,start_time,'target' FROM task_meta
 WHERE deleted_at IS NULL AND archived_at IS NULL AND start_date>=?1 AND start_date<?2) `
	query := dates + `SELECT d.day,d.clock,d.role,m.record_id,m.priority,m.status,m.version,coalesce(m.series_id,0),r.title
 FROM dates d JOIN task_meta m ON d.id=m.record_id JOIN records r ON r.id=d.id LIMIT 10001`
	if f.density != nil {
		query = dates + "SELECT day,count(*) FROM dates GROUP BY day"
	}
	rows, err := tx.QueryContext(ctx, query, f.window.From, f.window.Until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []calendarItem
	for rows.Next() {
		var day, clock, role string
		if f.density != nil {
			var n int
			if err = rows.Scan(&day, &n); err != nil {
				return nil, err
			}
			f.density[day] += n
			continue
		}
		if len(items) >= 10000 {
			return nil, calendar.ErrLimit
		}
		var t tasks.Task
		if err = rows.Scan(&day, &clock, &role, &t.ID, &t.Priority, &t.Status, &t.Version, &t.SeriesID, &t.Title); err != nil {
			return nil, err
		}
		item := taskCalendarItem(t, role, t.ID)
		item.day, item.StartDate, item.Clock, item.Timezone = day, day, clock, zone
		items = append(items, item)
	}
	return items, rows.Err()
}
