package assistant

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestNotificationsWechatSnapshot(t *testing.T) {
	var a Service
	now := time.Unix(1800000000, 0)
	w := &a.wx
	w.running = context.Background()
	w.session.Account.UserID = "PRIVATE-identity"
	w.session.Account.Token = "PRIVATE-token"
	w.session.Instance = "test-instance"
	w.session.Policy = defaultWechatPolicy()
	w.session.History = []wechatLog{
		{At: now.Unix(), State: "succeeded", PlanID: "PRIVATE-plan", Error: "微信回复投递失败，请核对业务记录"},
		{At: now.Unix(), State: "succeeded"},
		{At: now.Unix(), State: "succeeded"},
		{At: now.Unix() - 1, State: "waiting_confirmation", PlanID: "PRIVATE-plan", ExpiresAt: now.Unix() + 10},
		{At: now.Unix() - 2, State: "waiting_input", PlanID: "PRIVATE-pending", ExpiresAt: now.Unix() - 1},
		{At: now.AddDate(0, 0, -10).Unix(), State: "succeeded"},
	}
	if len(a.WechatNotices("other", now)) != 0 {
		t.Fatal("实例隔离失败")
	}
	got := a.WechatNotices(w.session.Instance, now)
	if len(got) != 4 || !got[0].ReplyFailed || got[0].State != "succeeded" || got[1].Key == got[2].Key || got[3].State != "expired" || strings.Contains(fmt.Sprint(got), "PRIVATE") {
		t.Fatal("快照合并、过期或脱敏失败")
	}
	if len(w.session.History) != 6 || w.session.History[4].State != "waiting_input" {
		t.Fatal("读取不应变更会话")
	}
	w.running = nil
	if len(a.WechatNotices(w.session.Instance, now)) != 0 {
		t.Fatal("未连接时显示了历史")
	}
}
