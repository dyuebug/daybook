package agent

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type Engine struct {
	Wechat *WechatPolicy
	Identity
	DB     *sql.DB
	Domain Domain
	Model  Model
	Clock  func() time.Time
}

func (e Engine) now() time.Time {
	if e.Clock != nil {
		return e.Clock()
	}
	return time.Now()
}

type Confirmation struct {
	PlanID, ConversationID string
	Version                int
}
type Execution struct {
	PlanID string
	Index  int
}

func (x Execution) requestID() string { return fmt.Sprintf("agent:%s:%d", x.PlanID, x.Index) }

var requestID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,96}$`)

func (e Engine) Handle(ctx context.Context, m Message) (Plan, error) {
	if !e.validChannel() {
		return Plan{}, ErrForbidden
	}
	m.Text = strings.TrimSpace(m.Text)
	if m.Instance != e.Instance {
		return Plan{}, ErrConflict
	}
	if !requestID.MatchString(m.RequestID) || len(m.ModelID) > 128 || utf8.RuneCountInString(m.Text) > 2000 || m.ModelRevision < 0 {
		return Plan{}, ErrInput
	}
	switch m.Action {
	case "send", "edit":
		if m.Text == "" {
			return Plan{}, ErrInput
		}
	case "confirm", "cancel":
		if m.Text != "" || m.ModelID != "" || m.PlanID == "" || m.Version < 1 {
			return Plan{}, ErrInput
		}
	default:
		return Plan{}, ErrInput
	}
	p, fresh, err := e.begin(&m)
	if err != nil || !fresh || p.State == "cancelled" {
		return p, err
	}
	if m.Action == "confirm" {
		err = e.confirm(ctx, &p, Confirmation{m.PlanID, m.ConversationID, m.Version})
	} else {
		err = e.prepare(ctx, &p, m)
	}
	if err != nil {
		if errors.Is(err, ErrUnknown) {
			return Plan{}, ErrUnknown
		}
		p.State = "failed"
		p.Reply = safe(err)
		if errors.Is(err, ErrInput) && m.Action != "confirm" {
			p.State = "waiting_input"
			p.Reply = "请补充参数或给出完整指令，例如「新建任务 买牛奶」或「饮水 300」"
		}
	}
	if err = e.save(p); err != nil {
		return Plan{}, ErrUnknown
	}
	return p, nil
}
func safe(err error) string {
	for _, kind := range []error{ErrInput, ErrForbidden, ErrConflict, ErrUnknown, errModel} {
		if errors.Is(err, kind) {
			return kind.Error()
		}
	}
	if errors.Is(err, context.Canceled) {
		return "已停止处理"
	}
	return "服务暂不可用，请核对业务状态"
}
func (e Engine) prepare(ctx context.Context, p *Plan, m Message) error {
	if control(m.Text) && (e.Wechat == nil || len(e.Wechat.Steps) == 0) {
		p.State = "waiting_input"
		p.Reply = "请在对应的计划卡片上确认或取消。撤销已完成的任务请输入「撤销任务 编号」"
		return nil
	}
	intent, err := e.plan(ctx, m)
	if err != nil {
		return err
	}
	write := false
	p.Steps = intent.Steps
	for i, s := range p.Steps {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		t, ok := e.allowed(s)
		if !ok || s.Tool == "finance.confirm" {
			return ErrForbidden
		}
		if e.Channel == "wechat" && s.Tool == "calendar.remind" {
			if i == 0 || p.Steps[i-1].Tool != "calendar.create" {
				return ErrInput
			}
			s.Args.OriginRequest = Execution{p.ID, i - 1}.requestID()
		}
		prepared, err := e.Domain.Prepare(ctx, s)
		if err != nil {
			var choices *ChoicesError
			if e.Channel == "wechat" && len(p.Steps) == 1 && errors.As(err, &choices) && len(choices.Options) > 0 {
				p.Choices = choices.Options
				p.State, p.Reply = "waiting_input", err.Error()
				return nil
			}
			return err
		}
		if e.Wechat != nil {
			if _, allowed := e.allowed(prepared); !allowed {
				return ErrForbidden
			}
		}
		if s.Tool == "finance.preview" {
			prepared.Tool = "finance.confirm"
		} else if prepared.Tool != s.Tool {
			return ErrForbidden
		}
		write = write || t.Confirmation
		p.Steps[i] = prepared
	}
	if write {
		if repeatedTarget(p.Steps) {
			p.State = "waiting_input"
			p.Reply = "同一个任务或习惯包含多次修改，请分开发送并逐次核对。"
			return nil
		}
		if e.canAuto(*p, m) {
			return e.run(ctx, p, true)
		}
		p.State = "waiting_confirmation"
		p.Reply = "请核对所有步骤。确认后依次执行，已完成的步骤不会自动回滚。"
		return nil
	}
	return e.run(ctx, p, false)
}

// 同一条 records 记录连续写入会使第二步的预览版本必然失效，先拦截再执行。
func repeatedTarget(steps []PlanStep) bool {
	seen := map[int64]bool{}
	for _, s := range steps {
		if s.Args.ID == 0 || s.Args.Version == 0 {
			continue
		}
		if seen[s.Args.ID] {
			return true
		}
		seen[s.Args.ID] = true
	}
	return false
}

func (e Engine) confirm(ctx context.Context, p *Plan, c Confirmation) error {
	if c.PlanID != p.ID || c.ConversationID != p.ConversationID || p.Version != c.Version+1 || len(p.Steps) == 0 || repeatedTarget(p.Steps) {
		return ErrConflict
	}
	if !e.validSelection(p.Steps) {
		return ErrInput
	}
	for i, s := range p.Steps {
		if e.skip(i) {
			continue
		}
		if _, ok := e.allowed(s); !ok || s.Tool == "finance.preview" {
			return ErrForbidden
		}
		fresh, err := e.Domain.Prepare(ctx, s)
		if err != nil {
			return err
		}
		if fresh != s {
			return ErrConflict
		}
	}
	return e.run(ctx, p, true)
}
func (e Engine) run(ctx context.Context, p *Plan, confirmed bool) error {
	p.State = "executing"
	completed := false
	for i, s := range p.Steps {
		if i > 0 {
			if err := e.save(*p); err != nil {
				return ErrUnknown
			}
		}
		if e.skip(i) {
			p.Receipts = append(p.Receipts, Receipt{s.Tool, "skipped", "按选择跳过"})
			continue
		}
		t, ok := e.allowed(s)
		err := e.authorized(e.DB)
		if !ok || t.Confirmation && !confirmed {
			err = ErrForbidden
		}
		if err == nil {
			err = ctx.Err()
		}
		if err == nil && !e.now().Before(p.ExpiresAt) {
			err = ErrConflict
		}
		var result string
		if err == nil {
			result, err = e.Domain.Execute(ctx, s, Execution{p.ID, i}.requestID())
		}
		if err != nil {
			state := "failed"
			if errors.Is(err, ErrUnknown) {
				state = "unknown"
			}
			p.State = state
			p.Reply = safe(err)
			if completed && state == "failed" {
				p.State = "partial"
				p.Reply = "部分步骤已完成，后续已停止。请先核对回执。"
			}
			p.Receipts = append(p.Receipts, Receipt{s.Tool, state, safe(err)})
			return nil
		}
		if r := []rune(result); len(r) > t.Limit {
			result = string(r[:t.Limit-1]) + "…"
		}
		p.Receipts = append(p.Receipts, Receipt{s.Tool, "succeeded", result})
		completed = true
	}
	p.State = "succeeded"
	p.Reply = "已完成，详见回执"
	return nil
}
