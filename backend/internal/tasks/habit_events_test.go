package tasks

import (
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"testing"
)

func TestHabitEventsCorrectionAndUndo(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2025-01-01")
	d := habitDef{Name: "饮水", Category: "健康", Pinned: true, Step: 250, StartDate: "2024-12-30", Goal: habitGoal{Kind: "daily", RecordType: "quantity", Target: 2000, Unit: "mL"}}
	h := newHabit(t, db, now, d)
	date := "2024-12-31"
	do := func(action string, id int64, n float64) habitResult {
		t.Helper()
		r := habitRequest{Action: action, ID: h.ID, Version: h.Version, RequestID: fmt.Sprintf("event-%d", h.Version), Date: date, EventID: id}
		if n > 0 {
			r.Amount = &n
		}
		out := habitCall(t, db, now, r, nil)
		h = out.Items[0]
		replay := habitCall(t, db, now, r, nil)
		if replay.Items[0].Version != h.Version || len(replay.Events) != len(out.Events) {
			t.Fatal("重复执行")
		}
		return out
	}
	var result habitResult
	for i := 1; i <= 9; i++ {
		result = do("check", 0, 250)
		if len(result.Events) != i || h.Day.Amount != float64(i*250) || h.Day.Done != (i >= 8) || h.Day.Completion != min(1, float64(i)/8) {
			t.Fatal(i, h.Day)
		}
	}
	if h.Category != "健康" || h.Step != 250 || !h.Pinned || result.Events[0].OccurredAt != nil {
		t.Fatal(h, result.Events)
	}
	first := result.Events[0].ID
	do("revokeEvent", result.Events[8].ID, 0)
	do("editEvent", first, 100)
	if h.Day.Amount != 1850 || h.Day.Completion != 0.925 || h.Day.Done {
		t.Fatal(h.Day)
	}
	result = do("set", 0, 300)
	if h.Day.Amount != 300 {
		t.Fatal(h.Day)
	}
	do("revokeEvent", result.Events[len(result.Events)-1].ID, 0)
	if h.Day.Amount != 1850 {
		t.Fatal(h.Day)
	}
	do("cancel", 0, 0)
	if h.Day.Recorded || h.Day.Done {
		t.Fatal(h.Day)
	}
	do("skip", 0, 0)
	if h.Day.State != "skipped" || h.Day.Planned {
		t.Fatal(h.Day)
	}
}

func TestHabitPauseAndExplicitZeroVersion(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-02-29")
	d := habitDef{Name: "戒烟", StartDate: "2024-02-28", Goal: habitGoal{Kind: "daily", RecordType: "quit", Unit: "支"}}
	h := newHabit(t, db, now, d)
	if h.Day.Recorded || h.Day.Done {
		t.Fatal(h.Day)
	}
	write := func(action string) *habit {
		req := habitRequest{Action: action, ID: h.ID, Version: h.Version, RequestID: fmt.Sprintf("quit-%d", h.Version), Date: habitISO(now)}
		if action == "update" {
			req.Habit = &d
		}
		h = habitCall(t, db, now, req, nil).Items[0]
		return h
	}
	if !write("confirm").Day.Done || !h.Day.Recorded || h.Day.Amount != 0 {
		t.Fatal(h.Day)
	}
	d.Goal.RecordType, d.Goal.Target = "limit", 2
	if write("update").Day.Goal.Target != 0 || h.GoalFrom != "2024-03-01" {
		t.Fatal(h)
	}
	now = now.AddDate(0, 0, 1)
	if !write("pause").Paused || h.Day.Planned {
		t.Fatal(h)
	}
	now = now.AddDate(0, 0, 2)
	if write("resume").Paused || !h.Day.Planned || h.Stats.Streak != 1 {
		t.Fatal(h)
	}
	h = habitHit(t, db, now, h, habitISO(now), 2)
	if !h.Day.Done || h.Stats.Streak != 2 {
		t.Fatal(h)
	}
	h = habitHit(t, db, now, h, habitISO(now), 1)
	if h.Day.Done || h.Day.Completion != 0 || h.Stats.Streak != 1 {
		t.Fatal(h)
	}
}

func TestHabitRepeatZeroAndRevoke(t *testing.T) {
	for _, goal := range []habitGoal{
		{Kind: "daily", RecordType: "quit"},
		{Kind: "daily", RecordType: "limit", Target: 1},
		{Kind: "daily", RecordType: "boolean", Target: 1},
	} {
		t.Run(goal.RecordType, func(t *testing.T) {
			db := openAlertDB(t, ":memory:")
			const date = "2026-12-28"
			now := habitDate(date)
			h := newHabit(t, db, now, habitDef{Name: "确认零", StartDate: date, Goal: goal})
			r := habitRequest{ID: h.ID, Version: h.Version, Action: "confirm", Date: date, RequestID: "zero-first"}
			first := habitCall(t, db, now, r, nil)
			note := "今天为零"
			r.Version, r.Note, r.RequestID = first.Items[0].Version, &note, "zero-note"
			again := habitCall(t, db, now, r, nil)
			h = again.Items[0]
			if len(again.Events) != 1 || again.Events[0].ID != first.Events[0].ID || h.Day.Note != note || !h.Day.Recorded || h.Day.Done != goal.limited() {
				t.Fatal(again.Events, h.Day)
			}
			out := habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Action: "revokeEvent", Date: date,
				RequestID: "zero-revoke", EventID: again.Events[0].ID}, nil)
			if len(out.Events) != 0 || out.Items[0].Day.Recorded || out.Items[0].Day.Done {
				t.Fatal(out.Events, out.Items[0].Day)
			}
		})
	}
}

func TestHabitStepDuringGoalChange(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	const date = "2026-12-28"
	now := habitDate(date)
	d := habitDef{Name: "次数", StartDate: date, Goal: habitGoal{Kind: "weekly", RecordType: "quantity", Target: 5}}
	h := newHabit(t, db, now, d)
	d.Goal.Kind, d.Step = "daily", 0.5
	h = habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Action: "update", RequestID: "step-change", Habit: &d}, nil).Items[0]
	if h.Step != 0.5 || h.Day.Step != 1 || h.GoalFrom != "2027-01-04" {
		t.Fatal(h)
	}
	r := habitRequest{ID: h.ID, Version: h.Version, Action: "check", RequestID: "step-week", Date: date}
	h = habitCall(t, db, now, r, nil).Items[0]
	if h.Day.Amount != 1 {
		t.Fatal(h.Day)
	}
	r.Date, r.Version, r.RequestID = h.GoalFrom, h.Version, "step-day"
	h = habitCall(t, db, habitDate(r.Date), r, nil).Items[0]
	if h.Day.Step != 0.5 || h.Day.Amount != 0.5 || h.day(date).Step != 1 {
		t.Fatal(h.Day, h.day(date))
	}
}

func TestHabitBooleanRepeatedAndNoteReplay(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	date := "2026-01-01"
	now := habitDate(date)
	h := newHabit(t, db, now, habitDef{Name: "拉伸", StartDate: date, Goal: habitGoal{Kind: "daily", RecordType: "boolean", Target: 1}})
	note := "已完成"
	for i, action := range []string{"check", "check", "set", "check"} {
		q := habitRequest{ID: h.ID, Version: h.Version, Date: date, Action: action, RequestID: fmt.Sprintf("bool-%d", i)}
		if i == 3 {
			note = "更正备注"
		}
		if i == 0 || i == 3 {
			q.Note = &note
		}
		if action == "set" {
			one := 1.0
			q.Amount = &one
		}
		result := habitCall(t, db, now, q, nil)
		h = result.Items[0]
		if len(result.Events) != 1 || h.Day.Amount != 1 || !h.Day.Done || h.Day.Note != note || h.Stats.Streak != 1 {
			t.Fatal(result.Events, h.Day, h.Stats)
		}
	}
	habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Date: date, Action: "confirm", RequestID: "boolean-conflict"}, ErrInvalid)
}

func TestHabitDefaultStepAndNoteReplay(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2025-05-01")
	h := newHabit(t, db, now, habitDef{Name: "饮水", StartDate: habitISO(now), Step: 250, Goal: habitGoal{Kind: "daily", RecordType: "quantity", Target: 500}})
	note, empty := "餐后", ""
	for i, n := range []*string{&note, nil, &empty} {
		result := habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Date: habitISO(now), Action: "check", RequestID: fmt.Sprintf("water-step-%d", i), Note: n}, nil)
		h = result.Items[0]
		if h.Day.Amount != float64(250*(i+1)) || h.Day.Note != []string{note, note, ""}[i] {
			t.Fatal(h.Day)
		}
		if i == 2 {
			h = habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Date: habitISO(now), Action: "revokeEvent", EventID: result.Events[2].ID, RequestID: "water-undo"}, nil).Items[0]
			if h.Day.Note != note || h.Day.Amount != 500 {
				t.Fatal(h.Day)
			}
		}
	}
}

func TestHabitV7RequestReceipt(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2025-05-01")
	h := newHabit(t, db, now, habitDef{Name: "散步", StartDate: habitISO(now), Goal: habitGoal{Kind: "daily", Target: 1}})
	instance, err := instanceID(db)
	alertCheck(t, err)
	old := fmt.Sprintf(`habits:{"instance":%q,"requestId":"legacy-key","id":%d,"version":1,"action":"check","date":"2025-05-01","habit":null,"amount":1,"note":null}`, instance, h.ID)
	digest := sha256.Sum256([]byte(old))
	_, err = db.Exec("INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES('legacy-key',?,?,0)", digest[:], h.ID)
	alertCheck(t, err)
	one := 1.0
	r := habitRequest{ID: h.ID, Version: 1, Date: habitISO(now), Action: "check", RequestID: "legacy-key", Amount: &one}
	result := habitCall(t, db, now, r, nil)
	if len(result.Events) != 0 || result.Items[0].Version != h.Version {
		t.Fatal("旧凭证没有命中")
	}
	r.Action = "set"
	habitCall(t, db, now, r, ErrConflict)
	path := fmt.Sprintf("/api/tasks/habits?view=day&compact=1&id=%d", h.ID)
	v, err := habitHTTP(db, httptest.NewRecorder(), httptest.NewRequest("GET", path, nil), now)
	alertCheck(t, err)
	if len(v.(habitResult).Items) != 1 {
		t.Fatal(v)
	}
	habitCall(t, db, now, habitRequest{Action: "delete", ID: h.ID, Version: h.Version, RequestID: "hide"}, nil)
	_, err = habitHTTP(db, httptest.NewRecorder(), httptest.NewRequest("GET", path, nil), now)
	if err != ErrNotFound {
		t.Fatal(err)
	}
}
