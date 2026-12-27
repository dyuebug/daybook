package tasks

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func habitCall(t *testing.T, db *sql.DB, now time.Time, r habitRequest, want error) habitResult {
	t.Helper()
	instance, err := instanceID(db)
	alertCheck(t, err)
	if r.Instance == "" {
		r.Instance = instance
	}
	body, err := json.Marshal(r)
	alertCheck(t, err)
	v, err := habitHTTP(db, httptest.NewRecorder(), httptest.NewRequest("POST", "/api/tasks/habits", bytes.NewReader(body)), now)
	if !errors.Is(err, want) {
		t.Fatalf("%s %s: got %v want %v", r.Action, r.Date, err, want)
	}
	if err != nil {
		return habitResult{}
	}
	return v.(habitResult)
}
func habitGet(t *testing.T, db *sql.DB, now time.Time, id int64) habitResult {
	t.Helper()
	v, err := habitHTTP(db, httptest.NewRecorder(), httptest.NewRequest("GET", fmt.Sprintf("/api/tasks/habits?id=%d", id), nil), now)
	alertCheck(t, err)
	return v.(habitResult)
}
func newHabit(t *testing.T, db *sql.DB, now time.Time, d habitDef) *habit {
	t.Helper()
	out := habitCall(t, db, now, habitRequest{Action: "create", RequestID: "create-" + d.Icon, Habit: &d}, nil)
	for _, h := range out.Items {
		if h.ID == out.ID {
			return h
		}
	}
	t.Fatal("未找到新习惯")
	return nil
}
func habitHit(t *testing.T, db *sql.DB, now time.Time, h *habit, date string, amount float64) *habit {
	t.Helper()
	r := habitRequest{Action: "check", RequestID: fmt.Sprintf("check-%d-%d", h.ID, h.Version), ID: h.ID, Version: h.Version, Date: date, Amount: &amount}
	out := habitCall(t, db, now, r, nil)
	for _, it := range out.Items {
		if it.ID == h.ID {
			return it
		}
	}
	t.Fatal("打卡后记录丢失")
	return nil
}

func TestHabitQuantityReplayAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "habit.db")
	db := openAlertDB(t, path)
	now := habitDate("2024-02-29")
	task, err := Create(db, Task{Title: "关联任务"})
	alertCheck(t, err)
	h := newHabit(t, db, now, habitDef{Name: "阅读", StartDate: "2024-02-28", TaskID: task.ID, Goal: habitGoal{Kind: "quantity", Target: 0.3, Unit: "小时"}})
	amount, note := 0.1, "前言"
	r := habitRequest{Action: "check", ID: h.ID, Version: h.Version, Amount: &amount, Note: &note, Date: "2024-02-29", RequestID: "fraction"}
	for i := 0; i < 2; i++ {
		got := habitCall(t, db, now, r, nil)
		if got.Items[0].Day.Amount != 0.1 || got.Items[0].Day.Done || len(got.Month) != 29 || len(got.History) != 1 {
			t.Fatal(got)
		}
		h = got.Items[0]
	}
	amount = 0.2
	habitCall(t, db, now, r, ErrConflict)
	r.RequestID = "stale"
	habitCall(t, db, now, r, ErrConflict)
	h = habitHit(t, db, now, h, "2024-02-29", 0.2)
	if !h.Day.Done || h.Day.Amount != 0.3 || h.Day.Note != note || h.Stats.Total != 0.3 || h.TaskID != task.ID {
		t.Fatal(h)
	}
	var n int
	alertCheck(t, db.QueryRow("SELECT count(*) FROM checks WHERE record=?", h.ID).Scan(&n))
	if n != 1 {
		t.Fatal(n)
	}
	alertCheck(t, db.Close())
	db = openAlertDB(t, path)
	out := habitGet(t, db, now, h.ID)
	if out.Month[28].Note != note || !out.Month[28].Done || out.Items[0].Stats.Streak != 1 {
		t.Fatal(out)
	}
	r.Version = h.Version
	r.Date = "2024-03-01"
	habitCall(t, db, now, r, ErrInvalid)
	r.Date = "2024-02-29"
	amount = 0.12345
	habitCall(t, db, now, r, ErrInvalid)
	r.Action, r.Amount, r.Note = "cancel", nil, nil
	out = habitCall(t, db, now, r, nil)
	if out.Items[0].Stats.Total != 0 || len(out.History) != 0 {
		t.Fatal(out)
	}
	alertCheck(t, db.QueryRow("SELECT count(*) FROM checks WHERE record=?", h.ID).Scan(&n))
	if n != 0 {
		t.Fatal(n)
	}
}

func TestHabitRetainsTaskUntilPurge(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-03-11")
	task, err := Create(db, Task{Title: "关联任务"})
	alertCheck(t, err)
	d := habitDef{Name: "运动", StartDate: "2024-03-11", TaskID: task.ID, Goal: habitGoal{Kind: "daily", Target: 1}, Reminders: []habitReminder{{Time: "08:00"}}}
	h := newHabit(t, db, now, d)
	h = habitHit(t, db, now, h, d.StartDate, 1)
	_, err = db.Exec("UPDATE task_meta SET archived_at=? WHERE record_id=?", now.Unix(), task.ID)
	alertCheck(t, err)
	d.Name = "早操"
	habitCall(t, db, now, habitRequest{Action: "create", Habit: &d, RequestID: "archived-link"}, ErrInvalid)
	h = habitCall(t, db, now, habitRequest{Action: "update", ID: h.ID, Version: h.Version, Habit: &d, RequestID: "retain-link"}, nil).Items[0]
	if h.TaskID != task.ID || h.Name != d.Name || len(h.Reminders[0].Weekdays) != 7 {
		t.Fatal(h)
	}
	_, err = db.Exec("DELETE FROM records WHERE id=?", task.ID)
	alertCheck(t, err)
	out := habitGet(t, db, now, h.ID)
	if out.Items[0].TaskID != 0 || out.Items[0].Version != h.Version+1 || len(out.History) != 1 {
		t.Fatal(out)
	}
}

func TestHabitWeekdaysHistoryAndArchive(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-03-11")
	d := habitDef{Name: "跑步", StartDate: "2024-03-04", Goal: habitGoal{Kind: "weekdays", Target: 1, Weekdays: []int{1, 3, 5}}}
	h := newHabit(t, db, now, d)
	for _, date := range []string{"2024-03-04", "2024-03-08", "2024-03-11"} {
		h = habitHit(t, db, now, h, date, 1)
	}
	if h.Stats.Streak != 2 || h.Stats.MonthRate != 75 {
		t.Fatal(h.Stats)
	}
	h = habitHit(t, db, now, h, "2024-03-06", 1)
	if h.Stats.Streak != 4 || h.Stats.Longest != 4 || h.Stats.MonthTarget != 4 || h.Stats.MonthRate != 100 {
		t.Fatal(h.Stats)
	}
	n := 1.0
	habitCall(t, db, now, habitRequest{Action: "check", ID: h.ID, Version: h.Version, Date: "2024-03-09", Amount: &n, RequestID: "off-day"}, ErrInvalid)
	d.Goal.Target = 2
	r := habitRequest{Action: "update", ID: h.ID, Version: h.Version, Habit: &d, RequestID: "new-target"}
	out := habitCall(t, db, now, r, nil)
	h = out.Items[0]
	if h.GoalFrom != "2024-03-12" || h.Day.Goal.Target != 1 || out.Month[12].Goal.Target != 2 || !out.Month[5].Done {
		t.Fatal(h)
	}
	h = habitCall(t, db, now, habitRequest{Action: "archive", ID: h.ID, Version: h.Version, RequestID: "archive"}, nil).Items[0]
	// 旧统计路径也按历史计划日计算。归档前有贡献，未计划和暂停的日期都不计入分母。
	for date, want := range map[string]bool{"2024-03-04": true, "2024-03-09": false, "2024-03-11": true, "2024-03-13": false} {
		var got bool
		alertCheck(t, db.QueryRow("SELECT "+HabitScheduledSQL("r.id", "?1")+" FROM records r WHERE id=?2", date, h.ID).Scan(&got))
		if got != want {
			t.Fatalf("历史计划 %s: got %v want %v", date, got, want)
		}
	}
	habitCall(t, db, now, habitRequest{Action: "check", ID: h.ID, Version: h.Version, Date: "2024-03-11", Amount: &n, RequestID: "archived"}, ErrInvalid)
	now = habitDate("2024-03-18")
	h = habitCall(t, db, now, habitRequest{Action: "restore", ID: h.ID, Version: h.Version, RequestID: "restore"}, nil).Items[0]
	h = habitHit(t, db, now, h, "2024-03-18", 2)
	if h.Archived || h.Stats.Streak != 5 || h.Stats.MonthTarget != 5 {
		t.Fatal(h)
	}
	r = habitRequest{Action: "cancel", ID: h.ID, Version: h.Version, Date: "2024-03-06", RequestID: "cancel-old"}
	h = habitCall(t, db, now, r, nil).Items[0]
	if h.Stats.Streak != 3 {
		t.Fatal(h.Stats)
	}
	h = habitHit(t, db, now, h, r.Date, 1)
	if !h.Day.Done || h.Stats.Streak != 5 || h.Day.Goal.Target != 1 {
		t.Fatal(h)
	}
}

func TestHabitWeeklyCalendar(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-01-11")
	d := habitDef{Name: "锻炼", StartDate: "2023-12-27", Goal: habitGoal{Kind: "weekly", Target: 3}}
	h := newHabit(t, db, now, d)
	for _, day := range []string{"2023-12-31", "2024-01-01"} {
		h = habitHit(t, db, now, h, day, 3)
	}
	h = habitHit(t, db, now, h, "2024-01-10", 1)
	if h.Stats.Streak != 2 || h.Stats.Longest != 2 || h.Day.Done || h.Stats.MonthRate != 50 || h.Stats.WeekDone != 1 || h.Stats.WeekTarget != 3 {
		t.Fatal(h.Stats)
	}
	h = habitHit(t, db, now, h, "2024-01-09", 2)
	if h.Stats.Streak != 3 || h.Stats.MonthRate != 100 || h.Day.Progress != 3 {
		t.Fatal(h)
	}
	d.Goal.Target = 5
	out := habitCall(t, db, now, habitRequest{Action: "update", ID: h.ID, Version: h.Version, Habit: &d, RequestID: "weekly-target"}, nil)
	if out.Items[0].GoalFrom != "2024-01-15" || out.Month[13].Goal.Target != 3 || out.Month[14].Goal.Target != 5 {
		t.Fatal(out)
	}
	now = habitDate("2024-01-22")
	h = habitGet(t, db, now, h.ID).Items[0]
	if h.Stats.Streak != 0 || h.Stats.Longest != 3 {
		t.Fatal(h.Stats)
	}
}

func TestHabitReminderTimezoneAndCompletion(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "Asia/Shanghai"))
	loc, err := Location(db)
	alertCheck(t, err)
	now := time.Date(2024, 3, 4, 0, 1, 0, 0, loc)
	d := habitDef{Name: "瑜伽", StartDate: "2024-03-04", Goal: habitGoal{Kind: "weekly", Target: 2},
		Reminders: []habitReminder{{"00:05", []int{1}}, {"00:08", []int{2}}, {"01:00", nil}, {"09:00", nil}}}
	h := newHabit(t, db, now, d)
	for i := 0; i < 2; i++ {
		alertCheck(t, DispatchHabitAlerts(db, now.UTC().Add(10*time.Minute)))
	}
	list, err := HabitNotices(db)
	alertCheck(t, err)
	if len(list) != 1 || list[0].Time != "00:05" || list[0].Date != "2024-03-04" {
		t.Fatal(list)
	}
	inst, err := instanceID(db)
	alertCheck(t, err)
	b, err := json.Marshal(habitRequest{Instance: inst, Action: "read", ID: list[0].ID, RequestID: "read-habit"})
	alertCheck(t, err)
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		ServeHTTP(db, w, httptest.NewRequest("POST", "/api/tasks/habits", bytes.NewReader(b)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	now = now.Add(2 * time.Hour)
	alertCheck(t, DispatchHabitAlerts(db, now))
	list, err = HabitNotices(db)
	alertCheck(t, err)
	if len(list) != 1 || list[0].Time != "01:00" {
		t.Fatal(list)
	}
	h = habitHit(t, db, now, h, "2024-03-04", 2)
	alertCheck(t, DispatchHabitAlerts(db, now.Add(25*time.Hour)))
	list, err = HabitNotices(db)
	alertCheck(t, err)
	if len(list) != 0 {
		t.Fatal(list)
	}
	var count int
	alertCheck(t, db.QueryRow("SELECT count(*) FROM habit_notices WHERE record_id=?", h.ID).Scan(&count))
	if count != 2 {
		t.Fatal(count)
	}
}

func TestHabitOrderAndDeletion(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-01-11")
	d := habitDef{Name: "运动", Icon: "run", StartDate: "2024-01-01", Goal: habitGoal{Kind: "daily", Target: 1}}
	a := newHabit(t, db, now, d)
	d.Name, d.Icon = "写作", "pencil"
	b := newHabit(t, db, now, d)
	r := habitRequest{Action: "up", ID: b.ID, Version: b.Version, RequestID: "shift"}
	out := habitCall(t, db, now, r, nil)
	if out.Items[0].ID != b.ID || out.Items[1].ID != a.ID || out.Items[1].Version != a.Version+1 {
		t.Fatal(out)
	}
	b = habitHit(t, db, now, out.Items[0], "2024-01-10", 1)
	r.Action, r.RequestID, r.Version = "delete", "remove", b.Version
	out = habitCall(t, db, now, r, nil)
	if len(out.Items) != 1 || out.Items[0].ID != a.ID {
		t.Fatal(out)
	}
	for table, want := range map[string]int{"habit_meta": 1, "habit_entries": 1, "habit_goals": 1, "habit_pauses": 0, "habit_notices": 0, "habit_events": 1} {
		var count int
		alertCheck(t, db.QueryRow("SELECT count(*) FROM "+table+" WHERE record_id=?", b.ID).Scan(&count))
		if count != want {
			t.Fatal(table, count, want)
		}
	}

	r.Action, r.RequestID, r.Version = "undelete", "restore-deleted", b.Version+1
	out = habitCall(t, db, now, r, nil)
	if len(out.Items) != 2 || out.Items[0].ID != b.ID || len(out.History) != 1 || !out.History[0].Done {
		t.Fatal(out)
	}
}
