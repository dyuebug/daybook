package tasks

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testHabitReport(t *testing.T, db *sql.DB, now time.Time, query string) habitReportData {
	t.Helper()
	request := httptest.NewRequest("GET", "/api/tasks/habit-report?"+query, nil)
	out, err := habitReportAt(db, request, now)
	alertCheck(t, err)
	raw, err := json.Marshal(out)
	alertCheck(t, err)
	if strings.Contains(string(raw), "私人说明") || strings.Contains(string(raw), "私人备注") {
		t.Fatal("统计报告夹带正文或备注")
	}
	var result habitReportData
	alertCheck(t, json.Unmarshal(raw, &result))
	return result
}

func TestHabitReportWindows(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "America/New_York"))
	now := time.Date(2025, 1, 1, 3, 0, 0, 0, time.UTC)
	for query, want := range map[string][2]string{
		"range=today":     {"2024-12-31", "2024-12-31"},
		"range=yesterday": {"2024-12-30", "2024-12-30"},
		"range=week":      {"2024-12-30", "2024-12-31"},
		"range=lastWeek":  {"2024-12-23", "2024-12-29"},
		"range=month":     {"2024-12-01", "2024-12-31"},
		"range=lastMonth": {"2024-11-01", "2024-11-30"},
		"range=year":      {"2024-01-01", "2024-12-31"},
		"range=lastYear":  {"2023-01-01", "2023-12-31"},
		"range=custom&from=2024-03-09&to=2024-03-11": {"2024-03-09", "2024-03-11"},
		"view=streak&range=month&date=2024-02-29":    {"2024-02-01", "2024-02-29"},
		"view=streak&range=week":                     {"2024-12-30", "2025-01-05"},
	} {
		o := testHabitReport(t, db, now, query)
		if o.Today != "2024-12-31" || o.Timezone != "America/New_York" || o.From != want[0] || o.To != want[1] ||
			o.Items == nil || o.Options == nil || o.Categories == nil || o.CategoryOptions == nil || o.Summary.Completion != nil || o.Summary.Rate != nil ||
			o.Days[0].Date != o.From || o.Days[len(o.Days)-1].Date != o.To || o.Days[0].Completion != nil {
			t.Fatal(query, o.habitReportWindow, o.Summary)
		}
	}
	year := testHabitReport(t, db, now, "view=streak&range=year")
	if len(year.Days) != 366 || year.Days[59].Date != "2024-02-29" || year.Prev != "2023-01-01" || year.Next != "" {
		t.Fatal(year.habitReportWindow)
	}
	month := testHabitReport(t, db, now, "view=streak&range=month&date=2024-01-31")
	if month.Next != "2024-02-01" || month.Prev != "2023-12-01" {
		t.Fatal(month.habitReportWindow)
	}
	week := testHabitReport(t, db, now, "view=streak&range=week")
	if len(week.Days) != 7 || week.Days[2].State != "future" || week.Prev != "2024-12-23" || week.Next != "" {
		t.Fatal(week)
	}
	for _, query := range []string{"range=unknown", "range=year&date=2024-01-01", "view=stats&from=2024-01-01", "view=streak&range=custom",
		"range=today&range=month", "range=custom&from=2023-12-30&to=2024-12-31", "range=custom&from=2024-01-01&to=2025-01-01",
		"view=streak&date=2024-02-30", "id=-1", "view=streak&date=2025-01-01", "x=1"} {
		if _, err := habitReportAt(db, httptest.NewRequest("GET", "/?"+query, nil), now); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s => %v", query, err)
		}
	}
	for query, want := range map[string]error{"instance=missing": ErrConflict, "id=12": ErrNotFound} {
		if _, err := habitReportAt(db, httptest.NewRequest("GET", "/?"+query, nil), now); !errors.Is(err, want) {
			t.Fatalf("%s => %v", query, err)
		}
	}
}

func TestHabitReportScoresAndCategory(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	now := habitDate("2025-01-01")
	day := "2024-12-31"
	water := newHabit(t, db, now, habitDef{Name: "饮水", Icon: "glass-water", Category: "健康", StartDate: day, Description: "私人说明",
		Goal: habitGoal{Kind: "quantity", Target: 500, Unit: "mL"}})
	habitHit(t, db, now, water, day, 250)
	quit := newHabit(t, db, now, habitDef{Name: "戒烟", Icon: "leaf", StartDate: day, Goal: habitGoal{Kind: "daily", RecordType: "quit", Target: 0}})
	note := "私人备注"
	habitCall(t, db, now, habitRequest{ID: quit.ID, Version: quit.Version, Action: "confirm", RequestID: "confirm-zero", Date: day, Note: &note}, nil)
	query := "range=custom&from=" + day + "&to=2025-01-01"
	o := testHabitReport(t, db, now, query)
	s := o.Summary
	if s.Planned != 4 || s.Done != 1 || *s.Completion != 38 || *s.Rate != 25 || s.Settled.Planned != 2 || s.Settled.Done != 1 ||
		*s.Settled.Completion != 75 || *s.Settled.Rate != 50 || s.Settled.InProgress != 2 || o.Streak != nil {
		t.Fatal(s)
	}
	if len(o.Days) != 2 || o.Days[0].Recorded != 2 || o.Days[0].State != "partial" || *o.Days[0].Completion != 75 ||
		o.Days[1].Recorded != 0 || o.Days[1].State != "unrecorded" || *o.Days[1].Completion != 0 {
		t.Fatal(o.Days)
	}
	if len(o.Options) != 2 || len(o.CategoryOptions) != 2 || len(o.Categories) != 2 || len(o.Items) != 2 {
		t.Fatal(o)
	}
	for _, group := range o.Categories {
		if group.Name == "健康" && (*group.Settled.Completion != 50 || *group.Settled.Rate != 0) {
			t.Fatal(group)
		}
	}
	filter := testHabitReport(t, db, now, query+"&category=")
	if len(filter.Options) != 2 || len(filter.Items) != 1 || filter.Items[0].ID != quit.ID || testHabitReport(t, db, now, "view=streak&category=").Streak.Current != 1 || *filter.Summary.Settled.Rate != 100 {
		t.Fatal(filter)
	}
}

func TestHabitReportBackfillEditBreak(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	now := habitDate("2025-01-03")
	h := newHabit(t, db, now, habitDef{Name: "阅读", Icon: "book-open", StartDate: "2024-12-30", Goal: habitGoal{Kind: "quantity", Target: 20, Unit: "分钟"}})
	day := "2024-12-31"
	for _, date := range []string{"2024-12-30", "2025-01-01", "2025-01-02"} {
		h = habitHit(t, db, now, h, date, 20)
	}
	check := func(current, longest, total, done int) {
		t.Helper()
		for _, filter := range []string{"", fmt.Sprintf("&id=%d", h.ID)} {
			r := testHabitReport(t, db, now, "view=streak&range=week"+filter)
			if *r.Streak != (reportStreak{current, longest, total, "天"}) || r.Summary.Done != done || r.Summary.Planned != 5 || r.Summary.Settled.Planned != 4 ||
				r.Days[5].State != "future" || r.Days[5].Rate != nil {
				t.Fatal(r)
			}
			if h.Stats.Streak != r.Streak.Current || h.Stats.Longest != r.Streak.Longest {
				t.Fatal(h.Stats, r.Streak)
			}
		}
	}
	check(2, 2, 3, 3)
	h = habitHit(t, db, now, h, day, 20)
	check(4, 4, 4, 4)
	event := habitHomeGet(t, db, now, fmt.Sprintf("&id=%d&date=%s", h.ID, day)).Events[0]
	n := 10.0
	r := habitRequest{ID: h.ID, Version: h.Version, Action: "editEvent", EventID: event.ID, Amount: &n, Date: day, RequestID: "correct"}
	h = habitCall(t, db, now, r, nil).Items[0]
	check(2, 2, 3, 3)
	r.Version, r.RequestID, n = h.Version, "repair", 20
	h = habitCall(t, db, now, r, nil).Items[0]
	check(4, 4, 4, 4)
	r.Version, r.RequestID, r.Action, r.Amount = h.Version, "cancel", "revokeEvent", nil
	h = habitCall(t, db, now, r, nil).Items[0]
	check(2, 2, 3, 3)
}

func TestHabitReportWeekly(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	now := habitDate("2025-01-07")
	h := newHabit(t, db, now, habitDef{Name: "跑步", StartDate: "2024-12-29", Goal: habitGoal{Kind: "weekly", Target: 2}})
	h = habitHit(t, db, now, h, "2025-01-01", 2)
	h = habitHit(t, db, now, h, "2025-01-06", 1)
	q := "range=custom&from=2024-12-29&to=2025-01-07"
	all := testHabitReport(t, db, now, q)
	if all.Streak != nil || all.Summary.Planned != 3 || all.Summary.Settled.Planned != 1 ||
		all.Summary.Settled.Transition != 1 || all.Summary.Settled.InProgress != 1 || all.Summary.Settled.Done != 1 {
		t.Fatal(all)
	}
	// 区间只选周一，周三补录仍应计入这一周，周一自身没有贡献。
	monday := testHabitReport(t, db, now, "range=custom&from=2024-12-30&to=2024-12-30")
	if monday.Summary.Done != 1 || monday.Summary.Planned != 1 || monday.Days[0].Recorded != 0 {
		t.Fatal(monday)
	}
	month := testHabitReport(t, db, now, "range=month")
	if month.Summary.Planned != 1 || *month.Summary.Completion != 50 || *month.Days[0].Completion != 100 || *month.Days[1].Completion != 0 {
		t.Fatal(month)
	}
	today := testHabitReport(t, db, now, "range=today")
	if *today.Summary.Completion != 50 || today.Summary.Planned != 1 || today.Summary.Settled.InProgress != 1 || *today.Days[0].Completion != 0 {
		t.Fatal(today)
	}
	full := testHabitReport(t, db, now, "view=streak&range=week&date=2025-01-01")
	if full.Days[2].State != "non_plan" || full.Days[6].State != "done" || *full.Streak != (reportStreak{1, 1, 1, "天"}) || full.Days[6].Recorded != 1 {
		t.Fatal(full)
	}
	week := testHabitReport(t, db, now, fmt.Sprintf("view=streak&range=week&date=2025-01-01&id=%d", h.ID))
	if *week.Streak != (reportStreak{1, 1, 1, "周"}) || week.Prev != "2024-12-23" || week.Next != "2025-01-06" ||
		week.Days[2].State != "contributed" || week.Days[1].State != "unrecorded" || week.Summary.Done != 1 {
		t.Fatal(week)
	}
}

func TestHabitReportHistoricalScheduleAndGoal(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	now := habitDate("2024-02-28")
	def := habitDef{Name: "复习", Category: "学习", StartDate: "2024-02-26", Goal: habitGoal{Kind: "weekdays", Weekdays: []int{1, 3, 5}, Target: 1}}
	h := newHabit(t, db, now, def)
	h = habitHit(t, db, now, h, "2024-02-26", 1)
	h = habitHit(t, db, now, h, "2024-02-28", 1)
	def.Goal.Target = 2
	h = habitCall(t, db, now, habitRequest{ID: h.ID, Action: "update", Habit: &def, Version: h.Version, RequestID: "goal"}, nil).Items[0]
	if h.GoalFrom != "2024-02-29" {
		t.Fatal(h.GoalFrom)
	}
	change := func(action, day string) {
		now = habitDate(day)
		h = habitCall(t, db, now, habitRequest{ID: h.ID, Action: action, Version: h.Version, Date: day, RequestID: action + "-" + day}, nil).Items[0]
	}
	change("skip", "2024-03-01")
	change("pause", "2024-03-04")
	change("resume", "2024-03-05")
	now = habitDate("2024-03-06")
	h = habitHit(t, db, now, h, "2024-03-06", 1)
	q := fmt.Sprintf("range=custom&from=2024-02-25&to=2024-03-06&id=%d", h.ID)
	r := testHabitReport(t, db, now, q)
	if r.Summary.Planned != 3 || r.Summary.Done != 2 || *r.Summary.Completion != 83 ||
		r.Summary.Settled.Done != 2 || *r.Summary.Settled.Completion != 100 || *testHabitReport(t, db, now, fmt.Sprintf("view=streak&id=%d", h.ID)).Streak != (reportStreak{2, 2, 2, "天"}) {
		t.Fatal(r)
	}
	for idx, state := range map[int]string{0: "before_start", 1: "done", 2: "non_plan", 3: "done", 4: "non_plan", 5: "skipped", 8: "paused", 10: "partial"} {
		if r.Days[idx].State != state {
			t.Fatal(idx, r.Days[idx])
		}
	}
	change("archive", "2024-03-07")
	r = testHabitReport(t, db, now, q)
	legacy := checkHabitReport(t, db, now, r.From, r.To)
	after := testHabitReport(t, db, now, fmt.Sprintf("view=streak&id=%d", h.ID))
	if !r.Items[0].Archived || after.Streak.Current != 0 || after.Streak.Longest != 2 ||
		legacy.habitScore != r.Summary.habitScore || legacy.Settled.habitScore != r.Summary.Settled.habitScore {
		t.Fatal(r)
	}
	habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Date: habitISO(now), Action: "delete", RequestID: "delete-archived"}, nil)
	unfiltered := testHabitReport(t, db, now, "range=lastMonth")
	if len(unfiltered.Items) != 0 || len(unfiltered.Options) != 0 || testHabitReport(t, db, now, "view=streak").Streak.Total != 0 {
		t.Fatal(unfiltered)
	}
}
