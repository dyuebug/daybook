package agent

import (
	"context"
	"strings"
	"time"
)

// 仅由已验证的微信接收端构造，不从 HTTP 或模型解码。
type WechatPolicy struct {
	Valid    func() bool
	Grants   map[string]bool
	Mode     string
	TTL      time.Duration
	Steps    []PlanStep
	Selected map[int]bool
}

func (e Engine) identityAllowed() bool {
	if e.Channel == "web" {
		return e.Subject == "local" && e.Wechat == nil
	}
	return e.Channel == "wechat" && e.Subject != "" && !strings.Contains(e.Subject, "/") && e.Subject != "local" && e.Wechat != nil && e.Wechat.Valid != nil && e.Wechat.TTL > 0
}
func (e Engine) validChannel() bool {
	return e.identityAllowed() && (e.Wechat == nil || e.Wechat.Valid())
}

var wechatTools = map[string]string{
	"task.create": "task", "task.list": "task", "task.update": "task", "task.complete": "task", "task.undo": "task",
	"calendar.query": "calendar", "calendar.create": "calendar", "calendar.remind": "calendar",
	"finance.preview": "finance", "finance.confirm": "finance", "finance.undo": "finance",
	"health.drink": "drink", "health.undo": "drink", "health.weight": "health",
	"habit.check": "habit", "focus.start": "focus", "note.create": "note", "countdown.query": "countdown",
	"project.query": "project", "goal.query": "goal", "tag.query": "tag", "inbox.query": "inbox", "inbox.create": "inbox",
}

func (e Engine) allowed(s PlanStep) (Tool, bool) {
	if !e.validChannel() {
		return Tool{}, false
	}
	t, ok := lookup(s.Tool)
	if e.Wechat == nil {
		return t, ok && t.Identity == e.Subject
	}
	grant, exists := wechatTools[s.Tool]
	if (s.Tool == "task.undo" || s.Tool == "health.undo" || s.Tool == "finance.undo") && s.Args.OriginRequest == "" {
		return Tool{}, false
	}
	if !exists || !e.Wechat.Grants[grant] {
		return Tool{}, false
	}
	affectsReminder := (s.Tool == "task.update" || s.Tool == "task.undo") && s.Args.Kind == "reminder"
	if (affectsReminder || s.Tool == "calendar.remind" || s.Tool == "task.create" && s.Args.Time != "") && !e.Wechat.Grants["reminder"] {
		return Tool{}, false
	}
	if !ok {
		risk := "write"
		if strings.HasSuffix(s.Tool, ".query") {
			risk = "read"
		}
		fields := ""
		if s.Tool == "inbox.create" {
			fields = "title body"
		}
		t = tool(s.Tool, fields, risk)
	}
	t.Identity, t.Permission = "wechat", grant
	return t, true
}
func (e Engine) plan(ctx context.Context, m Message) (Intent, error) {
	if e.Wechat != nil {
		if n := len(e.Wechat.Steps); n > 0 && n <= 5 && m.ModelID == "local" {
			return Intent{Steps: append([]PlanStep(nil), e.Wechat.Steps...)}, nil
		}
		if m.ModelID == "local" || !e.Wechat.Grants["model"] || !e.validChannel() {
			return Intent{}, ErrInput
		}
	}
	return e.interpret(ctx, m)
}
func (e Engine) canAuto(p Plan, m Message) bool {
	if e.Wechat == nil || len(p.Steps) != 1 || m.Action != "send" || m.ModelID != "local" || len(e.Wechat.Steps) != 1 {
		return false
	}
	s := p.Steps[0]
	switch s.Tool {
	case "health.drink", "note.create":
		return e.Wechat.Mode == "balanced" || e.Wechat.Mode == "convenient"
	case "health.weight", "habit.check", "focus.start", "task.create":
		return e.Wechat.Mode == "convenient" && (s.Tool != "task.create" || s.Args.Time == "")
	}
	return false
}
func (e Engine) skip(i int) bool {
	return e.Wechat != nil && e.Wechat.Selected != nil && !e.Wechat.Selected[i]
}
func (e Engine) validSelection(steps []PlanStep) bool {
	if e.Wechat == nil || e.Wechat.Selected == nil {
		return true
	}
	for i, yes := range e.Wechat.Selected {
		if !yes || i < 0 || i >= len(steps) || steps[i].Tool == "calendar.remind" && (i == 0 || e.skip(i-1)) {
			return false
		}
	}
	return len(e.Wechat.Selected) > 0
}
func (x Execution) RequestID() string { return x.requestID() }

// 只清理微信正文和回执。传输层的消息去重摘要独立保存，不因正文过期重新执行。
func (e Engine) PruneWechat(days int) error {
	if e.Channel != "wechat" || !e.validChannel() || days < 1 || days > 90 {
		return ErrForbidden
	}
	tx, err := e.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = e.authorized(tx); err != nil {
		return err
	}
	cutoff := e.now().AddDate(0, 0, -days).Unix()
	_, err = tx.Exec(`DELETE FROM assistant_actions WHERE scope GLOB 'wechat/*' AND plan IN
 (SELECT plan FROM assistant_actions WHERE scope GLOB 'wechat/*' GROUP BY plan HAVING max(created)<?)`, cutoff)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`DELETE FROM assistant_plans WHERE scope GLOB 'wechat/*' AND id NOT IN
 (SELECT plan FROM assistant_actions WHERE scope GLOB 'wechat/*')`)
	if err != nil {
		return err
	}
	return tx.Commit()
}
