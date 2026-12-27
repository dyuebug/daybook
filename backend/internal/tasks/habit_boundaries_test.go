package tasks

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHabitGoalAfterTimezoneRollback(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2026, 12, 23, 0, 10, 0, 0, time.UTC)
	east, err := time.LoadLocation("Asia/Shanghai")
	alertCheck(t, err)
	west, err := time.LoadLocation("America/Los_Angeles")
	alertCheck(t, err)
	d := habitDef{Name: "步行", StartDate: "2026-12-20", Goal: habitGoal{Kind: "quantity", Target: 10, Unit: "分钟"}}
	h := newHabit(t, db, now.In(east).AddDate(0, 0, -1), d)
	change := func(clock time.Time, goal habitGoal, key string) habitResult {
		d.Goal = goal
		out := habitCall(t, db, clock, habitRequest{ID: h.ID, Version: h.Version, RequestID: key, Action: "update", Habit: &d}, nil)
		h = out.Items[0]
		return out
	}
	change(now.In(east), habitGoal{Kind: "quantity", Target: 1, Unit: "km"}, "original")
	h = habitHit(t, db, now.In(east), h, "2026-12-23", 1)
	out := change(now.In(west), habitGoal{Kind: "quantity", Target: 5, Unit: "mile"}, "rollback")
	if h.GoalFrom != "2026-12-24" || h.Day.Goal.Unit != "分钟" || !out.History[0].Done || out.History[0].Goal.Unit != "km" || h.Stats.Total != 0 {
		t.Fatal(h, out.History)
	}
	// 新目标可再次修改。原目标版本不可被覆盖，跨周仍从下一周一开始。
	change(now.In(west), habitGoal{Kind: "weekly", Target: 3, Unit: "次"}, "weekly")
	if h.GoalFrom != "2026-12-28" {
		t.Fatal(h)
	}
	h = habitCall(t, db, now.In(west), habitRequest{ID: h.ID, Version: h.Version, RequestID: "archive", Action: "archive"}, nil).Items[0]
	if h.Stats.Streak != 0 {
		t.Fatal(h.Stats)
	}
	out = habitGet(t, db, now.In(east), h.ID)
	if !out.Items[0].Day.Done || out.Items[0].Day.Goal.Unit != "km" || out.Items[0].Stats.Streak != 1 {
		t.Fatal(out.Items[0])
	}
}

func TestHabitWeeklyTimezoneCutoff(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2026, 12, 23, 0, 10, 0, 0, time.UTC)
	alertCheck(t, SetTimezone(db, "Asia/Shanghai"))
	east, err := Location(db)
	alertCheck(t, err)
	d := habitDef{Name: "锻炼", StartDate: "2026-12-21", Goal: habitGoal{Kind: "weekly", Target: 1}, Reminders: []habitReminder{{Time: "15:00"}}}
	h := newHabit(t, db, now.In(east).AddDate(0, 0, -2), d)
	h = habitHit(t, db, now.In(east), h, "2026-12-23", 1)
	for _, zone := range []string{"America/Los_Angeles", "Asia/Shanghai"} {
		alertCheck(t, SetTimezone(db, zone))
		loc, err := Location(db)
		alertCheck(t, err)
		want := 0
		if zone == "Asia/Shanghai" {
			want = 1
		}
		v := habitGet(t, db, now.In(loc), h.ID)
		item := v.Items[0]
		report := taskStatsData(t, db, now, "range=week&section=habits").(habitReport)
		var met bool
		alertCheck(t, db.QueryRow("SELECT "+HabitMetSQL("?1", "?2"), h.ID, v.Today).Scan(&met))
		if met != (want == 1) || item.Day.Done != met || item.Stats.Streak != want || item.Stats.WeekDone != float64(want) || report.TodayDone != want || report.Done != want || report.Items[0].Streak != want {
			t.Fatal(zone, met, item.Day, item.Stats, report)
		}
		alertCheck(t, DispatchHabitAlerts(db, now))
	}
	notices, err := HabitNotices(db)
	alertCheck(t, err)
	if len(notices) != 1 || notices[0].Date != "2026-12-22" {
		t.Fatal(notices)
	}
	// 达标后取消同周之前的未读提醒。
	habitHit(t, db, now.In(east), h, "2026-12-23", 1)
	notices, err = HabitNotices(db)
	alertCheck(t, err)
	if len(notices) != 0 {
		t.Fatal(notices)
	}
}

func TestHabitCompactReadAndReplay(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2026-12-23")
	d := habitDef{Name: "健身", Icon: "bike", StartDate: "2026-11-01", Description: "训练记录", Goal: habitGoal{Kind: "weekly", Target: 2}}
	a := newHabit(t, db, now, d)
	d.Name, d.Icon = "散步", "footprints"
	b := newHabit(t, db, now, d)
	a = habitHit(t, db, now, a, "2026-11-01", 1)
	b = habitHit(t, db, now, b, "2026-11-01", 1)
	b = habitHit(t, db, now, b, "2026-12-21", 1)
	v, err := habitHTTP(db, httptest.NewRecorder(), httptest.NewRequest("GET", fmt.Sprintf("/api/tasks/habits?id=%d&compact=1", a.ID), nil), now)
	alertCheck(t, err)
	out := v.(habitResult)
	if len(out.History) != 1 || out.Items[0].Stats.Total != 1 || out.Items[0].Description != "训练记录" || out.Items[1].Stats != nil || len(out.Items[1].entries) != 1 || out.Items[1].Day.Progress != 1 {
		t.Fatal(out)
	}
	// 查看 A 时打卡 B。A 同时被另一端修改，必须随返回值刷新已打开的历史。
	habitHit(t, db, now, a, "2026-12-23", 3)
	val := 1.0
	req := habitRequest{Action: "check", RequestID: "hit-b", ID: b.ID, Version: b.Version, Amount: &val, Date: "2026-12-23", DetailID: &a.ID}
	out = habitCall(t, db, now, req, nil)
	if !out.Items[1].Day.Done || len(out.History) != 2 || out.History[0].Amount != 3 || out.Items[0].Stats.Total != 4 {
		t.Fatal(out)
	}
	req.DetailID = nil
	out = habitCall(t, db, now, req, nil)
	if out.Items[1].Stats.Total != 3 || out.History[0].Amount != 1 || out.Items[0].Stats.Total != 4 {
		t.Fatal(out)
	}
}
