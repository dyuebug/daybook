package assistant

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

// 授权主体由本机在策略保存时签发。业务层不能从消息正文获取身份。
type WechatInput struct {
	Subject, Instance, RequestID, Text, Mode string
	Grants                                   map[string]bool
	Mask                                     bool
	SessionMinutes, RetentionDays            int
	Valid                                    func() bool
}

type WechatResult struct {
	Reply, State, PlanID string
	ExpiresAt            int64
}

type wechatPolicy struct {
	Enabled        bool            `json:"enabled"`
	Mode           string          `json:"mode"`
	Grants         map[string]bool `json:"grants"`
	Mask           bool            `json:"mask"`
	SessionMinutes int             `json:"sessionMinutes"`
	RetentionDays  int             `json:"retentionDays"`
	Quiet          bool            `json:"quiet"`
	QuietStart     string          `json:"quietStart"`
	QuietEnd       string          `json:"quietEnd"`
}

type wechatLog struct {
	At        int64  `json:"at"`
	State     string `json:"state"`
	PlanID    string `json:"planId,omitempty"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
	Error     string `json:"error,omitempty"`
}

var (
	errWechatDuplicate = errors.New("重复微信消息")
	errWechatPolicy    = errors.New("请核对微信授权、执行策略、会话时长和免打扰时间")
)

func defaultWechatPolicy() wechatPolicy {
	return wechatPolicy{Mode: "cautious", Mask: true, SessionMinutes: 30, RetentionDays: 7, QuietStart: "22:00", QuietEnd: "07:00",
		Grants: map[string]bool{
			"drink": false, "health": false, "habit": false, "task": false, "note": false, "finance": false,
			"calendar": false, "focus": false, "countdown": false, "reminder": false, "model": false, "attachment": false,
			"project": false, "goal": false, "tag": false, "inbox": false,
		}}
}

func (p wechatPolicy) valid() bool {
	if p.Mode != "cautious" && p.Mode != "balanced" && p.Mode != "convenient" ||
		p.SessionMinutes < 5 || p.SessionMinutes > 1440 || p.RetentionDays < 1 || p.RetentionDays > 90 ||
		p.Quiet && p.QuietStart == p.QuietEnd {
		return false
	}
	for _, v := range []string{p.QuietStart, p.QuietEnd} {
		if _, err := time.Parse("15:04", v); err != nil || len(v) != 5 {
			return false
		}
	}
	allowed := defaultWechatPolicy().Grants
	for grant := range p.Grants {
		if _, ok := allowed[grant]; !ok {
			return false
		}
	}
	return p.Grants != nil
}

func (p wechatPolicy) quietAt(now time.Time) bool {
	if !p.Quiet {
		return false
	}
	h := now.Format("15:04")
	if p.QuietStart > p.QuietEnd {
		return h >= p.QuietStart || h < p.QuietEnd
	}
	return h >= p.QuietStart && h < p.QuietEnd
}

func (a *Service) updateWechatPolicy(instance, revision, action string, p wechatPolicy) error {
	w := &a.wx
	w.Lock()
	defer w.Unlock()
	s := w.session
	if w.running == nil || s.Account.UserID == "" || s.Account.Token == "" || revision != w.revision ||
		!webapi.Match(instance, storage.Pref(a.DB, "tasks.instance")) {
		return errSessionChanged
	}
	switch action {
	case "revoke":
		p = defaultWechatPolicy()
		s.ReminderID = ""
	case "end-session":
		if s.Instance != instance || !s.Policy.Enabled {
			return errSessionChanged
		}
		p = s.Policy
	case "policy":
	default:
		return errWechatPolicy
	}
	if !p.valid() {
		return errWechatPolicy
	}
	p.Grants = maps.Clone(p.Grants)
	s.Instance, s.Subject, s.Policy = instance, rand.Text(), p
	s.prune(time.Now())
	for i := range s.History {
		if s.History[i].pending() {
			s.History[i].State = "cancelled"
		}
	}
	if err := a.saveWechat(s, action == "revoke"); err != nil {
		return err
	}
	if w.cancelBusiness != nil {
		w.cancelBusiness()
	}
	if w.messageState == "running" {
		w.messageFailed = true
		w.messageState = "failed"
		w.problem = "处理期间微信授权已变化，请核对业务记录"
		a.Messages.Finish(time.Now(), context.Canceled)
	}
	w.business, w.cancelBusiness = context.WithCancel(w.running)
	w.revision = rand.Text()
	return nil
}

func (l wechatLog) pending() bool {
	return l.State == "waiting_confirmation" || l.State == "waiting_input"
}

func (s *wechatSession) prune(now time.Time) {
	days := s.Policy.RetentionDays
	if days < 1 {
		days = 7
	}
	cutoff := now.AddDate(0, 0, -days).Unix()
	items := make([]wechatLog, 0, len(s.History))
	for _, item := range s.History {
		if item.At < cutoff {
			continue
		}
		if item.pending() && item.ExpiresAt <= now.Unix() {
			item.State = "expired"
		}
		items = append(items, item)
		if len(items) == 100 {
			break
		}
	}
	s.History = items
}

func (s wechatSession) fillPolicyView(view *wechatView, now time.Time) {
	view.Policy = s.Policy
	if !view.Policy.valid() {
		view.Policy = defaultWechatPolicy()
	}
	if s.Account.UserID != "" {
		h := sha256.Sum256([]byte(s.Account.UserID))
		view.Identity = fmt.Sprintf("微信 · %x", h[:4])
	}
	s.prune(now)
	view.History = s.History
	view.Pending = []wechatLog{}
	seen := map[string]bool{}
	for _, item := range s.History {
		if item.PlanID == "" || seen[item.PlanID] {
			continue
		}
		seen[item.PlanID] = true
		if item.pending() {
			view.Pending = append(view.Pending, item)
		}
	}
}
