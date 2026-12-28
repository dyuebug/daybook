package tasks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHabitConcurrentEditorsAndRollback(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-03-04")
	h := newHabit(t, db, now, habitDef{Name: "饮水", StartDate: "2024-03-01", Goal: habitGoal{Kind: "daily", Target: 8}})
	instance, err := instanceID(db)
	alertCheck(t, err)
	amount := 1.0
	r := habitRequest{Instance: instance, Action: "check", Amount: &amount, ID: h.ID, Version: h.Version, Date: habitISO(now)}
	wrong := r
	wrong.Instance, wrong.RequestID = "different", "other-instance"
	habitCall(t, db, now, wrong, ErrConflict)
	codes := make(chan int, 8)
	for i := 0; i < 8; i++ {
		r.RequestID = fmt.Sprintf("check-habit-%d", i)
		raw, err := json.Marshal(r)
		alertCheck(t, err)
		go func() {
			w := httptest.NewRecorder()
			ServeHTTP(db, w, httptest.NewRequest("POST", "/api/tasks/habits", bytes.NewReader(raw)))
			codes <- w.Code
		}()
	}
	seen := map[int]int{}
	for range 8 {
		seen[<-codes]++
	}
	if seen[200] != 1 || seen[409] != 7 {
		t.Fatal(seen)
	}
	h = habitGet(t, db, now, h.ID).Items[0]
	if h.Day.Amount != 1 || h.Version != 2 {
		t.Fatal(h)
	}
	_, err = db.Exec(`CREATE TEMP TRIGGER stop_receipt BEFORE INSERT ON task_requests BEGIN SELECT RAISE(ABORT,'no receipt'); END`)
	alertCheck(t, err)
	r.RequestID, r.Version = "retry-failure", h.Version
	raw, err := json.Marshal(r)
	alertCheck(t, err)
	w := httptest.NewRecorder()
	ServeHTTP(db, w, httptest.NewRequest("POST", "/api/tasks/habits", bytes.NewReader(raw)))
	if w.Code != 500 {
		t.Fatal(w.Code)
	}
	current := habitGet(t, db, now, h.ID).Items[0]
	if current.Day.Amount != 1 || current.Version != h.Version {
		t.Fatal(current)
	}
	_, err = db.Exec("DROP TRIGGER stop_receipt")
	alertCheck(t, err)
	current = habitCall(t, db, now, r, nil).Items[0]
	if current.Day.Amount != 2 || current.Version != 3 {
		t.Fatal(current)
	}
}

func TestHabitGoalUnitAndScheduleHistory(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-03-04")
	d := habitDef{Name: "阅读", StartDate: "2024-03-01", Goal: habitGoal{Kind: "daily", Target: 1}}
	h := newHabit(t, db, now, d)
	h = habitHit(t, db, now, h, "2024-03-03", 1)
	d.Goal = habitGoal{Kind: "quantity", Unit: "分钟", Target: 30}
	h = habitCall(t, db, now, habitRequest{Action: "update", ID: h.ID, Version: h.Version, RequestID: "change-unit", Habit: &d}, nil).Items[0]
	h = habitHit(t, db, now, h, "2024-03-04", 30)
	if h.Stats.Total != 30 || h.Stats.Streak != 2 || h.Day.Goal.Unit != "分钟" {
		t.Fatal(h)
	}
	h = habitHit(t, db, now, h, "2024-03-02", 1)
	if h.Stats.Total != 2 || h.Stats.Streak != 3 || h.Day.Goal.Unit != "次" {
		t.Fatal(h)
	}
	d.Goal = habitGoal{Kind: "weekly", Target: 2}
	h = habitCall(t, db, now, habitRequest{Action: "update", ID: h.ID, Version: h.Version, RequestID: "change-week", Habit: &d}, nil).Items[0]
	h = habitHit(t, db, now.AddDate(0, 0, 7), h, "2024-03-11", 2)
	if h.Stats.MonthUnit != "期" || h.Stats.StreakUnit != "周" || h.Stats.Streak != 1 || h.Stats.Longest != 1 {
		t.Fatal(h)
	}
}

func TestHabitWeekAmountUsesSelectedUnit(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-03-05")
	d := habitDef{Name: "阅读", StartDate: "2024-03-04", Goal: habitGoal{Kind: "daily", Target: 1}}
	h := newHabit(t, db, now, d)
	d.Goal = habitGoal{Kind: "quantity", Unit: "分钟", Target: 30}
	h = habitCall(t, db, now, habitRequest{Action: "update", ID: h.ID, Version: h.Version, RequestID: "minutes", Habit: &d}, nil).Items[0]
	h = habitHit(t, db, now, h, "2024-03-05", 30)
	past := habitHit(t, db, now, h, "2024-03-04", 1)
	current := habitGet(t, db, now, h.ID).Items[0]
	for item, want := range map[*habit]float64{past: 1, current: 30} {
		s := item.Stats
		if s.WeekAmount != want || s.Total != want || s.WeekDone != 2 || s.Streak != 2 {
			t.Errorf("%s want %v %s, got %+v", item.Day.Date, want, item.Day.Goal.Unit, s)
		}
	}
}

func TestHabitReminderDSTAndConcurrentDispatch(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "America/New_York"))
	loc, err := Location(db)
	alertCheck(t, err)
	now := time.Date(2024, 3, 10, 1, 2, 35, 0, loc)
	h := newHabit(t, db, now, habitDef{Name: "吃早餐", StartDate: "2024-03-10", Goal: habitGoal{Kind: "weekdays", Target: 1, Weekdays: []int{7}},
		Reminders: []habitReminder{{"01:02", nil}, {"02:30", nil}, {"03:00", nil}, {"06:00", []int{1}}}})
	errs := make(chan error, 8)
	for range 8 {
		go func() { errs <- DispatchHabitAlerts(db, now.Add(6*time.Hour)) }()
	}
	for range 8 {
		alertCheck(t, <-errs)
	}
	list, err := HabitNotices(db)
	alertCheck(t, err)
	if len(list) != 2 || list[0].Time != "03:00" || list[1].Time != "01:02" {
		t.Fatal(list)
	}
	h = habitHit(t, db, now.Add(6*time.Hour), h, "2024-03-10", 1)
	alertCheck(t, DispatchHabitAlerts(db, now.Add(30*time.Hour)))
	list, err = HabitNotices(db)
	alertCheck(t, err)
	if len(list) != 0 {
		t.Fatal(h, list)
	}
}

func TestHabitEditPreservesValidNotices(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	now := habitDate("2024-03-04")
	d := habitDef{Name: "喝水", StartDate: habitISO(now), Goal: habitGoal{Kind: "daily", Target: 3},
		Reminders: []habitReminder{{"07:00", nil}, {"08:00", nil}}}
	h := newHabit(t, db, now, d)
	now = now.Add(9 * time.Hour)
	alertCheck(t, DispatchHabitAlerts(db, now))
	before, err := HabitNotices(db)
	alertCheck(t, err)
	if len(before) != 2 {
		t.Fatal(before)
	}
	d.Reminders = []habitReminder{{"07:00", []int{1}}, {"08:00", []int{2}}, {"10:00", nil}}
	habitCall(t, db, now, habitRequest{Action: "update", ID: h.ID, Version: h.Version, RequestID: "edit-reminder", Habit: &d}, nil)
	alertCheck(t, DispatchHabitAlerts(db, now.Add(time.Hour)))
	list, err := HabitNotices(db)
	alertCheck(t, err)
	if len(list) != 2 || list[0].Time != "10:00" || list[1] != before[1] {
		t.Fatalf("有效提醒丢失或重复入箱 %v", list)
	}
}

func TestHabitImmediateRestore(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-03-04")
	h := newHabit(t, db, now, habitDef{Name: "散步", StartDate: habitISO(now), Goal: habitGoal{Kind: "daily", Target: 1}})
	h = habitHit(t, db, now, h, habitISO(now), 1)
	for _, action := range []string{"archive", "restore"} {
		h = habitCall(t, db, now, habitRequest{Action: action, ID: h.ID, Version: h.Version, RequestID: action}, nil).Items[0]
	}
	if len(h.pauses) != 0 || !h.Day.Done || h.Stats.Streak != 1 {
		t.Fatalf("同日恢复后状态异常 %+v", h)
	}
}

func TestHabitZeroSetKeepsExistingNote(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-03-04")
	h := newHabit(t, db, now, habitDef{Name: "写作", StartDate: habitISO(now), Goal: habitGoal{Kind: "daily", Target: 1}})
	note, amount := "原备注", 1.0
	r := habitRequest{Action: "set", Date: habitISO(now), ID: h.ID, Version: h.Version, RequestID: "set-one", Amount: &amount, Note: &note}
	h = habitCall(t, db, now, r, nil).Items[0]
	r.RequestID, r.Version, amount = "set-zero", h.Version, 0
	habitCall(t, db, now, r, ErrInvalid)
	if got := habitGet(t, db, now, h.ID).Items[0]; got.Day.Note != note || got.Version != h.Version {
		t.Fatal(got)
	}
}
