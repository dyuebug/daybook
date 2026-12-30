package assistant

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"daybook/backend/internal/webapi"
)

// 规则只持有本机授权代次摘要。重绑、撤权或停用提醒后必须再次确认。
func (w *wechatRuntime) automationBinding(instance string, grants []string) string {
	s := w.session
	if w.running == nil || w.running.Err() != nil || s.Account.UserID == "" || s.Account.Token == "" || s.Context == "" || s.ReminderID == "" ||
		!webapi.Match(instance, s.Instance) || s.Subject == "" || !s.Policy.Enabled || !s.Policy.Grants["reminder"] {
		return ""
	}
	for _, grant := range grants {
		if !s.Policy.Grants[grant] {
			return ""
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s.Subject+"\x00"+s.ReminderID)))
}

func (a *Service) AutomationBinding(instance string, grants []string) string {
	a.wx.Lock()
	defer a.wx.Unlock()
	return a.wx.automationBinding(instance, grants)
}

// 进入 Send 后无法证明未投递，任何错误均归为 unknown，禁止自动重放。
func (a *Service) SendAutomation(ctx context.Context, instance, binding string, grants []string, now time.Time, text string) (string, string) {
	w := &a.wx
	w.Lock()
	current := w.automationBinding(instance, grants)
	s, business, client := w.session, w.business, w.transport()
	if business == nil {
		business = w.running
	}
	w.Unlock()
	if !webapi.Match(binding, current) {
		return "cancelled", "微信授权已变化，请重新确认"
	}
	// 微信策略始终按服务本机时间判定，不能让规则自选时区改变原有免打扰窗口。
	if s.Policy.quietAt(now.In(time.Local)) {
		return "cancelled", "微信免打扰时段"
	}
	if s.Policy.Mask {
		text = "日序有一条提醒，请打开应用查看。"
	}
	send, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(business, cancel)
	defer stop()
	if send.Err() != nil || business.Err() != nil {
		return "cancelled", "发送已取消"
	}
	if err := client.Send(send, s.Account, s.Account.UserID, s.Context, text); err != nil {
		return "unknown", "微信结果未知，请核对，未自动重发"
	}
	return "sent", ""
}
