package tasks

import (
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/storage"
)

func TestHabitScoringQueryPlan(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	for _, r := range []habitRead{{entryDate: "2024-02-29"}, {compactDate: "2024-02-29", detailID: 1}, {periods: []habitEntryRange{{"2024-02-26", "2024-03-03"}}}} {
		for _, special := range []bool{false, true} {
			id := int64(0)
			if r.entryDate != "" {
				id = 1
			}
			query, args := r.entrySQL(id, special)
			plan, err := storage.Query(db, "EXPLAIN QUERY PLAN "+query, planStep, args...)
			alertCheck(t, err)
			steps := strings.Join(plan, " | ")
			t.Log(steps)
			if !strings.Contains(steps, "record_id=? AND date") || strings.Contains(steps, "SCAN e") {
				t.Fatalf("未按习惯和日期查找: %v", plan)
			}
		}
	}
}

func TestHabitScoringExplicitZero(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2025-01-02")
	h := newHabit(t, db, now, habitDef{Name: "戒烟", Category: " 自律 ", StartDate: "2024-12-30", Goal: habitGoal{Kind: "daily", RecordType: "quit", Target: 0}})
	if h.Day.Done || h.Day.Recorded || h.Day.State != "unrecorded" || h.Day.Completion != 0 || h.Category != "自律" || h.Goal.Direction != "quit" {
		t.Fatal(h.Day, h.Category, h.Goal)
	}
	change := func(action, day, key string) {
		h = habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Action: action, Date: day, RequestID: key}, nil).Items[0]
	}
	change("confirm", "2024-12-30", "zero-mon")
	change("skip", "2024-12-31", "skip-tue")
	change("confirm", "2025-01-01", "zero-wed")
	if h.Stats.Streak != 2 || h.Stats.Longest != 2 {
		t.Fatal(h.Stats)
	}
	for date, state := range map[string]string{"2024-12-29": "before_start", "2024-12-30": "done", "2024-12-31": "skipped", "2025-01-01": "done", "2025-01-02": "unrecorded", "2025-01-03": "future"} {
		day := h.day(date)
		if day.State != state || day.Done != (state == "done") || day.Recorded != day.Done || day.Done != (day.Completion == 1) {
			t.Fatal(day)
		}
		var met, planned bool
		alertCheck(t, db.QueryRow("SELECT "+HabitMetSQL("?1", "?2")+","+HabitScheduledSQL("?1", "?2"), h.ID, date).Scan(&met, &planned))
		if met != day.Done || state == "skipped" && planned {
			t.Fatal(date, met, planned)
		}
	}
	r := checkHabitReport(t, db, now, "2024-12-30", "2025-01-02")
	if r.Planned != 3 || r.Done != 2 || r.Settled.Planned != 2 || r.Settled.InProgress != 1 || *r.Settled.AverageCompletion != 1 || len(r.Days[0].IDs) != 1 || len(r.Days[1].IDs) != 0 {
		t.Fatal(r)
	}
	change("confirm", "2025-01-02", "zero-thu")
	if h.Stats.Streak != 3 || !h.Day.Done {
		t.Fatal(h.Stats, h.Day)
	}
	h = habitHit(t, db, now, h, "2025-01-02", 1)
	if h.Day.Done || h.Day.State != "failed" || h.Stats.Streak != 2 || h.Day.Completion != 0 {
		t.Fatal(h.Stats, h.Day)
	}
	var met bool
	alertCheck(t, db.QueryRow("SELECT "+HabitMetSQL("?1", "?2"), h.ID, "2025-01-02").Scan(&met))
	if met {
		t.Fatal("超出上限仍达标")
	}
	h = habitGet(t, db, now.AddDate(0, 0, 1), h.ID).Items[0]
	if h.Stats.Streak != 0 || h.Stats.Longest != 2 {
		t.Fatal(h.Stats)
	}
}

func TestHabitScoringWeekdayAndLimit(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-03-05")
	d := habitDef{Name: "运动", Category: "运动", Step: 0.5, StartDate: "2024-02-27", EndDate: "2024-03-04", Goal: habitGoal{Kind: "weekdays", RecordType: "duration", Target: 1.5, Weekdays: []int{1, 4}, Unit: "小时"}}
	h := newHabit(t, db, now, d)
	h = habitHit(t, db, now, h, "2024-02-29", 0.75)
	if h.Day.State != "partial" || h.Day.Completion != 0.5 || h.Stats.Streak != 0 || h.Step != 0.5 {
		t.Fatal(h.Day, h.Stats)
	}
	h = habitHit(t, db, now, h, "2024-03-04", 2)
	if !h.Day.Done || h.Day.Completion != 1 || h.Day.Amount != 2 || h.day("2024-03-05").State != "ended" || h.day("2024-03-01").State != "non_plan" {
		t.Fatal(h.Day)
	}
	r := checkHabitReport(t, db, now, d.StartDate, habitISO(now))
	if *r.Settled.CompletionRate != 0.5 || *r.Settled.AverageCompletion != 0.75 || r.Settled.Planned != 2 || r.TodayPlanned != 0 {
		t.Fatal(r.Settled)
	}
	r = checkHabitReport(t, db, now, "2024-03-01", "2024-03-03")
	if r.Settled.CompletionRate != nil || r.Settled.AverageCompletion != nil {
		t.Fatal(r)
	}
	h = habitHit(t, db, now, h, "2024-02-29", 0.75)
	if h.Stats.Streak != 2 {
		t.Fatal(h.Stats)
	}
	limit := newHabit(t, db, now, habitDef{Name: "咖啡", Icon: "coffee", StartDate: "2024-03-04", Goal: habitGoal{Kind: "daily", RecordType: "limit", Target: 2}})
	if limit.Day.Done {
		t.Fatal(limit.Day)
	}
	limit = habitHit(t, db, now, limit, "2024-03-04", 2)
	if !limit.Day.Done || limit.Day.Completion != 1 {
		t.Fatal(limit.Day)
	}
	limit = habitHit(t, db, now, limit, "2024-03-04", 0.5)
	if limit.Day.Done || limit.Day.Completion != 0 || !limit.Day.Recorded {
		t.Fatal(limit.Day)
	}
}

func TestHabitScoringWeeklyContributions(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2025-01-07")
	h := newHabit(t, db, now, habitDef{Name: "周目标", StartDate: "2024-12-29", Goal: habitGoal{Kind: "weekly", Target: 2}})
	h = habitHit(t, db, now, h, "2025-01-01", 2)
	day := h.day("2024-12-31")
	if day.Recorded || day.Completion != 0 || !day.PeriodDone || day.PeriodCompletion != 1 || !day.Closed {
		t.Fatal(day)
	}
	r := checkHabitReport(t, db, now, "2024-12-29", "2025-01-07")
	if r.Settled.Transition != 1 || r.Settled.Planned != 1 || r.Settled.Done != 1 || r.Settled.InProgress != 1 || r.Items[0].Streak != 1 {
		t.Fatal(r)
	}
}

func TestHabitScoringReminderAndPause(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	now := habitDate("2025-01-01")
	d := habitDef{Name: "戒酒", StartDate: "2025-01-01", Goal: habitGoal{Kind: "daily", RecordType: "quit"}, Reminders: []habitReminder{{Time: "01:00"}}}
	h := newHabit(t, db, now, d)
	alertCheck(t, DispatchHabitAlerts(db, now.Add(2*time.Hour)))
	notices, err := HabitNotices(db)
	alertCheck(t, err)
	if len(notices) != 1 {
		t.Fatal(notices)
	}
	change := func(action, key string) {
		h = habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Action: action, Date: habitISO(now), RequestID: key}, nil).Items[0]
	}
	change("confirm", "confirm-jan")
	notices, err = HabitNotices(db)
	alertCheck(t, err)
	if len(notices) != 0 {
		t.Fatal(notices)
	}
	now = now.AddDate(0, 0, 1)
	change("pause", "pause-jan")
	if !h.Paused || h.Archived || h.Day.State != "paused" {
		t.Fatal(h)
	}
	now = now.AddDate(0, 0, 2)
	alertCheck(t, DispatchHabitAlerts(db, now.Add(2*time.Hour)))
	notices, err = HabitNotices(db)
	alertCheck(t, err)
	if len(notices) != 0 {
		t.Fatal(notices)
	}
	change("resume", "resume-jan")
	change("confirm", "confirm-again")
	if h.Paused || h.Archived || h.Stats.Streak != 2 || h.Stats.MonthTarget != 2 {
		t.Fatal(h)
	}
}

func TestHabitScoringGoalValidation(t *testing.T) {
	for _, g := range []habitGoal{
		{Kind: "daily", RecordType: "boolean", Target: 2},
		{Kind: "weekly", RecordType: "boolean", Target: 8},
		{Kind: "daily", RecordType: "quantity", Target: 0},
		{Kind: "daily", RecordType: "limit", Target: -1},
		{Kind: "weekly", RecordType: "quit", Target: 0},
		{Kind: "weekdays", Weekdays: []int{1, 1}, RecordType: "duration", Target: 1},
		{Kind: "daily", Direction: "unknown", Target: 1},
		{Kind: "daily", RecordType: "unknown", Target: 1},
	} {
		if g.validate() == nil {
			t.Fatalf("非法目标被接受: %+v", g)
		}
	}
}

func TestHabitScoringLegacyEdit(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2025-01-01")
	d := habitDef{Name: "散步", StartDate: "2025-01-01", Goal: habitGoal{Kind: "daily", Target: 2}}
	extended := d
	extended.Category, extended.Step, extended.Pinned, extended.EndDate = "运动", 2, true, "2025-01-31"
	h := newHabit(t, db, now, extended)
	r := habitRequest{ID: h.ID, Version: h.Version, Action: "update", Habit: &d, RequestID: "edit-old-format"}
	h = habitCall(t, db, now, r, nil).Items[0]
	if h.Category != extended.Category || !h.Pinned || h.Step != 2 || h.EndDate != extended.EndDate {
		t.Fatal(h)
	}
	extended.Goal.RecordType = "limit"
	r.Version, r.RequestID, r.Habit = h.Version, "edit-new-format", &extended
	h = habitCall(t, db, now, r, nil).Items[0]
	r.Version, r.RequestID, r.Habit = h.Version, "reject-old-format", &d
	habitCall(t, db, now, r, ErrConflict)
}
