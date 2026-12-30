package backend

import (
	"context"
	"errors"
	"strings"
	"testing"

	"daybook/backend/internal/agent"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

func agentPrepared(t *testing.T, a *App, tool string, args agent.Args) agent.PlanStep {
	t.Helper()
	ctx := context.Background()
	s, err := a.Prepare(ctx, agent.PlanStep{Tool: tool, Args: args})
	if err != nil || s.Binding == "" || s.Preview == "" {
		t.Fatalf("%s preview: %+v, %v", tool, s, err)
	}
	if tool == "finance.preview" {
		s.Tool = "finance.confirm"
	}
	again, err := a.Prepare(ctx, s)
	if err != nil || again != s {
		t.Fatalf("%s recheck: %+v != %+v, %v", tool, again, s, err)
	}
	return s
}

func agentReplay(t *testing.T, a *App, s agent.PlanStep, key string) string {
	t.Helper()
	ctx := context.Background()
	got, err := a.Execute(ctx, s, key)
	if err != nil || got == "" {
		t.Fatalf("%s execute: %q, %v", s.Tool, got, err)
	}
	replayed, err := a.Execute(ctx, s, key)
	if err != nil || replayed != got {
		t.Fatalf("%s replay: %q != %q, %v", s.Tool, got, replayed, err)
	}
	return got
}

func agentCount(t *testing.T, a *App, want int, query string) {
	t.Helper()
	var n int
	if err := a.db.QueryRow(query).Scan(&n); err != nil || n != want {
		t.Fatalf("%s: %d, want %d, %v", query, n, want, err)
	}
}

func TestAgentToolsTaskLifecycle(t *testing.T) {
	a := testApp(t)
	ctx := context.Background()
	s := agentPrepared(t, a, "task.create", agent.Args{Title: "准备材料", Body: "合成内容", Date: "2028-02-29"})
	agentCount(t, a, 0, "SELECT count(*) FROM task_meta")
	agentReplay(t, a, s, "task-01")
	items, err := tasks.List(a.db, tasks.Filter{})
	if err != nil || len(items) != 1 || items[0].Body != "合成内容" {
		t.Fatalf("task creation: %+v %v", items, err)
	}
	id := items[0].ID
	query := agentPrepared(t, a, "task.list", agent.Args{Title: "材料", Date: "2028-02-29"})
	if !strings.Contains(agentReplay(t, a, query, ""), "准备材料") {
		t.Fatal("missing task")
	}
	complete := agentPrepared(t, a, "task.complete", agent.Args{ID: id})
	change := agentPrepared(t, a, "task.update", agent.Args{ID: id, Title: "复核材料", Date: "2028-03-01"})
	agentReplay(t, a, change, "task-02")
	if _, err := a.Prepare(ctx, complete); !errors.Is(err, agent.ErrConflict) {
		t.Fatalf("stale preview: %v", err)
	}
	if _, err := a.Execute(ctx, complete, "task-03"); !errors.Is(err, agent.ErrConflict) {
		t.Fatalf("stale write: %v", err)
	}
	agentReplay(t, a, agentPrepared(t, a, "task.complete", agent.Args{ID: id}), "task-04")
	if v, e := tasks.Get(a.db, id); e != nil || v.Status != tasks.Done || v.Title != "复核材料" || v.DueDate != "2028-03-01" {
		t.Fatalf("completed: %+v %v", v, e)
	}
	agentReplay(t, a, agentPrepared(t, a, "task.undo", agent.Args{ID: id}), "task-05")
	if v, e := tasks.Get(a.db, id); e != nil || v.Status != tasks.Todo || v.Version != 4 {
		t.Fatalf("restored: %+v %v", v, e)
	}
}

func TestAgentToolsHealthHabitNote(t *testing.T) {
	a := testApp(t)
	ctx := context.Background()
	h := Record{Kind: "habit", Title: "阅读", Date: "2024-01-01"}
	testutil.Save(t, a.db, h)
	s := agentPrepared(t, a, "habit.check", agent.Args{Title: h.Title, Date: "2024-01-03"})
	agentReplay(t, a, s, "habit-01")
	agentCount(t, a, 1, "SELECT count(*) FROM habit_events WHERE date='2024-01-03'")
	if _, err := a.Prepare(ctx, s); !errors.Is(err, agent.ErrConflict) {
		t.Fatalf("stale habit: %v", err)
	}
	testutil.Save(t, a.db, h)
	if _, err := a.Prepare(ctx, agent.PlanStep{Tool: "habit.check", Args: agent.Args{Title: h.Title}}); !errors.Is(err, agent.ErrInput) {
		t.Fatalf("ambiguous: %v", err)
	}
	drink := agentPrepared(t, a, "health.drink", agent.Args{ML: 350, Date: "2024-01-02"})
	agentReplay(t, a, drink, "drink-01")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE kind='water' AND date='2024-01-02' AND amount=350 AND time=''")
	drink.Args.ML++
	if _, err := a.Execute(ctx, drink, "drink-01"); !errors.Is(err, agent.ErrConflict) {
		t.Fatalf("request conflict: %v", err)
	}
	agentReplay(t, a, agentPrepared(t, a, "note.create", agent.Args{Title: "记事", Body: "第二行"}), "note-01")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE kind='note' AND title='记事' AND body='第二行'")
}

func TestAgentToolsCalendar(t *testing.T) {
	a := testApp(t)
	client, _ := calendarClients(t, a)
	id := client.request("calendars", nil, 200)["defaultCalendarId"].(string)
	client.create("events/create", calendarDay("agent-event", id))
	s := agentPrepared(t, a, "calendar.query", agent.Args{Date: "2028-02-29"})
	if got := agentReplay(t, a, s, ""); !strings.Contains(got, "中文日程") {
		t.Fatal(got)
	}
}

func TestAgentToolsFinance(t *testing.T) {
	a := testApp(t)
	ctx := context.Background()
	s := agentPrepared(t, a, "finance.preview", agent.Args{Kind: "expense", Title: "合成账单", Amount: "2.5", Category: "早餐"})
	if s.Args.Amount != "2.50" || s.Args.CategoryID <= 0 || s.Args.AccountID <= 0 || !strings.Contains(s.Preview, "早餐") {
		t.Fatal(s)
	}
	agentCount(t, a, 0, "SELECT count(*) FROM finance_transactions")
	preview := s
	preview.Tool = "finance.preview"
	if _, err := a.Execute(ctx, preview, "expense-01"); !errors.Is(err, agent.ErrForbidden) {
		t.Fatalf("preview applied: %v", err)
	}
	agentReplay(t, a, s, "expense-01")
	agentCount(t, a, 1, "SELECT count(*) FROM finance_transactions WHERE amount=250")
	agentCount(t, a, 1, "SELECT count(*) FROM finance_entries WHERE delta=-250")
	in := agentPrepared(t, a, "finance.preview", agent.Args{Kind: "income", Title: "合成收入", Amount: "25"})
	if _, err := a.db.Exec(`UPDATE finance_books SET settings=json_set(settings,'$.privacy',json('true')) WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Prepare(ctx, in); !errors.Is(err, agent.ErrForbidden) {
		t.Fatalf("privacy preview: %v", err)
	}
	if _, err := a.Execute(ctx, in, "income-01"); !errors.Is(err, agent.ErrForbidden) {
		t.Fatalf("privacy write: %v", err)
	}
	agentCount(t, a, 1, "SELECT count(*) FROM finance_transactions")
}

func TestAgentToolsAccessAndRollback(t *testing.T) {
	a := testApp(t)
	ctx := context.Background()
	shared := newApp(a.db, false)
	s := agentPrepared(t, a, "task.create", agent.Args{Title: "隔离任务"})
	if _, err := shared.Prepare(ctx, s); !errors.Is(err, agent.ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := shared.Execute(ctx, s, "shared"); !errors.Is(err, agent.ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`CREATE TRIGGER agent_receipt_error BEFORE INSERT ON task_requests BEGIN SELECT RAISE(ABORT,'test rollback'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Execute(ctx, s, "rollback"); err == nil {
		t.Fatal("receipt failure not reported")
	}
	agentCount(t, a, 0, "SELECT count(*) FROM records WHERE kind='task'")
	if _, err := a.db.Exec("UPDATE prefs SET value='test-other' WHERE key='tasks.instance'"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Execute(ctx, s, "wrong"); !errors.Is(err, agent.ErrConflict) {
		t.Fatalf("instance: %v", err)
	}
}

func TestAgentToolsEngineConfirmation(t *testing.T) {
	a := testApp(t)
	ctx := context.Background()
	instance := storage.Pref(a.db, "tasks.instance")
	e := agent.Engine{Identity: agent.Identity{Instance: instance, Channel: "web", Subject: "local"}, DB: a.db, Domain: a}
	m := agent.Message{Action: "send", Instance: instance, RequestID: "prepare", Text: "新建任务 准备材料；饮水 200；支出 3.75 水果"}
	p, err := e.Handle(ctx, m)
	if err != nil || p.State != "waiting_confirmation" || len(p.Steps) != 3 || p.Steps[2].Tool != "finance.confirm" {
		t.Fatalf("prepare: %+v %v", p, err)
	}
	agentCount(t, a, 0, "SELECT count(*) FROM records")
	agentCount(t, a, 0, "SELECT count(*) FROM finance_transactions")
	confirm := agent.Message{Action: "confirm", Instance: instance, RequestID: "confirm", PlanID: p.ID, ConversationID: p.ConversationID, Version: p.Version}
	for range 2 {
		got, err := e.Handle(ctx, confirm)
		if err != nil || got.State != "succeeded" || len(got.Receipts) != 3 {
			t.Fatalf("confirm: %+v %v", got, err)
		}
	}
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE kind='task' AND title='准备材料'")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE kind='water' AND amount=200")
	agentCount(t, a, 1, "SELECT count(*) FROM finance_transactions WHERE amount=375")
}

func TestAgentToolsRejectInvalidParameters(t *testing.T) {
	a := testApp(t)
	for _, step := range []agent.PlanStep{
		{Tool: "task.create", Args: agent.Args{Title: "无效日期", Date: "2026-02-29"}},
		{Tool: "task.update", Args: agent.Args{Title: "缺少编号"}},
		{Tool: "health.drink", Args: agent.Args{ML: 250, Unit: "kg"}},
		{Tool: "habit.check", Args: agent.Args{Title: "没有这个习惯"}},
		{Tool: "calendar.query", Args: agent.Args{From: "2024-01-01", To: "2024-04-30"}},
		{Tool: "finance.preview", Args: agent.Args{Kind: "income", Amount: "2.001", Title: "无效精度"}},
		{Tool: "finance.preview", Args: agent.Args{Kind: "expense", Amount: "2", Title: "无效账户", AccountID: 9999}},
		{Tool: "finance.preview", Args: agent.Args{Kind: "expense", Amount: "2", Title: "无效分类", Category: "不存在的分类"}},
	} {
		if _, err := a.Prepare(context.Background(), step); err == nil {
			t.Fatalf("accepted malformed step: %+v", step)
		}
	}
	agentCount(t, a, 0, "SELECT count(*) FROM finance_categories WHERE name='不存在的分类'")
}
