package tasks

import (
	"database/sql"
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func checkHabitReport(t *testing.T, db *sql.DB, now time.Time, from, to string) habitReport {
	t.Helper()
	w, err := insightPeriod(now, "custom", from, to)
	alertCheck(t, err)
	tx, err := db.Begin()
	alertCheck(t, err)
	defer tx.Rollback()
	v, err := insightHabits(tx, w)
	alertCheck(t, err)
	report := v.(habitReport)
	overview, err := insightHabitOverview(tx, w)
	alertCheck(t, err)
	if report.habitOverview != overview.(habitOverview) {
		t.Fatalf("区间与总览不一致 %+v / %+v", report.habitOverview, overview)
	}
	return report
}

func TestHabitWeeklyExplicitZero(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2025-01-07")
	const from, to = "2024-12-30", "2025-01-05"
	h := newHabit(t, db, now, habitDef{Name: "练习", StartDate: from, Goal: habitGoal{Kind: "weekly", RecordType: "boolean", Target: 1}})
	h = habitCall(t, db, now, habitRequest{Action: "skip", ID: h.ID, Version: h.Version, Date: from, RequestID: "skip-mon"}, nil).Items[0]
	if s := checkHabitReport(t, db, now, from, to).Settled; s.Unrecorded != 1 {
		t.Fatal(s)
	}
	h = habitCall(t, db, now, habitRequest{Action: "confirm", ID: h.ID, Version: h.Version, Date: "2025-01-01", RequestID: "zero-wed"}, nil).Items[0]
	if s := checkHabitReport(t, db, now, from, to).Settled; s.Unrecorded != 0 || s.Planned != 1 || s.Done != 0 {
		t.Errorf("确认零后的周结算 %+v", s)
	}
	h = habitHit(t, db, now, h, "2025-01-02", 1)
	if d := h.day("2025-01-01"); !d.Recorded || d.State != "failed" || d.Completion != 0 || !d.Done || !d.PeriodDone {
		t.Errorf("达标周的零贡献日 %+v", d)
	}
	if s := checkHabitReport(t, db, now, from, to).Settled; s.Unrecorded != 0 || s.Done != 1 {
		t.Fatal(s)
	}
}

func TestInsightHabitsWeeklyPeriod(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2025-01-27")
	weekly := newHabit(t, db, now, habitDef{Icon: "run", Name: "运动", StartDate: "2024-12-30", Goal: habitGoal{Kind: "weekly", Target: 3}})
	weekly = habitHit(t, db, now, weekly, "2025-01-02", 3)
	weekly = habitHit(t, db, now, weekly, "2025-01-06", 1)
	weekly = habitHit(t, db, now, weekly, "2025-01-27", 3)
	days := newHabit(t, db, now, habitDef{Icon: "book", Name: "阅读", StartDate: "2024-12-30", Goal: habitGoal{Kind: "weekdays", Target: 1, Weekdays: []int{1, 3, 5}}})
	for _, d := range []string{"2024-12-30", "2025-01-01", "2025-01-03", "2025-01-06"} {
		days = habitHit(t, db, now, days, d, 1)
	}
	v := checkHabitReport(t, db, now, "2024-12-30", "2025-01-08")
	if v.TodayDone != 1 || v.TodayPlanned != 2 || v.Done != 5 || v.Planned != 7 {
		t.Fatal(v.habitOverview)
	}
	if !slices.Equal(v.Weeks, []habitPeriod{{"2024-12-30", habitScore{4, 4}}, {"2025-01-06", habitScore{1, 3}}}) ||
		!slices.Equal(v.Months, []habitPeriod{{"2024-12", habitScore{2, 2}}, {"2025-01", habitScore{3, 5}}}) {
		t.Fatal(v.Weeks, v.Months)
	}
	if len(v.Days) != 10 || !slices.Equal(v.Days[3].IDs, []int64{weekly.ID}) || !slices.Equal(v.Days[7].IDs, []int64{weekly.ID, days.ID}) {
		t.Fatal(v.Days)
	}
	if len(v.Items) != 2 || v.Items[0].Streak != 1 || v.Items[0].Unit != "周" || v.Items[1].Longest != 4 || v.Items[1].Unit != "天" {
		t.Fatal(v.Items)
	}
	// 1 月 2 日的实际打卡继续可见，跨月周目标归 12 月 30 日，只计一次。
	v = checkHabitReport(t, db, now, "2025-01-01", "2025-01-05")
	if v.Items[0].Planned != 0 || v.Done != 2 || v.Planned != 2 || !slices.Equal(v.Days[1].IDs, []int64{weekly.ID}) {
		t.Fatal(v)
	}
}

func TestInsightHabitsGoalPauseAndCancel(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2024, 2, 29, 0, 10, 0, 0, time.FixedZone("UTC+8", 8*3600))
	d := habitDef{Icon: "water", Name: "饮水", StartDate: "2024-02-28", Goal: habitGoal{Kind: "quantity", Target: 0.5, Unit: "升"}}
	h := newHabit(t, db, now, d)
	h = habitHit(t, db, now, h, "2024-02-28", 0.3)
	h = habitHit(t, db, now, h, "2024-02-29", 0.5)
	d.Goal.Target = 0.6
	h = habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Action: "update", Habit: &d, RequestID: "stats-target"}, nil).Items[0]
	h = habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Action: "archive", RequestID: "stats-archive"}, nil).Items[0]
	v := checkHabitReport(t, db, now, d.StartDate, "2024-02-29")
	if !v.Items[0].Archived || v.TodayPlanned != 0 || v.Done != 1 || v.Planned != 2 || len(v.Days[0].IDs) != 1 {
		t.Fatal(v)
	}
	now = now.AddDate(0, 0, 4)
	h = habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Action: "restore", RequestID: "stats-restore"}, nil).Items[0]
	h = habitHit(t, db, now, h, "2024-03-04", 0.6)
	v = checkHabitReport(t, db, now, d.StartDate, "2024-03-04")
	if v.TodayDone != 1 || v.TodayPlanned != 1 || v.Done != 2 || v.Planned != 3 || v.Items[0].Streak != 2 || v.Items[0].Longest != 2 {
		t.Fatal(v)
	}
	habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Action: "cancel", Date: "2024-02-29", RequestID: "stats-cancel"}, nil)
	v = checkHabitReport(t, db, now, d.StartDate, "2024-03-04")
	if v.Done != 1 || v.Planned != 3 || v.Items[0].Streak != 1 || len(v.Days[1].IDs) != 0 {
		t.Fatal(v)
	}
}

func TestInsightHabitsEmpty(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	v := checkHabitReport(t, db, habitDate("2024-03-04"), "2024-03-04", "2024-03-04")
	b, err := json.Marshal(v)
	alertCheck(t, err)
	var data map[string]any
	alertCheck(t, json.Unmarshal(b, &data))
	if data["done"] != float64(0) || data["planned"] != float64(0) || data["items"] == nil || v.TodayPlanned != 0 || len(v.Days) != 1 || v.Days[0].IDs == nil {
		t.Fatal(string(b))
	}
}
