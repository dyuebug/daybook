package backend

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/agent"
	"daybook/backend/internal/testutil"
)

func wechatPrepared(t *testing.T, a *App, tool string, p agent.Args) agent.PlanStep {
	t.Helper()
	ctx := context.Background()
	s, err := a.prepareWechat(ctx, agent.PlanStep{Tool: tool, Args: p}, time.Now())
	if err != nil || s.Binding == "" || s.Preview == "" {
		t.Fatalf("%s preview: %+v, %v", tool, s, err)
	}
	again, err := a.prepareWechat(ctx, s, time.Now())
	if err != nil || again != s {
		t.Fatalf("%s recheck: %+v != %+v %v", tool, s, again, err)
	}
	return s
}

func wechatApply(t *testing.T, a *App, s agent.PlanStep, key string) string {
	t.Helper()
	msg, err := a.executeWechat(context.Background(), s, key)
	if err != nil || msg == "" {
		t.Fatalf("%s execute: %q %v", s.Tool, msg, err)
	}
	return msg
}

func TestWechatToolsHealth(t *testing.T) {
	a := testApp(t)
	d := wechatPrepared(t, a, "health.drink", agent.Args{ML: 300})
	for range 3 {
		msg := wechatApply(t, a, d, "wx-drink")
		if !strings.Contains(msg, "300/") {
			t.Fatal(msg)
		}
	}
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE kind='water' AND amount=300")
	undo := wechatPrepared(t, a, "health.undo", agent.Args{OriginRequest: "wx-drink"})
	wechatApply(t, a, undo, "wx-drink-undo")
	agentCount(t, a, 1, "SELECT count(*) FROM health_details WHERE metric='water' AND deleted_at IS NOT NULL AND version=2")
	wechatApply(t, a, d, "wx-drink-2")
	undo = wechatPrepared(t, a, "health.undo", agent.Args{OriginRequest: "wx-drink-2"})
	if _, err := a.db.Exec("UPDATE health_details SET version=version+1 WHERE metric='water' AND deleted_at IS NULL"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.executeWechat(context.Background(), undo, "wx-stale"); !errors.Is(err, agent.ErrConflict) {
		t.Fatal(err)
	}
	agentCount(t, a, 1, "SELECT count(*) FROM health_details WHERE metric='water' AND deleted_at IS NULL")
	w := wechatPrepared(t, a, "health.weight", agent.Args{Amount: "68.5", Unit: "kg"})
	wechatApply(t, a, w, "wx-weight")
	agentCount(t, a, 1, "SELECT count(*) FROM records r JOIN health_details d ON d.record_id=r.id WHERE r.kind='weight' AND r.amount=68.5 AND r.time<>'' AND d.measured_at IS NOT NULL")
}

func TestWechatToolsHabitFocusCountdown(t *testing.T) {
	a := testApp(t)
	ctx := context.Background()
	for range 2 {
		testutil.Save(t, a.db, Record{Kind: "habit", Title: "阅读", Date: "2024-01-01"})
	}
	if _, err := a.db.Exec("UPDATE habit_goals SET unit='分钟',target=30000,record_type='duration'"); err != nil {
		t.Fatal(err)
	}
	_, err := a.prepareWechat(ctx, agent.PlanStep{Tool: "habit.check", Args: agent.Args{Title: "阅读", Minutes: 30}}, time.Now())
	var choices *agent.ChoicesError
	if !errors.As(err, &choices) || len(choices.Options) != 2 {
		t.Fatalf("choices: %v", err)
	}
	agentCount(t, a, 0, "SELECT count(*) FROM habit_events")
	if _, err = a.db.Exec("UPDATE habit_meta SET version=version+1 WHERE record_id=?", choices.Options[0].Args.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = a.prepareWechat(ctx, choices.Options[0], time.Now()); !errors.Is(err, agent.ErrConflict) {
		t.Fatalf("stale choice: %v", err)
	}
	h := wechatPrepared(t, a, "habit.check", choices.Options[1].Args)
	wechatApply(t, a, h, "wx-habit")
	agentCount(t, a, 1, "SELECT count(*) FROM habit_events WHERE amount=30000 AND record_id=(SELECT max(record_id) FROM habit_meta)")
	f := wechatPrepared(t, a, "focus.start", agent.Args{Minutes: 25})
	wechatApply(t, a, f, "wx-focus")
	if _, err = a.prepareWechat(ctx, f, time.Now()); !errors.Is(err, agent.ErrConflict) {
		t.Fatal(err)
	}
	agentCount(t, a, 1, "SELECT count(*) FROM focus_sessions WHERE state='running' AND planned=1500")
	testutil.Save(t, a.db, Record{Kind: "count", Title: "家人生日", Date: time.Now().AddDate(0, 0, 10).Format(time.DateOnly)})
	c := wechatPrepared(t, a, "countdown.query", agent.Args{Title: "生日"})
	if msg := wechatApply(t, a, c, ""); !strings.Contains(msg, "10 个自然日") {
		t.Fatal(msg)
	}
}

func TestWechatToolsCalendarAndTask(t *testing.T) {
	a := testApp(t)
	if _, err := a.db.Exec("INSERT INTO channels(kind,config) VALUES('wechat','test-double')"); err != nil {
		t.Fatal(err)
	}
	tomorrow := time.Now().AddDate(0, 0, 2).Format(time.DateOnly)
	task := wechatPrepared(t, a, "task.create", agent.Args{Title: "交电费", Time: "15:00", Date: tomorrow})
	wechatApply(t, a, task, "wx-task")
	wechatApply(t, a, task, "wx-task")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE kind='task' AND remind=1 AND time='15:00'")
	p := agent.Args{Title: "客户会议", Date: tomorrow, Time: "09:00"}
	event := wechatPrepared(t, a, "calendar.create", p)
	p.Minutes, p.OriginRequest = 30, "wx-event"
	reminder := wechatPrepared(t, a, "calendar.remind", p)
	wechatApply(t, a, event, "wx-event")
	wechatApply(t, a, reminder, "wx-reminder")
	agentCount(t, a, 1, "SELECT count(*) FROM calendar_events WHERE title='客户会议' AND version=2")
	agentCount(t, a, 1, "SELECT count(*) FROM calendar_event_reminders WHERE offset_value=30 AND channel='wechat' AND enabled=1")
	query := wechatPrepared(t, a, "calendar.query", agent.Args{Date: tomorrow})
	msg := wechatApply(t, a, query, "")
	if !strings.Contains(msg, tomorrow+" 09:00 · 客户会议") || strings.Contains(msg, "交电费") {
		t.Fatal(msg)
	}
	if _, err := a.db.Exec("UPDATE channels SET config='test-replaced' WHERE kind='wechat'"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.executeWechat(context.Background(), task, "wx-other"); !errors.Is(err, agent.ErrConflict) {
		t.Fatal(err)
	}
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE kind='task'")
}

func TestWechatToolsFinanceUndo(t *testing.T) {
	a := testApp(t)
	s := agentPrepared(t, a, "finance.preview", agent.Args{Kind: "expense", Amount: "25", Title: "午餐"})
	wechatApply(t, a, s, "wx-bill")
	undo := wechatPrepared(t, a, "finance.undo", agent.Args{OriginRequest: "wx-bill"})
	wechatApply(t, a, undo, "wx-bill-undo")
	agentCount(t, a, 1, "SELECT count(*) FROM finance_transactions WHERE amount=2500 AND deleted<>0 AND version=2")
	wechatApply(t, a, s, "wx-bill-2")
	undo = wechatPrepared(t, a, "finance.undo", agent.Args{OriginRequest: "wx-bill-2"})
	if _, err := a.db.Exec("UPDATE finance_transactions SET version=2 WHERE deleted=0"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.executeWechat(context.Background(), undo, "wx-stale"); !errors.Is(err, agent.ErrConflict) {
		t.Fatal(err)
	}
	agentCount(t, a, 1, "SELECT count(*) FROM finance_transactions WHERE amount=2500 AND deleted=0")
}

func TestWechatToolsTimeBoundaries(t *testing.T) {
	a := testApp(t)
	if _, err := a.db.Exec("UPDATE calendar_preferences SET timezone='Asia/Shanghai'"); err != nil {
		t.Fatal(err)
	}
	step := wechatPrepared(t, a, "calendar.create", agent.Args{Title: "跨日会议", Date: "2030-06-10", Time: "23:30"})
	if _, err := a.db.Exec("UPDATE calendar_preferences SET timezone='UTC'"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.executeWechat(context.Background(), step, "changed"); !errors.Is(err, agent.ErrConflict) {
		t.Fatal(err)
	}
	agentCount(t, a, 0, "SELECT count(*) FROM calendar_events")
	if _, err := a.db.Exec("UPDATE calendar_preferences SET timezone='Asia/Shanghai'"); err != nil {
		t.Fatal(err)
	}
	wechatApply(t, a, step, "cross-midnight")
	agentCount(t, a, 1, "SELECT count(*) FROM calendar_events WHERE start_time='23:30' AND end_date='2030-06-11' AND tzid='Asia/Shanghai'")
	q := wechatPrepared(t, a, "calendar.query", agent.Args{Date: "2030-06-11"})
	if msg := wechatApply(t, a, q, ""); !strings.Contains(msg, "跨日会议") {
		t.Fatal(msg)
	}
	testutil.Save(t, a.db, Record{Kind: "count", Title: "生日", Date: "2000-02-29"})
	if _, err := a.db.Exec("UPDATE countdown_meta SET repeat_type='yearly'"); err != nil {
		t.Fatal(err)
	}
	c := wechatPrepared(t, a, "countdown.query", agent.Args{Title: "生日"})
	if msg := wechatApply(t, a, c, ""); !strings.Contains(msg, "还有") || !strings.Contains(msg, "-02-2") {
		t.Fatal(msg)
	}
}

func TestWechatToolsReminderInheritance(t *testing.T) {
	a := testApp(t)
	due := time.Now().AddDate(0, 0, 2).Format(time.DateOnly)
	wechatApply(t, a, wechatPrepared(t, a, "task.create", agent.Args{Title: "待处理", Date: due, Time: "11:00"}), "wx-time")
	var id int64
	if err := a.db.QueryRow("SELECT result_id FROM task_requests WHERE request_id='wx-time'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	edit := wechatPrepared(t, a, "task.update", agent.Args{Title: "已更新", ID: id})
	if edit.Args.Kind != "reminder" {
		t.Fatal(edit)
	}
	wechatApply(t, a, edit, "wx-update")
	wechatApply(t, a, wechatPrepared(t, a, "task.complete", agent.Args{ID: id}), "wx-done")
	args := agent.Args{ID: id, OriginRequest: "wx-update"}
	if _, err := a.prepareWechat(context.Background(), agent.PlanStep{Tool: "task.undo", Args: args}, time.Now()); !errors.Is(err, agent.ErrConflict) {
		t.Fatal(err)
	}
	args.OriginRequest = "wx-done"
	undo := wechatPrepared(t, a, "task.undo", args)
	if undo.Args.Kind != "reminder" {
		t.Fatal(undo)
	}
	wechatApply(t, a, undo, "wx-undo")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE kind='task' AND remind=1 AND done=0 AND title='已更新'")
}
