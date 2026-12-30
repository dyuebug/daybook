package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/jobs"
	"daybook/backend/internal/records"
	"daybook/backend/internal/reminders"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
	"daybook/backend/internal/weixin"
)

type mockWechat struct {
	inbox   chan []weixin.Message
	replies chan string
	poll    chan struct{}
}

func (m *mockWechat) Start(context.Context) (weixin.Login, error) {
	return weixin.Login{QR: "https://weixin.qq.com/test", Code: "private-qr", Status: "wait"}, nil
}
func (m *mockWechat) Poll(ctx context.Context, l weixin.Login) (weixin.Login, error) {
	if m.poll != nil {
		close(m.poll)
		<-ctx.Done()
	}
	if l.VerifyCode != "1234" {
		l.Status = "need_verifycode"
		return l, nil
	}
	return weixin.Login{Status: "confirmed", Account: weixin.Account{Token: "private-token", UserID: "only-owner", BotID: "sample"}}, nil
}
func (m *mockWechat) Updates(ctx context.Context, account weixin.Account, cursor string) ([]weixin.Message, string, error) {
	select {
	case <-ctx.Done():
		return nil, cursor, ctx.Err()
	case batch := <-m.inbox:
		if batch == nil {
			return nil, cursor, weixin.ErrExpired
		}
		return batch, "private-cursor", nil
	}
}
func (m *mockWechat) Send(ctx context.Context, account weixin.Account, to, token, text string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case m.replies <- to + " " + token + " " + text:
		return nil
	}
}
func (m *mockWechat) reply(t *testing.T) string {
	t.Helper()
	select {
	case s := <-m.replies:
		return s
	case <-time.After(3 * time.Second):
		t.Fatal("等待模拟微信回复超时")
		return ""
	}
}
func bindTestWechat(t *testing.T, a *Service, m *mockWechat) {
	t.Helper()
	a.wx.client = m
	t.Cleanup(a.StopWechat)
	const route = "/api/assistant"
	testutil.Request(t, a, route, `{"action":"login"}`, 200)
	if v := a.wechatStatus(); v.Status != "wait" || !strings.HasPrefix(v.QR, "iVBOR") {
		t.Fatal("缺少登录二维码")
	}
	testutil.Request(t, a, route, `{"action":"poll"}`, 200)
	if a.wechatStatus().Status != "need_verifycode" {
		t.Fatal("缺少验证步骤")
	}
	response := testutil.Request(t, a, route, `{"action":"poll","code":"1234"}`, 200)
	if strings.Contains(response.Body.String(), "private-") || strings.Contains(response.Body.String(), "only-owner") || a.wechatStatus().Status != "connected" {
		t.Fatal("微信绑定响应异常")
	}
	testutil.Request(t, a, route, `{"action":"notify","enabled":true}`, 400)
}

func TestWechatSession(t *testing.T) {
	a := testApp(t)
	useLegacyTestHandler(a)
	a.Connection, a.Messages = jobs.New("connection"), jobs.New("messages")
	m := &mockWechat{inbox: make(chan []weixin.Message, 4), replies: make(chan string, 10)}
	bindTestWechat(t, a, m)
	authorizeTestWechat(t, a)
	msg := weixin.Message{From: "only-owner", ID: "1", ContextToken: "context-1", Text: "/task 复习"}
	other := weixin.Message{From: "stranger", ID: "2", Text: "/task 不应创建"}
	doc := weixin.Message{From: "only-owner", ID: "3", ContextToken: "context-3", Name: "笔记.md", Data: []byte("/task 文档内容"), MIME: "text/plain"}
	m.inbox <- []weixin.Message{other, msg, msg, doc}
	s, _ := a.readState()
	if reply := m.reply(t); !strings.HasPrefix(reply, "only-owner context-1 "+s.Welcome) || !strings.Contains(reply, "复习") {
		t.Fatalf("首条回复 %q", reply)
	}
	if reply := m.reply(t); strings.Contains(reply, s.Welcome) || !strings.Contains(reply, "笔记.md") {
		t.Fatalf("附件回复 %q", reply)
	}
	if tasks, err := a.tasks(); err != nil || len(tasks) != 1 {
		t.Fatal("重复消息或附件产生意外任务", tasks, err)
	}
	if docs, err := a.searchDocuments("", 50, 200); err != nil || len(docs) != 1 || docs[0].Body != "/task 文档内容" {
		t.Fatal("文档内容不符")
	}
	testutil.Request(t, a, "/api/assistant", `{"action":"notify","enabled":true}`, 200)
	a.StopWechat()
	for _, job := range []*jobs.Job{a.Connection, a.Messages} {
		st := job.Snapshot()
		if !st.Stopped || st.LastSuccess == nil || st.ErrorCode != "" {
			t.Fatal(st)
		}
	}
	a.RestoreWechat()
	if v := a.wechatStatus(); !v.Notify || !v.CanNotify {
		t.Fatal("未恢复提醒")
	}
	now := time.Now()
	testutil.Save(t, a.DB, records.Record{Kind: "task", Title: "英语听力", Remind: true, Time: now.Format("15:04"), Date: now.Format(time.DateOnly)})
	if err := (&reminders.Service{DB: a.DB}).Dispatch(now, a.SendReminder); err != nil {
		t.Fatal(err)
	}
	if reply := m.reply(t); !strings.HasPrefix(reply, "only-owner context-3 ") || !strings.Contains(reply, "英语听力") {
		t.Fatal(reply)
	}
	m.inbox <- []weixin.Message{msg, {ID: "4", From: "only-owner", Text: "/status"}}
	if reply := m.reply(t); !strings.Contains(reply, "微信已连接") || strings.Contains(reply, s.Welcome) {
		t.Fatal(reply)
	}
	testutil.Request(t, a, "/api/assistant", `{"action":"disconnect"}`, 200)
	a.RestoreWechat()
	var n int
	if err := a.DB.QueryRow("SELECT count(*) FROM channels WHERE kind='wechat'").Scan(&n); err != nil || n != 0 || a.wechatStatus().Status != "disconnected" || storage.Pref(a.DB, "assistant.wechat") != "" {
		t.Fatal("断开时仍保留微信连接")
	}
}
func TestWechatRestoreReadFailure(t *testing.T) {
	a := testApp(t)
	a.Connection = jobs.New("connection")
	a.RestoreWechat()
	if a.Connection.Snapshot().State != "idle" {
		t.Fatal("空会话误报")
	}
	if err := a.DB.Close(); err != nil {
		t.Fatal(err)
	}
	a.RestoreWechat()
	if st := a.Connection.Snapshot(); st.State != "failed" || st.ConsecutiveFailures != 1 || a.wechatStatus().Error == "" {
		t.Fatalf("会话读取失败未记录 %+v", st)
	}
}

func TestWechatCursorRetry(t *testing.T) {
	a := testApp(t)
	a.Messages = jobs.New("messages")
	ctx := t.Context()
	a.wx.running = ctx
	account := weixin.Account{Token: "test", UserID: "owner"}
	a.wx.session = wechatSession{Account: account, Seen: []string{"seen"}}
	batch := []weixin.Message{{ID: "seen", From: account.UserID}}
	replay := func() error { return a.consumeWechat(ctx, &mockWechat{}, account, batch, "", "next") }
	if _, err := a.DB.Exec(`CREATE TEMP TRIGGER fail_cursor BEFORE INSERT ON prefs WHEN NEW.key='assistant.wechat' BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	if replay() == nil || a.Messages.Snapshot().State != "failed" || a.wx.session.Cursor != "" {
		t.Fatal("模拟游标保存失败未生效")
	}
	if _, err := a.DB.Exec("DROP TRIGGER fail_cursor"); err != nil {
		t.Fatal(err)
	}
	if err := replay(); err != nil || a.wx.session.Cursor != "next" {
		t.Fatal("游标未恢复", err)
	}
	if st := a.Messages.Snapshot(); st.State != "ok" || st.ConsecutiveFailures != 0 || st.LastFailure == nil || st.LastSuccess == nil {
		t.Fatalf("游标已恢复但状态未更新 %+v", st)
	}
}

func TestWechatSessionWriteFailure(t *testing.T) {
	a := testApp(t)
	useLegacyTestHandler(a)
	a.Messages = jobs.New("messages")
	ctx := t.Context()
	a.wx.running = ctx
	account := weixin.Account{Token: "test", UserID: "owner"}
	a.wx.session = wechatSession{Account: account}
	authorizeTestWechat(t, a)
	m := &mockWechat{replies: make(chan string, 2)}
	if _, err := a.DB.Exec(`CREATE TEMP TRIGGER fail_session BEFORE INSERT ON prefs WHEN NEW.key='assistant' BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	batch := []weixin.Message{{ID: "one", Text: "/task 合成测试", From: account.UserID}}
	if err := a.consumeWechat(ctx, m, account, batch, "", "first"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.reply(t), "处理未完成") || a.Messages.Snapshot().State != "failed" {
		t.Fatal("会话写入失败后发送提示成功，处理状态未体现失败")
	}
	if _, err := a.DB.Exec("DROP TRIGGER fail_session"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(`CREATE TEMP TRIGGER fail_cursor BEFORE INSERT ON prefs WHEN NEW.key='assistant.wechat' BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	if a.consumeWechat(ctx, m, account, batch, "first", "second") == nil {
		t.Fatal("未复现游标写入失败")
	}
	if _, err := a.DB.Exec("DROP TRIGGER fail_cursor"); err != nil {
		t.Fatal(err)
	}
	if err := a.consumeWechat(ctx, m, account, batch, "first", "second"); err != nil || a.Messages.Snapshot().State != "failed" {
		t.Fatal("游标恢复不应掩盖上次消息处理失败")
	}
	batch = append(batch, weixin.Message{ID: "two", Text: "/status", From: account.UserID})
	if err := a.consumeWechat(ctx, m, account, batch, "second", "next"); err != nil {
		t.Fatal(err)
	}
	if tasks, err := a.tasks(); err != nil || len(tasks) != 1 || a.Messages.Snapshot().State != "ok" || len(m.replies) != 1 {
		t.Fatal("会话恢复后未正确去重或重置状态")
	}
}

type closingWechat struct {
	mockWechat
	started, cancelled, release chan struct{}
}

func (m *closingWechat) Updates(ctx context.Context, _ weixin.Account, cursor string) ([]weixin.Message, string, error) {
	close(m.started)
	<-ctx.Done()
	close(m.cancelled)
	<-m.release
	return nil, cursor, ctx.Err()
}

func TestWechatStopJoinsReceiver(t *testing.T) {
	a := testApp(t)
	m := &closingWechat{started: make(chan struct{}), cancelled: make(chan struct{}), release: make(chan struct{})}
	a.wx.client = m
	a.Connection = jobs.New("connection")
	a.wx.Lock()
	a.startWechat()
	a.wx.Unlock()
	<-m.started
	done := make(chan struct{})
	go func() { defer close(done); a.StopWechat() }()
	<-m.cancelled
	select {
	case <-done:
		close(m.release)
		t.Fatal("接收循环还未退出，StopWechat 已返回")
	case <-time.After(30 * time.Millisecond):
		close(m.release)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("接收循环未退出")
	}
	if st := a.Connection.Snapshot(); !st.Stopped || st.LastFailure != nil {
		t.Fatal(st)
	}
}

func TestWechatReceiverRestartIdle(t *testing.T) {
	a := testApp(t)
	a.Connection, a.Messages = jobs.New("connection"), jobs.New("messages")
	a.StopWechat()
	bindTestWechat(t, a, &mockWechat{inbox: make(chan []weixin.Message)})
	if st := a.Messages.Snapshot(); st.State != "idle" || st.Stopped || st.LastSuccess != nil {
		t.Fatalf("已连接尚未处理首条消息 %+v", st)
	}
}

func TestWechatCancelledLoginAndExpiry(t *testing.T) {
	a := testApp(t)
	m := &mockWechat{poll: make(chan struct{}), inbox: make(chan []weixin.Message, 1)}
	a.wx.client = m
	testutil.Request(t, a, "/api/assistant", `{"action":"login"}`, 200)
	done := make(chan error, 1)
	go func() { done <- a.wechatAction(context.Background(), input{Action: "poll", Code: "1234"}) }()
	select {
	case <-m.poll:
	case <-time.After(3 * time.Second):
		t.Fatal("轮询未启动")
	}
	testutil.Request(t, a, "/api/assistant", `{"action":"cancel"}`, 200)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("取消超时")
	}
	if a.wechatStatus().Status != "disconnected" {
		t.Fatal("过期请求覆盖连接状态")
	}
	m.poll = nil
	bindTestWechat(t, a, m)
	m.inbox <- nil
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		if a.wechatStatus().Status == "expired" && storage.Pref(a.DB, "assistant.wechat") == "" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("授权过期后未移除微信连接")
}
