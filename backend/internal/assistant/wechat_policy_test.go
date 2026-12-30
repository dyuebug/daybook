package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
	"daybook/backend/internal/weixin"
)

// 保留旧版针对命令写入与存档故障的断言，生产入口只注入中枢。
func useLegacyTestHandler(a *Service) {
	a.WechatHandle = func(ctx context.Context, in WechatInput) (WechatResult, error) {
		if !in.Valid() || !in.Grants["task"] {
			return WechatResult{}, errors.New("未授权")
		}
		reply, err := a.run(ctx, input{Action: "chat", Text: in.Text, RequestID: in.RequestID, scope: in.Subject}, "wechat", false)
		if err != nil {
			return WechatResult{}, err
		}
		return WechatResult{Reply: reply, State: "succeeded"}, nil
	}
}

func authorizeTestWechat(t *testing.T, a *Service) {
	t.Helper()
	p := defaultWechatPolicy()
	p.Enabled, p.Mask, p.Mode = true, false, "convenient"
	p.Grants["task"], p.Grants["attachment"] = true, true
	setTestPolicy(t, a, a.wechatStatus().Revision, p, 200)
}

func setTestPolicy(t *testing.T, a *Service, revision string, p wechatPolicy, status int) wechatView {
	t.Helper()
	body, err := json.Marshal(map[string]any{"instance": storage.Pref(a.DB, "tasks.instance"), "action": "policy", "revision": revision, "policy": p})
	if err != nil {
		t.Fatal(err)
	}
	w := testutil.Request(t, a, "/api/assistant?view=wechat", string(body), status)
	var v connectionsView
	if status == 200 && json.Unmarshal(w.Body.Bytes(), &v) != nil {
		t.Fatal("未返回微信策略")
	}
	return v.Wechat
}

type failingWechat struct{ mockWechat }

func TestWechatRevokeWhileProcessing(t *testing.T) {
	a := testApp(t)
	m := &mockWechat{inbox: make(chan []weixin.Message), replies: make(chan string, 4)}
	started := make(chan struct{})
	done := make(chan bool, 1)
	a.WechatHandle = func(ctx context.Context, in WechatInput) (WechatResult, error) {
		close(started)
		<-ctx.Done()
		done <- in.Valid()
		return WechatResult{State: "failed", Reply: "旧世代回复"}, ctx.Err()
	}
	bindTestWechat(t, a, m)
	authorizeTestWechat(t, a)
	m.inbox <- []weixin.Message{{From: "only-owner", ID: "e", Text: "添加任务"}}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("未接收")
	}
	v := connectionRequest(t, a, "wechat", "revoke", a.wechatStatus().Revision, 200).Wechat
	select {
	case valid := <-done:
		if valid || v.MessageState == "running" {
			t.Fatal("旧处理器未被撤销")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("撤销后未停止处理")
	}
	a.StopWechat()
	tasks, err := a.tasks()
	if err != nil || len(tasks) != 0 || len(m.replies) != 0 {
		t.Fatal("撤销后出现任务或旧回复")
	}
	if len(v.History) != 1 || v.History[0].State != "unknown" || v.History[0].Error == "" {
		t.Fatal("撤权打断处理后未提示核对业务结果")
	}
}

func TestWechatInterruptedDeliveryAfterRestart(t *testing.T) {
	for name, want := range map[string]int{"beforeWrite": 0, "afterWrite": 1} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "wechat.db")
			m := &mockWechat{inbox: make(chan []weixin.Message, 1), replies: make(chan string, 4)}
			open := func() *Service {
				t.Helper()
				db, err := storage.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				a := &Service{DB: db}
				a.wx.client = m
				t.Cleanup(func() {
					a.StopWechat()
					if err := db.Close(); err != nil {
						t.Error(err)
					}
				})
				return a
			}
			a := open()
			started := make(chan error, 1)
			a.WechatHandle = func(ctx context.Context, in WechatInput) (WechatResult, error) {
				var err error
				if want == 1 {
					err = records.Save(a.DB, &records.Record{Kind: "task", Title: in.Text, Date: time.Now().Format(time.DateOnly)})
				}
				started <- err
				<-ctx.Done()
				return WechatResult{}, ctx.Err()
			}
			bindTestWechat(t, a, m)
			authorizeTestWechat(t, a)
			msg := weixin.Message{From: "only-owner", ID: "interrupted", Text: "合成任务"}
			m.inbox <- []weixin.Message{msg}
			select {
			case err := <-started:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("未开始处理")
			}
			during := a.wechatStatus()
			a.StopWechat()
			if err := a.DB.Close(); err != nil {
				t.Fatal(err)
			}
			b := open()
			calls := 0
			b.WechatHandle = func(context.Context, WechatInput) (WechatResult, error) {
				calls++
				return WechatResult{State: "succeeded", Reply: "重复执行"}, nil
			}
			b.RestoreWechat()
			v := b.wechatStatus()
			for _, action := range []string{"", "end-session", "revoke"} {
				if action != "" {
					v = connectionRequest(t, b, "wechat", action, v.Revision, 200).Wechat
				}
				b.wx.Lock()
				run, account := b.wx.running, b.wx.session.Account
				b.wx.Unlock()
				if err := b.consumeWechat(run, m, account, []weixin.Message{msg}, "", ""); err != nil {
					t.Fatal(err)
				}
				tasks, err := b.tasks()
				if err != nil || len(tasks) != want || calls != 0 || len(m.replies) != 0 {
					t.Fatalf("%q 重投后任务 %d，重入 %d，回复 %d，%v", action, len(tasks), calls, len(m.replies), err)
				}
				if len(v.History) != 1 || v.History[0].State != "unknown" || v.History[0].Error == "" {
					t.Errorf("%q 缺少中断后的结果核对提示", action)
				}
			}
			if len(during.History) != 1 || during.History[0].State != "processing" || during.History[0].Error != "" {
				t.Fatal("未正确显示处理中的记录")
			}
		})
	}
}

func (m *failingWechat) Send(context.Context, weixin.Account, string, string, string) error {
	return errors.New("synthetic-private-error")
}

func TestWechatDurableDeliveryAndRevocation(t *testing.T) {
	a := testApp(t)
	m := &mockWechat{inbox: make(chan []weixin.Message), replies: make(chan string, 12)}
	var calls []WechatInput
	a.WechatHandle = func(ctx context.Context, in WechatInput) (WechatResult, error) {
		if !in.Valid() || !in.Grants["task"] || in.Subject == "" || in.Subject == "local" || len(in.RequestID) != 64 {
			return WechatResult{}, errors.New("授权错误")
		}
		calls = append(calls, in)
		err := records.Save(a.DB, &records.Record{Kind: "task", Title: in.Text, Date: time.Now().Format(time.DateOnly)})
		return WechatResult{Reply: "已保存", State: "succeeded", PlanID: "sample"}, err
	}
	bindTestWechat(t, a, m)
	count := func(want int) {
		t.Helper()
		tasks, err := a.tasks()
		if err != nil || len(tasks) != want || len(calls) != want {
			t.Fatalf("任务 %d 次，处理器 %d 次，预期 %d 次，%v", len(tasks), len(calls), want, err)
		}
	}
	deliver := func(client wechatClient, ms ...weixin.Message) {
		t.Helper()
		a.wx.Lock()
		run, account := a.wx.running, a.wx.session.Account
		a.wx.Unlock()
		if err := a.consumeWechat(run, client, account, ms, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	v := a.wechatStatus()
	if !v.Bound || v.Policy.Enabled || !v.Policy.Mask || v.Identity == "" || strings.Contains(v.Identity, "owner") {
		t.Fatal("扫码后权限或身份错误")
	}
	msg := weixin.Message{From: "only-owner", ID: "disabled", Text: "测试任务", ContextToken: "synthetic-context"}
	deliver(m, msg)
	count(0)
	p := defaultWechatPolicy()
	p.Enabled, p.Grants["task"] = true, true
	bad := p
	bad.SessionMinutes = 0
	setTestPolicy(t, a, v.Revision, bad, 400)
	granted := setTestPolicy(t, a, v.Revision, p, 200)
	setTestPolicy(t, a, v.Revision, p, 409)
	if granted.Revision == v.Revision || !granted.Policy.Enabled {
		t.Fatal("授权未切换世代")
	}
	deliver(m, msg, weixin.Message{From: "not-bound", ID: "a", Text: "测试任务"}, weixin.Message{From: msg.From, Text: "无编号"})
	count(0)
	msg.ID = "a"
	deliver(&failingWechat{}, msg, msg, msg)
	count(1)
	v = connectionRequest(t, a, "wechat", "", "", 200).Wechat
	if v.MessageState != "failed" || len(v.History) != 2 || v.History[0].State != "succeeded" || v.History[0].Error == "" || strings.Contains(v.History[0].Error, "synthetic") {
		t.Fatal("业务成功但发送失败未单独记录")
	}
	a.StopWechat()
	if calls[0].Valid() {
		t.Fatal("停止后旧会话仍有效")
	}
	a.RestoreWechat()
	deliver(m, msg)
	count(1)
	msg.ID = "b"
	deliver(m, msg)
	count(2)
	if calls[0].RequestID == calls[1].RequestID || calls[0].Subject != calls[1].Subject {
		t.Fatal("同文异号或重启后身份错误")
	}
	v = connectionRequest(t, a, "wechat", "end-session", a.wechatStatus().Revision, 200).Wechat
	if calls[1].Valid() || !v.Policy.Enabled {
		t.Fatal("结束会话未正确作废原授权主体")
	}
	deliver(m, msg)
	count(2)
	msg.ID = "c"
	deliver(m, msg)
	count(3)
	if calls[2].Subject == calls[1].Subject {
		t.Fatal("新会话继承旧计划")
	}
	v = connectionRequest(t, a, "wechat", "notify", v.Revision, 200).Wechat
	v = connectionRequest(t, a, "wechat", "revoke", v.Revision, 200).Wechat
	if calls[2].Valid() || v.Notify || v.Policy.Enabled || v.Policy.Grants["task"] {
		t.Fatal("撤销未生效")
	}
	msg.ID = "d"
	deliver(m, msg)
	count(3)
}

func TestWechatPolicyBoundaries(t *testing.T) {
	p := defaultWechatPolicy()
	p.Quiet = true
	for hour, want := range map[int]bool{21: false, 22: true, 23: true, 0: true, 6: true, 7: false} {
		if p.quietAt(time.Date(2026, 12, 30, hour, 0, 0, 0, time.Local)) != want {
			t.Fatalf("跨日免打扰边界 %d", hour)
		}
	}
	p.Grants["admin"] = true
	if p.valid() {
		t.Fatal("接受未声明业务权限")
	}
	now := time.Now()
	session := wechatSession{Policy: defaultWechatPolicy(), History: []wechatLog{
		{At: now.Unix(), State: "succeeded", PlanID: "a"},
		{At: now.Unix(), State: "waiting_confirmation", PlanID: "a", ExpiresAt: now.Unix() + 60},
		{At: now.Unix(), State: "waiting_confirmation", PlanID: "b", ExpiresAt: now.Unix() + 60},
		{At: now.Unix(), State: "waiting_input", PlanID: "c", ExpiresAt: now.Unix() - 1},
		{At: now.AddDate(0, 0, -8).Unix(), State: "failed"},
	}}
	v := wechatView{}
	session.fillPolicyView(&v, now)
	if len(v.History) != 4 || len(v.Pending) != 1 || v.Pending[0].PlanID != "b" || v.History[3].State != "expired" {
		t.Fatal("历史保留、待确认或过期状态错误")
	}
}

func TestWechatReminderPrivacyAndQuiet(t *testing.T) {
	a := testApp(t)
	m := &mockWechat{inbox: make(chan []weixin.Message), replies: make(chan string, 4)}
	bindTestWechat(t, a, m)
	a.wx.Lock()
	s := a.wx.session
	s.Context = "context"
	s.ReminderID = "target"
	a.wx.session = s
	a.wx.Unlock()
	p := defaultWechatPolicy()
	p.Quiet = true
	p.QuietStart, p.QuietEnd = time.Now().Add(-time.Hour).Format("15:04"), time.Now().Add(time.Hour).Format("15:04")
	v := setTestPolicy(t, a, a.wechatStatus().Revision, p, 200)
	send := func() error {
		return a.SendReminder(t.Context(), "wechat", notify.Config{Target: "target"}, "synthetic-secret")
	}
	if send() == nil || len(m.replies) != 0 {
		t.Fatal("免打扰仍投递")
	}
	p.Quiet = false
	setTestPolicy(t, a, v.Revision, p, 200)
	if send() != nil || strings.Contains(m.reply(t), "synthetic-secret") {
		t.Fatal("提醒脱敏失败")
	}
}

func TestWechatLegacyReminderMatchesMask(t *testing.T) {
	a := testApp(t)
	m := &mockWechat{inbox: make(chan []weixin.Message), replies: make(chan string, 2)}
	a.wx.client = m
	t.Cleanup(a.StopWechat)
	// 旧版绑定没有业务策略，仍可接收主动提醒。
	s := wechatSession{
		Account: weixin.Account{Token: "synthetic", UserID: "test", BotID: "test-bot"},
		Context: "context", ReminderID: "target",
	}
	if err := a.saveWechat(s, true); err != nil {
		t.Fatal(err)
	}
	a.RestoreWechat()
	v := connectionRequest(t, a, "wechat", "", "", 200).Wechat
	if !v.Notify || !v.Policy.Mask || v.Policy.Enabled {
		t.Fatal("旧版绑定未保留通知或默认策略错误")
	}
	if err := a.SendReminder(t.Context(), "wechat", notify.Config{Target: s.ReminderID}, "synthetic-title"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(m.reply(t), "synthetic-title") {
		t.Fatal("设置显示脱敏，但恢复后的旧会话实际投递了提醒原文")
	}
}

func TestWechatSettingsShowPlannerModel(t *testing.T) {
	a, _, alt := routedModels(t)
	modelsHTTP(t, a, `{"action":"routes","revision":3,"instance":"`+storage.Pref(a.DB, "tasks.instance")+`","routes":{"agent":{"modelId":"`+alt+`"}}}`, 200)
	var sent struct{ Model string }
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Fatal(err)
		}
		return routeMock(200, `{"done":true,"message":{"content":"{}"}}`)
	})
	if _, err := a.PlanAgent(t.Context(), "", "模拟指令", 4); err != nil {
		t.Fatal(err)
	}
	if sent.Model != "other" || connectionRequest(t, a, "wechat", "", "", 200).Model != sent.Model {
		t.Fatal("微信设置展示的模型与实际指令请求使用的模型不一致")
	}
	if connectionRequest(t, a, "connections", "", "", 200).Model != "qwen" {
		t.Fatal("其他渠道摘要不应受微信指令模型影响")
	}
}
