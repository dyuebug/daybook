package tasks

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestCalendarAITaskDraft(t *testing.T) {
	c := newBlockClient(t)
	alertCheck(t, SetTimezone(c.db, "America/New_York"))
	draft := CalendarTaskDraft{Title: "  备课  ", Priority: 3, EstimateMinutes: 55, DueDate: "2024-03-10", DueTime: "03:10"}
	tx, err := c.db.Begin()
	alertCheck(t, err)
	defer tx.Rollback()
	alertCheck(t, draft.Validate(tx))
	for _, bad := range []CalendarTaskDraft{
		{Title: " "}, {Title: "过长", EstimateMinutes: 525601}, {Title: "负值", EstimateMinutes: -1},
		{Title: "越界", Priority: 4}, {Title: "缺日期", DueTime: "09:00"},
		{Title: "跳时", DueDate: "2024-03-10", DueTime: "02:30"},
	} {
		if !errors.Is(bad.Validate(tx), ErrInvalid) {
			t.Fatal(bad)
		}
		if _, err := CreateCalendarTask(tx, c.instance, "invalid", bad); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
	alertCheck(t, tx.Commit())
	c.count("task_meta", 0)
	c.count("task_requests", 0)
	save := func(instance, key string, d CalendarTaskDraft) (Task, error) {
		return transaction(c.db, func(tx *sql.Tx) (Task, error) { return CreateCalendarTask(tx, instance, key, d) })
	}
	if _, err := save(c.instance, "", draft); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := save("another", "create", draft); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	a, err := save(c.instance, "create", draft)
	alertCheck(t, err)
	b, err := save(c.instance, "create", draft)
	alertCheck(t, err)
	if !reflect.DeepEqual(a, b) || a.Title != "备课" || a.Status != Todo || a.Priority != 3 || a.EstimateMinutes != 55 ||
		a.TimeBlock != nil || a.ListID != InboxID || a.DueDate != draft.DueDate || a.DueTime != draft.DueTime || a.StartDate != "" || a.Remind {
		t.Fatal(a, b)
	}
	draft.Title = "不同"
	if _, err := save(c.instance, "create", draft); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	c.count("task_meta", 1)
	c.count("task_requests", 1)
	c.count("calendar_events", 0)
	c.count("task_alerts", 0)
}

func TestCalendarAICandidatesAndBlock(t *testing.T) {
	c := newBlockClient(t)
	item, err := Create(c.db, Task{Title: "Team 计划", Body: "秘密", Status: Doing, EstimateMinutes: 30, Priority: 3,
		Schedule: Schedule{StartDate: "2028-01-03", DueDate: "2028-01-04", DueTime: "16:00"}})
	alertCheck(t, err)
	locked, err := Create(c.db, Task{Title: "暂不安排"})
	alertCheck(t, err)
	_, err = Create(c.db, Task{Title: "已完成", Status: Done})
	alertCheck(t, err)
	candidates := func(keyword string) []Task {
		rows, err := transaction(c.db, func(tx *sql.Tx) ([]Task, error) {
			return CalendarCandidates(context.Background(), tx, keyword)
		})
		alertCheck(t, err)
		return rows
	}
	if got := candidates(""); len(got) != 2 || got[0].ID != item.ID || got[0].Body != "" || got[0].Schedule != item.Schedule {
		t.Fatal(got)
	}
	if got := candidates("tEam 计划"); len(got) != 1 || got[0].ID != item.ID || len(candidates("秘密")) != 0 {
		t.Fatal(got)
	}
	plan := defaultAIPlan()
	plan.Locked = []int64{locked.ID}
	_, err = (aiRequest{Instance: c.instance, Action: "settings", Settings: &aiSettings{Plan: plan}}).settings(c.db, nil)
	alertCheck(t, err)
	if got := candidates(""); len(got) != 1 || got[0].ID != item.ID {
		t.Fatal(got)
	}

	stamp := time.Date(2028, 1, 3, 11, 0, 0, 0, time.UTC).Unix()
	block := TimeBlock{StartAt: stamp, EndAt: stamp + 1800, Timezone: "UTC"}
	apply := func(key string, v Task) (Task, error) {
		return transaction(c.db, func(tx *sql.Tx) (Task, error) {
			return ScheduleCalendarTask(tx, c.instance, key, v.ID, v.Version, block)
		})
	}
	_, err = transaction(c.db, func(tx *sql.Tx) (Task, error) {
		if _, err := ScheduleCalendarTask(tx, c.instance, "first", item.ID, item.Version, block); err != nil {
			t.Fatal(err)
		}
		return ScheduleCalendarTask(tx, c.instance, "second", locked.ID, locked.Version, block)
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	c.count("task_time_blocks", 0)
	c.count("task_requests", 0)

	stale := item
	stale.Version++
	if _, err := apply("stale", stale); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	a, err := apply("first", item)
	alertCheck(t, err)
	b, err := apply("first", item)
	alertCheck(t, err)
	if !reflect.DeepEqual(a, b) || a.Version != item.Version+1 || a.TimeBlock == nil || *a.TimeBlock != block || a.Schedule != item.Schedule ||
		a.Status != item.Status || a.Priority != item.Priority || a.EstimateMinutes != item.EstimateMinutes || a.Body != item.Body {
		t.Fatal(a, b)
	}
	if got := candidates(""); len(got) != 0 {
		t.Fatal(got)
	}
	block.EndAt += 60
	if _, err := apply("first", item); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := apply("move", a); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	c.count("task_time_blocks", 1)
	c.count("task_requests", 1)
	c.count("calendar_events", 0)
}

func TestCalendarAIHabitPlan(t *testing.T) {
	c := newBlockClient(t)
	now := time.Date(2024, 3, 11, 6, 0, 0, 0, time.UTC)
	h := newHabit(t, c.db, now, habitDef{Name: "散步", Icon: "sun", Description: "不应读取", StartDate: "2024-03-10", Goal: habitGoal{Kind: "daily", Target: 1},
		Reminders: []habitReminder{{Time: "09:00", Weekdays: []int{1}}, {Time: "10:00", Weekdays: []int{2}}, {Time: "11:00"}}})
	w := newHabit(t, c.db, now, habitDef{Name: "采购", Icon: "book", StartDate: "2024-03-10", Goal: habitGoal{Kind: "weekly", Target: 1},
		Reminders: []habitReminder{{Time: "08:30"}}})
	habitHit(t, c.db, now, w, "2024-03-11", 1)
	_, err := c.db.Exec("UPDATE records SET remind=1,time='15:22' WHERE id=?", h.ID)
	alertCheck(t, err)
	tx, err := c.db.Begin()
	alertCheck(t, err)
	defer tx.Rollback()
	ctx := context.Background()
	regular, err := ReadCalendarHabits(ctx, tx, "2024-03-11", "2024-03-13", now)
	alertCheck(t, err)
	plan, err := ReadCalendarHabitPlan(ctx, tx, "2024-03-11", "2024-03-13", now)
	alertCheck(t, err)
	for _, r := range regular.list {
		if len(r.Reminders) > 0 {
			t.Fatal("普通快照读取了提醒")
		}
	}
	for _, r := range plan.list {
		if r.Description != "" {
			t.Fatal("排程快照读取了说明")
		}
	}
	alertCheck(t, tx.Commit())
	days := map[string][]string{}
	alertCheck(t, plan.Visit(ctx, func(id, _ int64, _, _ string, d CalendarHabit) error {
		if id == h.ID {
			days[d.Day.Date] = d.ReminderTimes
		} else {
			t.Fatal("周目标已达成", d)
		}
		raw, err := json.Marshal(d)
		alertCheck(t, err)
		if bytes.Contains(raw, []byte("15:22")) || bytes.Contains(raw, []byte("ReminderTimes")) {
			t.Fatalf("提醒外泄 %s", raw)
		}
		return nil
	}))
	if !reflect.DeepEqual(days, map[string][]string{"2024-03-11": {"09:00", "11:00", "15:22"}, "2024-03-12": {"10:00", "11:00", "15:22"}}) {
		t.Fatal(days)
	}
	c.count("habit_notices", 0)
}
