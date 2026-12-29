package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
	"daybook/backend/internal/weixin"
)

type connectionsView struct {
	Instance string
	Wechat   wechatView
	QQ       qqView
	Model    string
}

func connectionRequest(t *testing.T, a *Service, view, action, revision string, status int) connectionsView {
	t.Helper()
	body := ""
	if action != "" {
		data, _ := json.Marshal(map[string]any{"instance": storage.Pref(a.DB, "tasks.instance"), "action": action, "revision": revision, "enabled": true, "code": "1234"})
		body = string(data)
	}
	rec := testutil.Request(t, a, "/api/assistant?view="+view, body, status)
	for _, secret := range []string{"only-owner", "private-", "context-1", "history-secret", `"tasks":`, `"logs":`, `"docs":`} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatal("连接状态暴露非必要内容")
		}
	}
	var out connectionsView
	if rec.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatal("摘要响应无效")
	}
	return out
}

func TestSettingsWechatIdentityAndTestMessage(t *testing.T) {
	a := testApp(t)
	mock := &mockWechat{inbox: make(chan []weixin.Message, 2), replies: make(chan string, 5)}
	a.wx.client = mock
	t.Cleanup(a.StopWechat)
	assistantRequest(t, a, `{"action":"configure","agent":"日程","welcome":"history-secret","model":"test-model"}`)
	summary := connectionRequest(t, a, "connections", "", "", 200)
	if summary.Wechat.Bound || summary.Wechat.Online || summary.Model != "test-model" || summary.Instance == "" {
		t.Fatal("初始摘要不正确")
	}
	testutil.Request(t, a, "/api/assistant?view=wechat", `{"instance":"other","action":"login","revision":"bad"}`, 409)
	wx := connectionRequest(t, a, "wechat", "login", summary.Wechat.Revision, 200).Wechat
	if wx.QR == "" || wx.Status != "wait" || connectionRequest(t, a, "connections", "", "", 200).Wechat.QR != "" {
		t.Fatal("登录码范围错误")
	}
	connectionRequest(t, a, "wechat", "cancel", summary.Wechat.Revision, 409)
	bound := connectionRequest(t, a, "wechat", "poll", wx.Revision, 200).Wechat
	if !bound.Bound || bound.Online || bound.CanNotify || bound.Status != "connected" {
		t.Fatal("绑定不代表轮询成功")
	}
	connectionRequest(t, a, "wechat", "test", bound.Revision, 400)
	mock.inbox <- []weixin.Message{{From: "other", ID: "a", ContextToken: "wrong"}, {From: "only-owner", ID: "b", Text: "/help", ContextToken: "context-1"}}
	mock.reply(t)
	for until := time.Now().Add(2 * time.Second); a.wechatStatus().MessageState != "ok" && time.Now().Before(until); {
		time.Sleep(time.Millisecond)
	}
	status := connectionRequest(t, a, "wechat", "test", bound.Revision, 200).Wechat
	if !status.Online || !status.CanNotify || status.Notify || status.MessageAt == 0 || status.MessageState != "ok" || mock.reply(t) != "only-owner context-1 "+notify.TestMessage {
		t.Fatal("真实授权或投递状态丢失")
	}
	if !connectionRequest(t, a, "wechat", "notify", bound.Revision, 200).Wechat.Notify {
		t.Fatal("开启提醒失败")
	}
	connectionRequest(t, a, "connections", "disconnect", bound.Revision, 400)
	if v := connectionRequest(t, a, "wechat", "disconnect", bound.Revision, 200).Wechat; v.Bound || v.Online || v.Notify || v.MessageAt != 0 {
		t.Fatal("解绑后会话残留")
	}
	connectionRequest(t, a, "wechat", "test", bound.Revision, 409)
	connectionRequest(t, a, "wechat", "disconnect", bound.Revision, 409)
}
func TestSettingsQQGatewayReadiness(t *testing.T) {
	a := testApp(t)
	t.Cleanup(a.StopQQ)
	seedQQSession(t, a)
	ready := make(chan func(), 1)
	a.qq.receive = func(ctx context.Context, c notify.Config, onReady func(), _ func(notify.QQMessage) error) error {
		ready <- onReady
		<-ctx.Done()
		return ctx.Err()
	}
	if connectionRequest(t, a, "connections", "qq-connect", "", 200).QQ.Online {
		t.Fatal("网关未确认却显示在线")
	}
	select {
	case mark := <-ready:
		mark()
	case <-time.After(2 * time.Second):
		t.Fatal("未收到网关回调")
	}
	if !connectionRequest(t, a, "connections", "", "", 200).QQ.Online {
		t.Fatal("未展示网关确认")
	}
	if connectionRequest(t, a, "connections", "qq-disconnect", "", 200).QQ.Online {
		t.Fatal("已停止仍显示在线")
	}
}
func TestSettingsModelInstance(t *testing.T) {
	first, second := testApp(t), testApp(t)
	old, current := storage.Pref(first.DB, "tasks.instance"), storage.Pref(second.DB, "tasks.instance")
	if old == current || current == "" || old == "" {
		t.Fatal("未建立独立实例")
	}
	save := func(instance string) string {
		return strings.Replace(addProfile, "{", `{"instance":"`+instance+`",`, 1)
	}
	// 两份配置版本均为 0，不能仅依赖 revision。
	modelsHTTP(t, second, save(old), 409)
	if state := modelsState(t, second, ""); state.Revision != 0 || len(state.Models) != 0 {
		t.Fatal("旧实例修改了模型")
	}
	if state := modelsState(t, second, save(current)); state.Revision != 1 || len(state.Models) != 1 {
		t.Fatal("本实例未保存模型")
	}
	if state := modelsState(t, first, addProfile); state.Revision != 1 || len(state.Models) != 1 {
		t.Fatal("旧客户端保存模型不兼容")
	}
}

func TestSettingsModelRecentIssue(t *testing.T) {
	a := testApp(t)
	modelsHTTP(t, a, addProfile, 200)
	modelsHTTP(t, a, addProfile, 409)
	var result struct{ LastError modelIssue }
	if json.Unmarshal([]byte(modelsHTTP(t, a, "", 200)), &result) != nil || result.LastError.Operation != "save" || result.LastError.Status != 409 || result.LastError.At == 0 {
		t.Fatal("模型最近错误没有反映版本冲突")
	}
}

// 模拟平台在第一条测试消息尚未确认时挂起，避免真实网络请求。
type pendingWechat struct {
	mockWechat
	waiting chan struct{}
	finish  chan error
}

func (m *pendingWechat) Send(ctx context.Context, _ weixin.Account, _, _, _ string) error {
	m.waiting <- struct{}{}
	select {
	case err := <-m.finish:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestSettingsWechatSingleFlightAndRecovery(t *testing.T) {
	a := testApp(t)
	mock := &pendingWechat{waiting: make(chan struct{}, 2), finish: make(chan error, 1)}
	a.wx.client = mock
	a.wx.session = wechatSession{Account: weixin.Account{Token: "private-token", UserID: "only-owner"}, Context: "context-1"}
	a.startWechat()
	t.Cleanup(a.StopWechat)
	rev := a.wechatStatus().Revision
	result := make(chan error, 1)
	go func() { result <- a.testWechat(context.Background(), rev) }()
	select {
	case <-mock.waiting:
	case <-time.After(2 * time.Second):
		t.Fatal("未发起测试消息")
	}
	connectionRequest(t, a, "wechat", "test", rev, 400)
	mock.finish <- errors.New("private-error")
	if err := <-result; err == nil || strings.Contains(err.Error(), "private-") {
		t.Fatal("平台失败没有脱敏")
	}
	failed := connectionRequest(t, a, "wechat", "", "", 200).Wechat
	if failed.Error == "" || failed.Notify || len(mock.waiting) != 0 {
		t.Fatal("失败反馈、通知状态或防重错误")
	}
	mock.finish <- nil
	after := connectionRequest(t, a, "wechat", "test", rev, 200).Wechat
	if after.Error != "" || after.Notify || len(mock.waiting) != 1 {
		t.Fatal("恢复投递后仍显示历史错误或重复发送")
	}
}
