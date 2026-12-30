package assistant

import (
	"daybook/backend/internal/weixin"
	"strings"
	"testing"
	"time"
)

func TestAutomationWechatAuthorization(t *testing.T) {
	a := testApp(t)
	m := &mockWechat{replies: make(chan string, 5)}
	p := defaultWechatPolicy()
	p.Enabled = true
	p.Grants["reminder"], p.Grants["drink"] = true, true
	w := &a.wx
	w.client, w.running = m, t.Context()
	w.session = wechatSession{Subject: "old", Instance: "instance", Account: weixin.Account{UserID: "recipient", Token: "mock"}, Context: "chat", ReminderID: "channel", Policy: p}
	grants := []string{"drink"}
	binding := a.AutomationBinding("instance", grants)
	if binding == "" || a.AutomationBinding("wrong", grants) != "" || a.AutomationBinding("instance", []string{"finance"}) != "" {
		t.Fatal("授权范围不符")
	}
	check := func(want string) {
		t.Helper()
		now := time.Date(2026, 6, 21, 23, 1, 0, 0, time.Local)
		_, offset := now.Zone()
		got, problem := a.SendAutomation(t.Context(), "instance", binding, grants, now.In(time.FixedZone("规则时区", offset-12*3600)), "secret")
		if got != want || strings.Contains(problem, "synthetic") {
			t.Fatal(got, problem)
		}
	}
	check("sent")
	if strings.Contains(m.reply(t), "secret") {
		t.Fatal("未脱敏")
	}
	w.session.Policy.Quiet = true
	check("cancelled")
	w.session.Policy.Quiet = false
	w.session.Policy.Grants["reminder"] = false
	check("cancelled")
	w.session.Policy.Grants["reminder"] = true
	w.session.Subject = "new"
	check("cancelled")
	w.session.Subject = "old"
	w.session.ReminderID = "new"
	check("cancelled")
	if len(m.replies) != 0 {
		t.Fatal("撤权后仍发送")
	}
	w.session.ReminderID = "channel"
	w.client = &failingWechat{}
	check("unknown")
}
