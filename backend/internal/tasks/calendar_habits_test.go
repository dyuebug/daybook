package tasks

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestCalendarHabitPeriodAndFuture(t *testing.T) {
	db := openAlertDB(t, filepath.Join(t.TempDir(), "calendar-habits.db"))
	loc, err := time.LoadLocation("America/New_York")
	alertCheck(t, err)
	now := time.Date(2024, 3, 10, 12, 0, 0, 0, loc)
	h := newHabit(t, db, now, habitDef{Name: "阅读", Icon: "book", StartDate: "2024-03-01", Goal: habitGoal{Kind: "weekly", Target: 3}})
	h = habitHit(t, db, now, h, "2024-03-04", 2)
	habitHit(t, db, now, h, "2024-03-08", 1)
	newHabit(t, db, now, habitDef{Name: "周一游泳", Icon: "waves", StartDate: "2024-03-01", EndDate: "2024-03-12", Goal: habitGoal{Kind: "weekdays", Weekdays: []int{1}, Target: 1}})
	tx, err := db.Begin()
	alertCheck(t, err)
	defer tx.Rollback()
	ctx := context.Background()
	snapshot, err := ReadCalendarHabits(ctx, tx, "2024-03-08", "2024-03-19", now)
	alertCheck(t, err)
	alertCheck(t, tx.Commit())
	got := map[string]CalendarHabit{}
	collect := func(_, _ int64, title, _ string, c CalendarHabit) error {
		key := title + c.Day.Date
		if _, ok := got[key]; ok {
			t.Fatalf("重复实例 %s", key)
		}
		got[key] = c
		return nil
	}
	alertCheck(t, snapshot.Visit(ctx, collect))
	if len(got) != 12 {
		t.Fatal(got)
	}
	past := got["阅读2024-03-08"]
	if past.Day.Daily != 1 || past.Day.Progress != 3 || !past.Day.PeriodDone || past.Day.State != "contributed" || past.CanCheckIn() {
		t.Fatal(past)
	}
	today := got["阅读2024-03-10"]
	midnight := time.Date(2024, 3, 10, 0, 0, 0, 0, loc)
	if !today.CanCheckIn() || today.Day.Daily != 0 || today.Day.Progress != 3 || today.DayEnd != midnight.Add(23*time.Hour).Unix() {
		t.Fatal(today)
	}
	future := got["周一游泳2024-03-11"]
	if future.Day.State != "future" || future.CanCheckIn() || future.Day.Recorded {
		t.Fatal(future)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if !errors.Is(snapshot.Visit(cancelled, collect), context.Canceled) {
		t.Fatal("未响应取消")
	}
}

func TestCalendarHabitQuickCheck(t *testing.T) {
	c := CalendarHabit{Today: "2024-02-29", Day: calendarHabitDay{Date: "2024-02-29", Planned: true, Goal: habitGoal{Kind: "daily", Target: 1}}}
	if !c.CanCheckIn() {
		t.Fatal(c)
	}
	c.Day.Recorded, c.Day.Daily = true, 1
	if c.CanCheckIn() {
		t.Fatal("不应重复二值打卡")
	}
	c.Day.Goal.RecordType = "limit"
	if c.CanCheckIn() {
		t.Fatal("已记录时不能确认零值")
	}
	c.Day.Recorded, c.Day.Daily = false, 0
	if !c.CanCheckIn() {
		t.Fatal("未确认零值")
	}
	c.Day.Goal.RecordType = "quantity"
	for metric, mode := range map[string]string{"water": "sum", "steps": "sum", "weight": "exists", "kcal": "sum", "sleep": "sum", "distance": "sum"} {
		c.Link = &calendarLink{Metric: metric, Mode: mode}
		if c.CanCheckIn() != (metric == "water" || metric == "steps") {
			t.Fatal(c.Link)
		}
	}
}
