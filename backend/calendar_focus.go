package backend

import (
	"context"
	"database/sql"
	"sort"
	"strconv"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/tasks"
)

type calendarFocus struct {
	Mode         string `json:"mode"`
	State        string `json:"state"`
	TaskID       int64  `json:"taskId"`
	TaskTitle    string `json:"taskTitle"`
	Seconds      int64  `json:"seconds"`
	EventID      string `json:"eventId"`
	OccurrenceID string `json:"occurrenceId"`
}

// 与效率复盘使用相同秒级区间。按显示时区自然日切片，暂停间隙不会形成时间块。
func readCalendarFocus(ctx context.Context, tx *sql.Tx, f calendarFilter) (calendarProjection, error) {
	w := f.window
	spans, err := tasks.CalendarFocusSpans(ctx, tx, w.Start, w.End, time.Now().Unix(), f.density != nil)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, limit int) ([]calendarItem, error) {
		days := w.Days()
		var items []calendarItem
		if f.density != nil {
			limit = 100000
		}
		if len(spans) > limit {
			return nil, calendar.ErrLimit
		}
		for _, s := range spans {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if f.density != nil {
				countCalendarSpan(f.density, days, calendar.Occurrence{Timing: calendar.Timing{StartAt: &s.Start, EndAt: &s.End}})
				continue
			}
			first := sort.Search(len(days), func(i int) bool { return days[i].End > s.Start })
			for _, d := range days[first:] {
				if d.Start >= s.End {
					break
				}
				a, b := max(s.Start, d.Start), min(s.End, d.End)
				if a >= b {
					continue
				}
				if len(items) >= limit {
					return nil, calendar.ErrLimit
				}
				items = append(items, focusCalendarItem(s, d, a, b))
			}
		}
		return items, ctx.Err()
	}, nil
}

func focusCalendarItem(s tasks.CalendarFocusSpan, d calendar.Window, a, b int64) calendarItem {
	// 不使用末端时间作键，运行尾段增长或暂停封口时保持同一片段身份。
	id, part := strconv.FormatInt(s.ID, 10), strconv.FormatInt(a, 10)
	title := "实际专注"
	if s.TaskTitle != "" {
		title += " · " + s.TaskTitle
	}
	return calendarItem{
		Key: "focus:" + id + ":" + part, Source: "focus", SourceID: id, OccurrenceID: part, Title: title,
		Start:    time.Unix(a, 0).In(d.Location).Format(time.RFC3339),
		End:      time.Unix(b, 0).In(d.Location).Format(time.RFC3339),
		Timezone: d.Zone, day: d.From, unix: a, TimeKind: "actual", Icon: "focus", Status: s.State,
		Capabilities: calendarCapabilities{View: true, OpenSource: true}, Navigation: calendarNavigation{"focus", id},
		Focus: &calendarFocus{Mode: s.Mode, State: s.State, TaskID: s.TaskID, TaskTitle: s.TaskTitle,
			Seconds: b - a, EventID: s.EventID, OccurrenceID: s.OccurrenceID},
	}
}
