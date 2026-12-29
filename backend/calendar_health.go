package backend

import (
	"context"
	"database/sql"
	"strconv"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/records"
)

type calendarHealth = records.CalendarHealth

func readCalendarHealth(ctx context.Context, tx *sql.Tx, f calendarFilter) (calendarProjection, error) {
	w := f.window
	var items []calendarItem
	var err error
	if f.density != nil {
		err = records.CalendarHealthDays(ctx, tx, w.From, w.Until, f.density)
	} else {
		err = records.ReadCalendarHealth(ctx, tx, w.From, w.Until, func(r records.CalendarHealthRow) error {
			if len(items) >= 10000 {
				return calendar.ErrLimit
			}
			items = append(items, calendarHealthItem(r))
			return nil
		})
	}
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, limit int) ([]calendarItem, error) {
		if len(items) > limit {
			return nil, calendar.ErrLimit
		}
		return items, ctx.Err()
	}, nil
}

func calendarHealthItem(r records.CalendarHealthRow) calendarItem {
	item := calendarItem{
		Source: "health", SourceID: r.Metric, OccurrenceID: r.Date, Title: r.Name, Icon: r.Metric,
		StartDate: r.Date, day: r.Date, Clock: r.Clock, AllDay: true, TimeKind: "summary", Health: &r.CalendarHealth,
		Capabilities: calendarCapabilities{View: true, OpenSource: true},
	}
	if r.Metric == "med" {
		item.SourceID, item.OccurrenceID = strconv.FormatInt(r.ID, 10), "business"
		item.TimeKind, item.Version, item.Title = "business", r.Version, records.PublicTitle("med", "", "")
		item.Status = "pending"
		if r.Done {
			item.Status = "done"
		}
	}
	item.Key = "health:" + item.SourceID + ":" + item.OccurrenceID
	item.Navigation = calendarNavigation{r.Metric, item.SourceID}
	return item
}
