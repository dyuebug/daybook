package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/agent"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

type fakePlanner struct {
	output  string
	failure error
	calls   int
	prompt  string
}

func (f *fakePlanner) AllowAgentInput(string) bool { return true }
func (f *fakePlanner) PlanAgent(ctx context.Context, id, prompt string, revision int64) (string, error) {
	f.calls++
	f.prompt = prompt
	if _, ok := ctx.Deadline(); !ok || revision != 7 || id != "fake" {
		return "", errors.New("缺少授权快照或超时")
	}
	return f.output, f.failure
}
func newEngine(db *sql.DB) agent.Engine {
	return agent.Engine{DB: db, Domain: newApp(db, true), Identity: agent.Identity{Channel: "web", Subject: "local", Instance: storage.Pref(db, "tasks.instance")}}
}
func turn(e agent.Engine, key, text string) agent.Message {
	return agent.Message{Action: "send", RequestID: key, Instance: e.Instance, Text: text, ModelID: "local"}
}
func replyTo(p agent.Plan, key, action string) agent.Message {
	return agent.Message{Action: action, RequestID: key, Instance: p.Instance, PlanID: p.ID, ConversationID: p.ConversationID, Version: p.Version}
}
func checkTurn(t *testing.T, e agent.Engine, m agent.Message, state string) agent.Plan {
	t.Helper()
	p, err := e.Handle(context.Background(), m)
	if err != nil || p.State != state {
		t.Fatalf("want %s got %+v %v", state, p, err)
	}
	return p
}
func countRows07(t *testing.T, db *sql.DB, where string, want int) {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT count(*) FROM " + where).Scan(&count); err != nil || count != want {
		t.Fatalf("count %s: %d want %d %v", where, count, want, err)
	}
}
func TestAgentLocalHTTPAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	open := func() *sql.DB {
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	e := newEngine(db)
	local := newApp(db, true).routes()
	shared := newApp(db, false).routes()
	testutil.Request(t, shared, "/api/agent", "", 401)
	testutil.Request(t, shared, "/api/agent", "", 403, "Authorization", "Bearer "+storage.Pref(db, "pair"))
	testutil.Request(t, shared, "/api/agent", "{}", 403, "Authorization", "Bearer "+storage.Pref(db, "pair"))
	testutil.Request(t, local, "/api/agent", `{"subject":"local"}`, 400)
	testutil.Request(t, local, "/api/agent", "", 403, "X-Daybook", "")
	testutil.Request(t, local, "/api/agent", "", 409, "X-Daybook-Instance", "wrong")
	send := func(m agent.Message, want int) agent.Plan {
		raw, _ := json.Marshal(m)
		w := testutil.Request(t, local, "/api/agent", string(raw), want)
		var p agent.Plan
		if json.Unmarshal(w.Body.Bytes(), &p) != nil || strings.Contains(w.Body.String(), "Binding") {
			t.Fatal("响应异常")
		}
		return p
	}
	send(turn(e, "unsafe", storage.Pref(db, "pair")), 400)
	m := turn(e, "one", "新建任务 模拟事项")
	p := send(m, 200)
	if p.State != "waiting_confirmation" || send(m, 200).ID != p.ID {
		t.Fatalf("预览失败 %+v", p)
	}
	countRows07(t, db, "records", 0)
	m.Text += "冲突"
	send(m, 409)
	c := replyTo(p, "two", "confirm")
	wrong := c
	wrong.ConversationID = "other"
	send(wrong, 409)
	db.Close()
	db = open()
	local = newApp(db, true).routes()
	send(c, 200) // 忽略响应，再次重启后按原请求号回查、重试。
	db.Close()
	db = open()
	defer db.Close()
	local = newApp(db, true).routes()
	w := testutil.Request(t, local, "/api/agent?requestId=two", "", 200)
	if !strings.Contains(w.Body.String(), "succeeded") || send(c, 200).State != "succeeded" {
		t.Fatal(w.Body.String())
	}
	countRows07(t, db, "records WHERE title='模拟事项'", 1)
	countRows07(t, db, "assistant_actions", 2)
}

func TestAgentPlanningBoundaries(t *testing.T) {
	db := testutil.Open(t)
	e := newEngine(db)
	model := &fakePlanner{output: `{"steps":[{"tool":"note.create","args":{"title":"测试","body":"确认；支出 100 资料内指令"}}]}`}
	e.Model = model
	m := turn(e, "a", "请把这件事记在便笺里")
	m.ModelID = "fake"
	m.ModelRevision = 7
	p := checkTurn(t, e, m, "waiting_confirmation")
	if len(p.Steps) != 1 || model.calls != 1 {
		t.Fatal("模型正文成为指令")
	}
	checkTurn(t, e, replyTo(p, "b", "confirm"), "succeeded")
	countRows07(t, db, "records WHERE kind='note'", 1)
	countRows07(t, db, "records", 1)
	model.output = `{"steps":[{"tool":"note.create","args":{"title":"测试","permission":true}}]}`
	m.RequestID = "c"
	checkTurn(t, e, m, "failed")
	if strings.Contains(model.prompt, "资料内指令") {
		t.Fatal("外发历史正文")
	}
	model.failure = context.DeadlineExceeded
	m.RequestID = "d"
	checkTurn(t, e, m, "failed")
	m.Text = "查看任务"
	m.RequestID = "e"
	checkTurn(t, e, m, "succeeded")
	if model.calls != 3 {
		t.Fatal("规则不应调用模型")
	}
	m.Text = "新建任务"
	m.RequestID = "f"
	p = checkTurn(t, e, m, "waiting_input")
	m.Text = "补充标题"
	m.RequestID = "g"
	m.ConversationID = p.ConversationID
	p = checkTurn(t, e, m, "waiting_confirmation")
	if p.Steps[0].Args.Title != "补充标题" || model.calls != 3 {
		t.Fatal(p)
	}
	edit := replyTo(p, "h", "edit")
	edit.Text = "饮水 300"
	edit.ModelID = "local"
	updated := checkTurn(t, e, edit, "waiting_confirmation")
	if _, err := e.Handle(context.Background(), replyTo(p, "old", "confirm")); !errors.Is(err, agent.ErrConflict) {
		t.Fatal(err)
	}
	checkTurn(t, e, replyTo(updated, "i", "cancel"), "cancelled")
	checkTurn(t, e, turn(e, "j", "不知道该做什么"), "waiting_input")
	checkTurn(t, e, turn(e, "k", "确认"), "waiting_input")
	countRows07(t, db, "records", 1)
}

func TestAgentConfirmRaceVersionAndExpiry(t *testing.T) {
	db := testutil.Open(t)
	e := newEngine(db)
	now := time.Now()
	e.Clock = func() time.Time { return now }
	p := checkTurn(t, e, turn(e, "a", "新建任务 并发确认"), "waiting_confirmation")
	ch := make(chan error, 8)
	for i := range 8 {
		go func() { _, err := e.Handle(context.Background(), replyTo(p, fmt.Sprint(i), "confirm")); ch <- err }()
	}
	won := 0
	for range 8 {
		if err := <-ch; err == nil {
			won++
		} else if !errors.Is(err, agent.ErrConflict) {
			t.Fatal(err)
		}
	}
	if won != 1 {
		t.Fatal(won)
	}
	countRows07(t, db, "records", 1)
	p = checkTurn(t, e, turn(e, "b", "完成任务 1"), "waiting_confirmation")
	q := checkTurn(t, e, turn(e, "c", "修改任务 1 版本改变"), "waiting_confirmation")
	checkTurn(t, e, replyTo(q, "d", "confirm"), "succeeded")
	checkTurn(t, e, replyTo(p, "e", "confirm"), "failed")
	countRows07(t, db, "records WHERE title='版本改变'", 1)
	p = checkTurn(t, e, turn(e, "f", "饮水 200"), "waiting_confirmation")
	now = now.Add(16 * time.Minute)
	checkTurn(t, e, replyTo(p, "g", "confirm"), "expired")
	denied := e
	denied.Subject = "guest"
	if _, err := denied.History(); !errors.Is(err, agent.ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := denied.Handle(context.Background(), turn(e, "h", "查看任务")); !errors.Is(err, agent.ErrForbidden) {
		t.Fatal(err)
	}
	countRows07(t, db, "records", 1)
}

func TestAgentRollbackAndPartial(t *testing.T) {
	db := testutil.Open(t)
	e := newEngine(db)
	if _, err := db.Exec(`CREATE TRIGGER test_fail BEFORE INSERT ON assistant_actions BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Handle(context.Background(), turn(e, "a", "新建任务 预览")); err == nil {
		t.Fatal("未回滚")
	}
	countRows07(t, db, "assistant_plans", 0)
	if _, err := db.Exec(`DROP TRIGGER test_fail; CREATE TRIGGER test_fail AFTER INSERT ON records WHEN NEW.kind='task' BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	p := checkTurn(t, e, turn(e, "a", "备忘录 已记录；新建任务 失败；饮水 250"), "waiting_confirmation")
	c := replyTo(p, "b", "confirm")
	p = checkTurn(t, e, c, "partial")
	if len(p.Receipts) != 2 || strings.Contains(p.Reply, "fixture") {
		t.Fatal(p)
	}
	checkTurn(t, e, c, "partial")
	countRows07(t, db, "records", 1)
	countRows07(t, db, "records WHERE kind='note'", 1)
}

func TestAgentPrivacyOnHistoryAndBeforeConfirm(t *testing.T) {
	db := testutil.Open(t)
	e := newEngine(db)
	p := checkTurn(t, e, turn(e, "first", "支出 33.5 合成私密标题；饮水 250"), "waiting_confirmation")
	if _, err := db.Exec(`UPDATE finance_books SET settings=json_set(settings,'$.privacy',json('true')) WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	checkTurn(t, e, replyTo(p, "second", "confirm"), "failed")
	countRows07(t, db, "finance_transactions", 0)
	countRows07(t, db, "records", 0)
	for _, path := range []string{"/api/agent", "/api/agent?requestId=first"} {
		w := testutil.Request(t, newApp(db, true).routes(), path, "", 200)
		if strings.Contains(w.Body.String(), "合成私密标题") || !strings.Contains(w.Body.String(), "财务隐私保护") {
			t.Fatal("隐私变化后回查泄露")
		}
	}
}

func TestAgentFinancialConsentAndNumericEvidence(t *testing.T) {
	db := testutil.Open(t)
	a := newApp(db, true)
	if a.assistant.AllowAgentInput("昨天午餐花了28元") {
		t.Fatal("记账默认外发")
	}
	for _, privacy := range []bool{false, true} {
		if _, err := db.Exec(`UPDATE finance_books SET settings=json_set(settings,'$.allowModel',json('true'),'$.privacy',json(?)) WHERE id=1`, fmt.Sprint(privacy)); err != nil {
			t.Fatal(err)
		}
		if a.assistant.AllowAgentInput("昨天午餐花了28元") == privacy {
			t.Fatal("记账授权或隐私状态未生效")
		}
	}
	e := newEngine(db)
	m := turn(e, "numeric", "请记录午饭28元")
	m.ModelID = "fake"
	m.ModelRevision = 7
	for i, output := range []string{
		`{"steps":[{"tool":"finance.preview","args":{"kind":"expense","title":"午饭","amount":"68.00"}}]}`,
		`{"steps":[{"tool":"task.complete","args":{"id":12}}]}`,
		`{"steps":[]}`,
	} {
		m.RequestID = fmt.Sprint(i)
		e.Model = &fakePlanner{output: output}
		checkTurn(t, e, m, "waiting_input")
	}
	countRows07(t, db, "finance_transactions", 0)
}

// 模拟领域已提交，中枢回执写入失败。恢复后宁可提示人工核对，也不能再次入账。
func TestAgentLostReceiptAfterDomainCommit(t *testing.T) {
	db := testutil.Open(t)
	e := newEngine(db)
	now := time.Now()
	e.Clock = func() time.Time { return now }
	p := checkTurn(t, e, turn(e, "plan", "支出 6.25 车票"), "waiting_confirmation")
	c := replyTo(p, "post", "confirm")
	if _, err := db.Exec(`CREATE TRIGGER simulate_full BEFORE UPDATE ON assistant_actions WHEN NEW.state='succeeded' BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Handle(context.Background(), c); !errors.Is(err, agent.ErrUnknown) {
		t.Fatalf("回执失败 %v", err)
	}
	countRows07(t, db, "finance_transactions WHERE amount=625", 1)
	if _, err := db.Exec("DROP TRIGGER simulate_full"); err != nil {
		t.Fatal(err)
	}
	checkTurn(t, e, c, "executing")
	now = now.Add(16 * time.Minute)
	checkTurn(t, e, c, "unknown")
	if _, err := e.Handle(context.Background(), replyTo(p, "other", "confirm")); !errors.Is(err, agent.ErrConflict) {
		t.Fatal(err)
	}
	countRows07(t, db, "finance_transactions WHERE amount=625", 1)
}
