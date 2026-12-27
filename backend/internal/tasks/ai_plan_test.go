package tasks

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"
)

func runPlan8(db *sql.DB, now time.Time, mode string, p aiPlanPrefs, items []aiItem, apply bool) error {
	_, err := transaction(db, func(tx *sql.Tx) (int, error) {
		return 0, aiPlan(tx, now, mode, p, items, apply)
	})
	return err
}

func planCandidate(t *testing.T, db *sql.DB, s Schedule, priority int) aiItem {
	t.Helper()
	task, err := Create(db, Task{Title: "计划", Schedule: s, Priority: priority})
	alertCheck(t, err)
	return aiItem{ID: task.ID, Version: task.Version, Original: &task}
}

func TestTaskAIPlanCalendarRecheck(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	now := time.Date(2028, 1, 3, 8, 0, 0, 0, time.UTC)
	p := defaultAIPlan()
	recurring := planCandidate(t, db, Schedule{StartDate: "2028-01-03", StartTime: "09:00", DueDate: "2028-01-03", DueTime: "10:00"}, 0)
	calendarChange(t, db, *recurring.Original, "set", &repeatRule{Unit: "day", Mode: "plan", Interval: 1})
	planCandidate(t, db, Schedule{DueDate: "2028-01-04", DueTime: "09:30"}, 0)
	p.Blocked = []string{"11:20-12:30"}
	p.MaxMinutes = 150
	items := []aiItem{planCandidate(t, db, Schedule{}, 0), planCandidate(t, db, Schedule{}, 0), planCandidate(t, db, Schedule{}, 0)}
	var before, after int
	alertCheck(t, db.QueryRow("SELECT total_changes()").Scan(&before))
	alertCheck(t, runPlan8(db, now, "tomorrow", p, items, false))
	if items[0].StartDate != "2028-01-04" || items[0].StartTime != "10:40" || items[1].StartTime != "13:00" || items[2].StartTime != "" || !strings.Contains(items[2].Warning, "不足") {
		t.Fatal(items)
	}
	alertCheck(t, runPlan8(db, now, "tomorrow", p, items[:2], true))
	bad := items[1]
	bad.Schedule = items[0].Schedule
	if !errors.Is(runPlan8(db, now, "tomorrow", p, []aiItem{items[0], bad}, true), ErrConflict) {
		t.Fatal("建议间冲突未拒绝")
	}
	alertCheck(t, db.QueryRow("SELECT total_changes()").Scan(&after))
	if before != after {
		t.Fatal("排期预览或校验发生写入")
	}
	planCandidate(t, db, Schedule{StartDate: "2028-01-04", StartTime: "10:50"}, 0)
	p.MaxMinutes = 360
	if !errors.Is(runPlan8(db, now, "tomorrow", p, items[:1], true), ErrConflict) {
		t.Fatal("未检查新增日历冲突")
	}
}

func TestTaskAIPlanLimits(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2028, 1, 7, 11, 45, 5, 0, time.UTC)
	p := defaultAIPlan()
	items := []aiItem{
		planCandidate(t, db, Schedule{}, 0),
		planCandidate(t, db, Schedule{DueDate: "2028-01-07", DueTime: "15:00"}, 0),
		planCandidate(t, db, Schedule{StartDate: "2028-01-10"}, 0),
		planCandidate(t, db, Schedule{DueDate: "2028-01-01"}, 3),
		planCandidate(t, db, Schedule{}, 3),
		planCandidate(t, db, Schedule{DueDate: "2028-01-09"}, 0),
	}
	p.FocusLimit = 1
	p.Locked = []int64{items[0].ID}
	items[5].Original.SeriesID = 1
	alertCheck(t, runPlan8(db, now, "week", p, items, false))
	for i, sub := range []string{"锁定", "固定", "工作日", "", "上限", "重复"} {
		if !strings.Contains(items[i].Warning, sub) {
			t.Fatal(i, items[i])
		}
	}
	if !strings.Contains(items[3].Reason, "逾期") || items[3].StartTime != "13:00" {
		t.Fatal(items[3])
	}
	for i := range items {
		if i == 3 {
			continue
		}
		bad := items[i]
		bad.Schedule = items[3].Schedule
		bad.EstimateMinutes = 30
		if i == 4 {
			bad.StartTime = "15:00"
			bad.DueTime = "15:30"
		} else if !errors.Is(runPlan8(db, now, "week", p, []aiItem{bad}, true), ErrConflict) {
			t.Fatal(i, bad)
		}
		if i == 4 && !errors.Is(runPlan8(db, now, "week", p, []aiItem{items[3], bad}, true), ErrConflict) {
			t.Fatal("超过每日重点任务限制")
		}
	}
	alertCheck(t, runPlan8(db, now, "overdue", p, items[3:5], false))
	if items[4].Warning != "任务未逾期" {
		t.Fatal(items[4])
	}
	alertCheck(t, runPlan8(db, now, "replan", p, items[2:3], false))
	if items[2].StartDate != "2028-01-10" {
		t.Fatal(items[2])
	}
}

func TestTaskAIPlanDeadlinesAndDST(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	loc, err := time.LoadLocation("America/New_York")
	alertCheck(t, err)
	alertCheck(t, SetTimezone(db, loc.String()))
	now := time.Date(2028, 3, 12, 1, 45, 0, 0, loc)
	p := defaultAIPlan()
	p.Weekdays = []int{0, 1}
	p.Start = "01:00"
	items := []aiItem{planCandidate(t, db, Schedule{DueDate: "2028-03-12"}, 0)}
	alertCheck(t, runPlan8(db, now, "today", p, items, false))
	if items[0].StartTime != "03:00" {
		t.Fatal(items)
	}
	alertCheck(t, runPlan8(db, now, "today", p, items, true))
	for _, s := range []Schedule{
		{StartDate: "2028-03-12", StartTime: "02:10", DueDate: "2028-03-12", DueTime: "02:40"},
		{StartDate: "2028-03-13", StartTime: "09:00", DueDate: "2028-03-13", DueTime: "09:30"},
		{StartDate: "2028-03-12", StartTime: "09:00", DueDate: "2028-03-12", DueTime: "09:45"},
		{StartDate: "2028-03-12", StartTime: "10:05", DueDate: "2028-03-12", DueTime: "09:55"},
		{StartDate: "2028-03-12", StartTime: "01:00", DueDate: "2028-03-12", DueTime: "01:30"},
		{StartDate: "2028-03-12", StartTime: "12:00", DueDate: "2028-03-12", DueTime: "12:30"},
	} {
		items[0].Schedule = s
		if !errors.Is(runPlan8(db, now, "unscheduled", p, items, true), ErrConflict) {
			t.Fatal(s)
		}
	}
}

func TestTaskAIPlanDSTBufferAndBudget(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	loc, err := time.LoadLocation("America/New_York")
	alertCheck(t, err)
	alertCheck(t, SetTimezone(db, loc.String()))
	p := defaultAIPlan()
	p.Weekdays, p.Start = []int{0}, "01:00"
	now := time.Date(2028, 3, 12, 0, 0, 0, 0, loc)
	planCandidate(t, db, Schedule{StartDate: "2028-03-12", StartTime: "01:00", DueDate: "2028-03-12", DueTime: "01:55"}, 0)
	items := []aiItem{planCandidate(t, db, Schedule{}, 0)}
	alertCheck(t, runPlan8(db, now, "today", p, items, false))
	if items[0].StartTime != "03:05" {
		t.Errorf("跳时时仍应留出 10 分钟间隔，得到 %s", items[0].StartTime)
	}
	items[0].StartTime, items[0].DueTime = "03:00", "03:30"
	if !errors.Is(runPlan8(db, now, "today", p, items, true), ErrConflict) {
		t.Error("跳时后的实际间隔只有 5 分钟")
	}

	// 回拨日 01:00 至 02:00 实际占用两小时。
	now = time.Date(2028, 11, 5, 0, 0, 0, 0, loc)
	planCandidate(t, db, Schedule{StartDate: "2028-11-05", StartTime: "01:00", DueDate: "2028-11-05", DueTime: "02:00"}, 0)
	p.MaxMinutes = 149
	alertCheck(t, runPlan8(db, now, "today", p, items, false))
	if !strings.Contains(items[0].Warning, "剩余计划时长不足") {
		t.Errorf("回拨时不应超过每日限额，得到 %+v", items[0])
	}
	items[0].Schedule = Schedule{StartDate: "2028-11-05", StartTime: "03:00", DueDate: "2028-11-05", DueTime: "03:30"}
	if !errors.Is(runPlan8(db, now, "today", p, items, true), ErrConflict) {
		t.Error("未阻止回拨日超额排期")
	}
}

func TestTaskAIPlanDSTAcrossMidnight(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	loc, err := time.LoadLocation("America/New_York")
	alertCheck(t, err)
	alertCheck(t, SetTimezone(db, loc.String()))
	now := time.Date(2028, 3, 11, 23, 0, 0, 0, loc)
	p := defaultAIPlan()
	p.Weekdays, p.Start, p.End, p.Buffer = []int{6, 0}, "03:00", "23:59", 180
	items := []aiItem{planCandidate(t, db, Schedule{}, 0), planCandidate(t, db, Schedule{}, 0)}
	alertCheck(t, runPlan8(db, now, "week", p, items, false))
	if items[0].DueTime != "23:30" || items[1].StartTime != "03:30" {
		t.Errorf("同次排期未留足跨午夜间隔，得到 %s 和 %s", items[0].DueTime, items[1].StartTime)
	}
	planCandidate(t, db, items[0].Schedule, 0)
	alertCheck(t, runPlan8(db, now, "tomorrow", p, items[1:], false))
	if items[1].StartTime != "03:30" {
		t.Errorf("未留足前一日固定安排后的间隔，得到 %s", items[1].StartTime)
	}
}

func TestTaskAIPlanSettings(t *testing.T) {
	for _, change := range []func(*aiPlanPrefs){
		func(p *aiPlanPrefs) { p.End = "08:00" },
		func(p *aiPlanPrefs) { p.LunchEnd = "" },
		func(p *aiPlanPrefs) { p.Weekdays = []int{0, 0} },
		func(p *aiPlanPrefs) { p.Blocked = []string{"09:00-25:00"} },
		func(p *aiPlanPrefs) { p.FocusLimit = -1 },
		func(p *aiPlanPrefs) { p.Buffer = 181 },
		func(p *aiPlanPrefs) { p.Locked = []int64{-1} },
	} {
		p := defaultAIPlan()
		change(&p)
		if !errors.Is(p.validate(), ErrInvalid) {
			t.Fatal(p)
		}
	}
}

func TestTaskAIPlanMidnight(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2028, 1, 3, 23, 0, 0, 0, time.UTC)
	p := defaultAIPlan()
	p.Start, p.End = "00:00", "23:59"
	p.DefaultMinutes = 55
	items := []aiItem{planCandidate(t, db, Schedule{}, 0), planCandidate(t, db, Schedule{}, 0)}
	alertCheck(t, runPlan8(db, now, "week", p, items, false))
	if items[0].DueTime != "23:55" || items[1].StartTime != "00:05" {
		t.Fatal(items)
	}
	planCandidate(t, db, items[0].Schedule, 0)
	alertCheck(t, runPlan8(db, now, "tomorrow", p, items[1:], false))
	if items[1].StartTime != "00:05" {
		t.Fatal(items)
	}
	items[1].StartTime, items[1].DueTime = "00:03", "00:58"
	if !errors.Is(runPlan8(db, now, "tomorrow", p, items[1:], true), ErrConflict) {
		t.Fatal("午夜缓冲失效")
	}
}

func TestTaskAIPlanLocalConfirm(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	instance, err := instanceID(db)
	alertCheck(t, err)
	p := defaultAIPlan()
	p.Weekdays = []int{0, 1, 2, 3, 4, 5, 6}
	_, err = (aiRequest{Action: "settings", Instance: instance, Settings: &aiSettings{Plan: p}}).run(t.Context(), db, nil)
	alertCheck(t, err)
	a, b := planCandidate(t, db, Schedule{}, 1), planCandidate(t, db, Schedule{}, 3)
	q := aiRequest{Action: "local", Op: "plan", Mode: "tomorrow", Instance: instance, IDs: []int64{a.ID, b.ID}}
	value, err := q.run(t.Context(), db, nil)
	alertCheck(t, err)
	preview := value.(map[string]any)
	q.Items = preview["items"].([]aiItem)
	q.Stamp = preview["stamp"].(int64)
	q.Snapshot = preview["snapshot"].(string)
	if q.Items[0].ID != b.ID || q.Items[1].ID != a.ID || q.Items[1].StartTime != "09:40" {
		t.Fatal(q.Items)
	}
	planCandidate(t, db, q.Items[1].Schedule, 0)
	q.Action, q.Confirm, q.RequestID = "apply", true, "test-plan-local-confirm"
	if _, err = q.run(t.Context(), db, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("应在提交时阻止冲突，实际 %v", err)
	}
	read, err := Get(db, b.ID)
	alertCheck(t, err)
	if read.Version != b.Version || read.StartTime != "" {
		t.Fatal("第二项冲突时第一项被写入", read)
	}
	q.Items = q.Items[:1]
	for range 2 {
		_, err = q.run(t.Context(), db, nil)
		alertCheck(t, err)
	}
	read, err = Get(db, b.ID)
	alertCheck(t, err)
	if read.Version != b.Version+1 || read.Schedule != q.Items[0].Schedule || read.EstimateMinutes != p.DefaultMinutes {
		t.Fatal("未能按确认内容幂等保存", read)
	}
}
