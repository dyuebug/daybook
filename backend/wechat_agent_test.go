package backend

import (
	"context"
	"daybook/backend/internal/agent"
	"daybook/backend/internal/assistant"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func wxTestInput(a *App) assistant.WechatInput {
	in := assistant.WechatInput{Subject: "simulated", Instance: storage.Pref(a.db, "tasks.instance"), Mode: "convenient", SessionMinutes: 30, RetentionDays: 7, Valid: func() bool { return true }, Grants: map[string]bool{}}
	for _, key := range strings.Fields("drink health habit task note finance calendar reminder focus countdown") {
		in.Grants[key] = true
	}
	return in
}
func wxSend(t *testing.T, a *App, in assistant.WechatInput, key, text, want string) string {
	t.Helper()
	in.RequestID, in.Text = key, text
	r, err := a.assistant.WechatHandle(context.Background(), in)
	if err != nil || r.State != want || r.Reply == "" {
		t.Fatalf("%s: want %s, got %+v %v", text, want, r, err)
	}
	return r.Reply
}

func TestWechat08Finance(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	for i, pair := range [][2]string{{"午饭35元。", "35.00"}, {"改成38。", "38.00"}, {"再加奶茶15。", "53.00"}, {"改成20", "指定编号"}} {
		if r := wxSend(t, a, in, fmt.Sprint(i), pair[0], "waiting_confirmation"); !strings.Contains(r, pair[1]) {
			t.Fatal(r)
		}
	}
	agentCount(t, a, 0, "SELECT count(*) FROM finance_transactions")
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m := in
			m.Text = "确认"
			m.RequestID = fmt.Sprint("confirm", i)
			a.handleWechat(context.Background(), m)
		}()
	}
	wg.Wait()
	agentCount(t, a, 2, "SELECT count(*) FROM finance_transactions")
	agentCount(t, a, 5300, "SELECT sum(amount) FROM finance_transactions")
	agentCount(t, a, 2, "SELECT count(*) FROM finance_entries")
	wxSend(t, a, in, "again", "确认", "expired")
	if r := wxSend(t, a, in, "review", "查询上一条结果", "succeeded"); !strings.Contains(r, "已完成2笔") {
		t.Fatal(r)
	}
	wxSend(t, a, in, "ambiguous", "撤销刚才的操作", "failed")
	agentCount(t, a, 5300, "SELECT sum(amount) FROM finance_transactions WHERE deleted=0")
	wxSend(t, a, in, "undo", "撤销上一笔记账", "waiting_confirmation")
	wxSend(t, a, in, "ok", "确认", "succeeded")
	agentCount(t, a, 3800, "SELECT sum(amount) FROM finance_transactions WHERE deleted=0")
	wxSend(t, a, in, "two", "午餐25元，咖啡18元。", "waiting_confirmation")
	wxSend(t, a, in, "del", "删除第1项", "waiting_confirmation")
	wxSend(t, a, in, "cancel", "取消", "cancelled")
	wxSend(t, a, in, "after", "确认", "expired")
	agentCount(t, a, 2, "SELECT count(*) FROM finance_transactions")
}

func TestWechat08RestartAndUndo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wx.db")
	open := func() *App {
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return newApp(db, true)
	}
	a := open()
	in := wxTestInput(a)
	for i := 0; i < 3; i++ {
		r := wxSend(t, a, in, "first", "喝水300毫升。", "succeeded")
		if !strings.Contains(r, "300") {
			t.Fatal(r)
		}
	}
	a.db.Close()
	a = open()
	defer a.db.Close()
	wxSend(t, a, in, "first", "喝水300毫升。", "succeeded")
	wxSend(t, a, in, "second", "喝水300毫升。", "succeeded")
	agentCount(t, a, 2, "SELECT count(*) FROM records WHERE kind='water' AND amount=300")
	wxSend(t, a, in, "undo", "刚才那次喝水记录错了。", "waiting_confirmation")
	wxSend(t, a, in, "ok", "确认", "succeeded")
	agentCount(t, a, 1, "SELECT count(*) FROM health_details WHERE deleted_at IS NULL")
	if r := wxSend(t, a, in, "missing", "喝水", "waiting_input"); !strings.Contains(r, "毫升") {
		t.Fatal(r)
	}
	wxSend(t, a, in, "add", "250毫升", "waiting_confirmation")
	wxSend(t, a, in, "accept", "确认", "succeeded")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE kind='water' AND amount=250")
	e := agent.Engine{DB: a.db, Identity: agent.Identity{Channel: "wechat", Subject: in.Subject, Instance: in.Instance},
		Wechat: &agent.WechatPolicy{Valid: in.Valid, Grants: in.Grants, TTL: time.Minute}}
	h, err := e.History()
	if err != nil || len(h.Plans) == 0 {
		t.Fatalf("history: %v", err)
	}
	if _, ok := wxUndo(h.Plans, "刚才那次喝水记录错了", h.Plans[0].ExpiresAt); ok {
		t.Fatal("会话过期仍能撤销")
	}
	if r := wxSend(t, a, in, "weight", "今天体重", "waiting_input"); !strings.Contains(r, "公斤") {
		t.Fatal(r)
	}
	wxSend(t, a, in, "kg", "68.5公斤", "waiting_confirmation")
	wxSend(t, a, in, "accept-weight", "确认", "succeeded")
	agentCount(t, a, 1, "SELECT count(*) FROM health_details WHERE metric='weight'")
}

const wxCompound = "明天上午九点安排客户会议，提前半小时提醒，今天打车35元，另外周五交项目方案。"

func TestWechat08Compound(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	d, err := a.wxDates(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	steps, _ := d.parse(strings.TrimSuffix(wxCompound, "。"), true)
	if len(steps) != 4 {
		t.Fatalf("parsed: %+v", steps)
	}
	for _, s := range steps {
		if s.Tool == "calendar.remind" {
			s.Args.OriginRequest = "preview"
		}
		if _, err := a.prepareWechat(context.Background(), s, time.Now()); err != nil {
			t.Fatalf("preview %+v %v", s, err)
		}
	}
	r := wxSend(t, a, in, "1", wxCompound, "waiting_confirmation")
	if !strings.Contains(r, "4.") || !strings.Contains(r, "09:00") {
		t.Fatal(r)
	}
	wxSend(t, a, in, "2", "只执行第2项", "waiting_confirmation")
	r = wxSend(t, a, in, "3", "会议改为十点半", "waiting_confirmation")
	if !strings.Contains(r, "10:30") {
		t.Fatal(r)
	}
	r = wxSend(t, a, in, "4", "只执行第1和第4项", "succeeded")
	if strings.Count(r, "按选择跳过") != 2 {
		t.Fatal(r)
	}
	agentCount(t, a, 1, "SELECT count(*) FROM calendar_requests WHERE operation='events/create'")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE kind='task' AND title='交项目方案'")
	agentCount(t, a, 0, "SELECT count(*) FROM finance_transactions")
	wxSend(t, a, in, "5", wxCompound, "waiting_confirmation")
	r = wxSend(t, a, in, "6", "取消记账", "waiting_confirmation")
	if strings.Contains(r, "35.00") {
		t.Fatal(r)
	}
	wxSend(t, a, in, "7", "全部取消", "cancelled")
	agentCount(t, a, 1, "SELECT count(*) FROM calendar_requests")
}

func TestWechat08Common(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	wxSend(t, a, in, "1", "今天体重68.5公斤。", "succeeded")
	agentCount(t, a, 1, "SELECT count(*) FROM health_details WHERE metric='weight'")
	wxSend(t, a, in, "2", "明天下午三点提醒我交电费。", "waiting_confirmation")
	wxSend(t, a, in, "3", "确认", "succeeded")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE title='交电费' AND time='15:00' AND remind=1")
	var id int64
	if err := a.db.QueryRow("SELECT id FROM records WHERE title='交电费'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	in.Grants["reminder"] = false
	wxSend(t, a, in, "no-reminder", fmt.Sprintf("修改任务 %d 修改外发内容", id), "failed")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE title='交电费'")
	in.Grants["reminder"] = true
	wxSend(t, a, in, "4", "记一下，快递放在物业。", "succeeded")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE kind='note' AND title='快递放在物业'")
	r := wxSend(t, a, in, "5", "明天有什么安排？", "succeeded")
	if !strings.Contains(r, "交电费") {
		t.Fatal(r)
	}
	wxSend(t, a, in, "6", "/task 今天 买牛奶", "succeeded")
	if r := wxSend(t, a, in, "7", "今天还有哪些任务没有完成？", "succeeded"); !strings.Contains(r, "买牛奶") || strings.Contains(r, "交电费") {
		t.Fatal(r)
	}
	wxSend(t, a, in, "8", "开始25分钟专注。", "succeeded")
	wxSend(t, a, in, "9", "开始25分钟专注。", "failed")
	for range 2 {
		testutil.Save(t, a.db, Record{Kind: "count", Title: "生日", Date: "2030-01-01"})
	}
	wxSend(t, a, in, "10", "距离生日还有多少天？", "waiting_input")
	wxSend(t, a, in, "11", "2", "succeeded")
}

func TestWechat08PermissionsAndConflict(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	in.Grants["reminder"] = false
	wxSend(t, a, in, "deny", "明天下午三点提醒我交电费", "failed")
	in.Mode = "cautious"
	wxSend(t, a, in, "cautious", "喝水300毫升", "waiting_confirmation")
	other := in
	other.Subject = "rebound"
	wxSend(t, a, other, "confirm", "确认", "expired")
	in.Grants["drink"] = false
	wxSend(t, a, in, "revoked", "确认", "failed")
	agentCount(t, a, 0, "SELECT count(*) FROM records")
	in.Mode = "balanced"
	wxSend(t, a, in, "note", "记一下，测试", "succeeded")
	wxSend(t, a, in, "task", "新建任务 核对版本", "waiting_confirmation")
	wxSend(t, a, in, "save", "确认", "succeeded")
	var id int64
	if err := a.db.QueryRow("SELECT id FROM records WHERE kind='task'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	wxSend(t, a, in, "change", fmt.Sprintf("修改任务 %d 新标题", id), "waiting_confirmation")
	agentReplay(t, a, agentPrepared(t, a, "task.update", agent.Args{ID: id, Title: "本机已改"}), "local-change")
	wxSend(t, a, in, "stale", "确认", "failed")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE title='本机已改'")
	wxSend(t, a, in, "finish", fmt.Sprintf("完成任务 %d", id), "waiting_confirmation")
	wxSend(t, a, in, "finished", "确认", "succeeded")
	wxSend(t, a, in, "undo", "撤销刚才的操作", "waiting_confirmation")
	wxSend(t, a, in, "undone", "确认", "succeeded")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE kind='task' AND done=0")
	wxSend(t, a, in, "forbidden", "获取配对码", "failed")
}

func TestWechat08ModelPolicy(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	in.Grants["model"] = true
	fake := &fakePlanner{}
	e := agent.Engine{DB: a.db, Domain: wxDomain{a, time.Now()}, Identity: agent.Identity{Channel: "wechat", Subject: in.Subject, Instance: in.Instance}, Model: fake, Wechat: &agent.WechatPolicy{Grants: in.Grants, Valid: in.Valid, TTL: time.Minute, Mode: "convenient"}}
	m := turn(e, "model1", "请帮我记下买菜这件事")
	m.ModelID, m.ModelRevision = "fake", 7
	fake.failure = context.DeadlineExceeded
	checkTurn(t, e, m, "failed")
	fake.failure = nil
	fake.output = `{"steps":[{"tool":"task.create","args":{"title":"买菜","permission":"local"}}]}`
	m.RequestID = "model2"
	checkTurn(t, e, m, "failed")
	fake.output = `{"steps":[{"tool":"task.create","args":{"title":"买菜"}}]}`
	m.RequestID = "model3"
	p := checkTurn(t, e, m, "waiting_confirmation")
	if fake.calls != 3 {
		t.Fatal(fake.calls)
	}
	e.Clock = func() time.Time { return p.ExpiresAt.Add(time.Second) }
	checkTurn(t, e, replyTo(p, "expired", "confirm"), "expired")
	agentCount(t, a, 0, "SELECT count(*) FROM records")
}

func TestWechat08FullCompound(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	if _, err := a.db.Exec("INSERT INTO channels(kind,config) VALUES('wechat','test-double')"); err != nil {
		t.Fatal(err)
	}
	wxSend(t, a, in, "plan", wxCompound, "waiting_confirmation")
	wxSend(t, a, in, "full", "确认全部", "succeeded")
	agentCount(t, a, 2, "SELECT count(*) FROM calendar_requests")
	agentCount(t, a, 1, "SELECT count(*) FROM finance_transactions WHERE amount=3500")
	agentCount(t, a, 1, "SELECT count(*) FROM records WHERE title='交项目方案'")
}

func TestWechat08Habit(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	for range 2 {
		testutil.Save(t, a.db, Record{Kind: "habit", Title: "阅读", Date: "2024-01-01"})
	}
	if _, err := a.db.Exec("UPDATE habit_goals SET unit='分钟',target=30000,record_type='duration'"); err != nil {
		t.Fatal(err)
	}
	wxSend(t, a, in, "habit", "今天阅读30分钟", "waiting_input")
	agentCount(t, a, 0, "SELECT count(*) FROM habit_events")
	wxSend(t, a, in, "select", "选择第2项", "waiting_confirmation")
	wxSend(t, a, in, "check", "确认", "succeeded")
	agentCount(t, a, 1, "SELECT count(*) FROM habit_events")
	wxSend(t, a, in, "zero", "今天阅读0分钟", "waiting_input")
	agentCount(t, a, 1, "SELECT count(*) FROM habit_events")
}

func TestWechat08PartialAndMask(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	in.Mask = true
	wxSend(t, a, in, "plan", wxCompound, "waiting_confirmation")
	result := wxSend(t, a, in, "commit", "确认全部", "partial")
	if !strings.Contains(result, "第3项起未执行") {
		t.Fatal(result)
	}
	agentCount(t, a, 1, "SELECT count(*) FROM calendar_requests")
	agentCount(t, a, 0, "SELECT count(*) FROM finance_transactions")
	agentCount(t, a, 0, "SELECT count(*) FROM records WHERE kind='task'")
	wxSend(t, a, in, "retry", "确认全部", "expired")
	agentCount(t, a, 1, "SELECT count(*) FROM calendar_requests")
	preview := wxSend(t, a, in, "masked", "午餐25元，咖啡18元", "waiting_confirmation")
	if strings.Contains(preview, "午餐") || strings.Contains(preview, "咖啡") || !strings.Contains(preview, "43.00") {
		t.Fatal(preview)
	}
	wxSend(t, a, in, "yes", "确认记账", "succeeded")
	agentCount(t, a, 2, "SELECT count(*) FROM finance_transactions")
}
