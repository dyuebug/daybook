package backend

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/tasks"
)

type calendarHabit = tasks.CalendarHabit

func readCalendarHabits(ctx context.Context, tx *sql.Tx, f calendarFilter) (calendarProjection, error) {
	if f.density != nil {
		return readCalendarPoints("habit")(ctx, tx, f)
	}
	loc, err := tasks.Location(tx)
	if err != nil {
		return nil, err
	}
	snapshot, err := tasks.ReadCalendarHabits(ctx, tx, f.window.From, f.window.Until, time.Now().In(loc))
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, limit int) ([]calendarItem, error) {
		var items []calendarItem
		err := snapshot.Visit(ctx, func(id, version int64, name, color string, h calendarHabit) error {
			if len(items) >= limit {
				return calendar.ErrLimit
			}
			key, date := strconv.FormatInt(id, 10), h.Day.Date
			status := "pending"
			if h.Day.State == "future" {
				status = "future"
			} else if h.Day.Done {
				status = "done"
			}
			items = append(items, calendarItem{
				Key: "habit:" + key + ":" + date, Source: "habit", SourceID: key, OccurrenceID: date,
				StartDate: date, day: date, Timezone: loc.String(), AllDay: true, Recurring: true, TimeKind: "target",
				Status: status, Title: name, Version: version, Color: color, Icon: "habit", Habit: &h,
				Navigation:   calendarNavigation{"habit", key},
				Capabilities: calendarCapabilities{View: true, OpenSource: true, CheckIn: h.CanCheckIn()},
			})
			return nil
		})
		return items, err
	}, nil
}
