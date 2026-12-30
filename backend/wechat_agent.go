package backend

import (
	"context"
	"database/sql"
	"daybook/backend/internal/agent"
	"daybook/backend/internal/assistant"
	"daybook/backend/internal/calendar"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

type wxDomain struct {
	app *App
	now time.Time
}

func (d wxDomain) Prepare(ctx context.Context, s agent.PlanStep) (agent.PlanStep, error) {
	return d.app.prepareWechat(ctx, s, d.now)
}
func (d wxDomain) Execute(ctx context.Context, s agent.PlanStep, key string) (string, error) {
	return d.app.executeWechat(ctx, s, key)
}
func (a *App) wxDates(now time.Time) (wxDates, error) {
	tx, err := a.db.Begin()
	if err != nil {
		return wxDates{}, err
	}
	defer tx.Rollback()
	task, err := tasks.Location(tx)
	if err != nil {
		return wxDates{}, err
	}
	pref, err := calendar.GetPreferences(tx)
	if err != nil {
		return wxDates{}, err
	}
	zone, err := calendar.Zone(pref.Timezone)
	if err != nil {
		return wxDates{}, err
	}
	return wxDates{now.In(task), now.In(zone)}, nil
}

func wxFeedback(state, reply string) (assistant.WechatResult, error) {
	return assistant.WechatResult{Reply: reply, State: state}, nil
}
func (a *App) handleWechat(ctx context.Context, in assistant.WechatInput) (assistant.WechatResult, error) {
	if !a.local || in.Subject == "" || in.Valid == nil || !in.Valid() || in.Instance == "" || in.Instance != storage.Pref(a.db, "tasks.instance") {
		return assistant.WechatResult{}, agent.ErrForbidden
	}
	text := strings.TrimSpace(in.Text)
	if !wxInboxPrefix.MatchString(text) {
		text = strings.TrimSpace(strings.TrimRight(text, "。？?!！"))
	}
	if text == "" || utf8.RuneCountInString(text) > 2000 {
		return wxFeedback("failed", "请发送不超过 2000 字的指令。")
	}
	secret, err := a.assistant.ContainsModelSecret(text)
	if err != nil {
		return assistant.WechatResult{}, err
	}
	if pair := storage.Pref(a.db, "pair"); secret || pair != "" && strings.Contains(text, pair) || wxUnsafe.MatchString(text) {
		return wxFeedback("failed", "微信不能处理此类敏感操作，请在本机核对。")
	}
	now := time.Now()
	policy := &agent.WechatPolicy{Valid: in.Valid, Mode: in.Mode, Grants: in.Grants, TTL: time.Duration(in.SessionMinutes) * time.Minute}
	e := agent.Engine{DB: a.db, Domain: wxDomain{a, now}, Model: a.assistant, Wechat: policy, Identity: agent.Identity{Channel: "wechat", Subject: in.Subject, Instance: in.Instance}}
	if in.RetentionDays > 0 {
		if err = e.PruneWechat(in.RetentionDays); err != nil {
			return assistant.WechatResult{}, err
		}
	}
	if prev, err := e.Lookup(in.RequestID); err == nil {
		return a.wxReply(prev, in)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return assistant.WechatResult{}, err
	}
	h, err := e.History()
	if err != nil {
		return assistant.WechatResult{}, err
	}
	dates, err := a.wxDates(now)
	if err != nil {
		return assistant.WechatResult{}, err
	}
	var p agent.Plan
	if len(h.Plans) > 0 {
		p = h.Plans[0]
	}
	active := p.State == "waiting_input" || p.State == "waiting_confirmation"
	m := agent.Message{Action: "send", Instance: in.Instance, RequestID: in.RequestID, ModelID: "local", Text: text}
	if text == "上一条结果" || text == "查询上一条结果" || text == "上次结果" || text == "当前计划" {
		if p.ID == "" || !now.Before(p.ExpiresAt) {
			return wxFeedback("expired", "当前会话没有可回查的结果。")
		}
		return a.wxReply(p, in)
	}
	if active {
		m.PlanID, m.Version, m.ConversationID = p.ID, p.Version, p.ConversationID
		if text == "确认记账" {
			for _, s := range p.Steps {
				if s.Tool != "finance.confirm" {
					return wxFeedback(p.State, "当前计划包含其他业务，请按编号选择或确认全部。")
				}
			}
			text = "确认"
		}
		switch {
		case text == "取消" || text == "全部取消" || text == "取消当前操作":
			m.Action, m.Text, m.ModelID = "cancel", "", ""
		case text == "确认" || text == "确认全部" || strings.HasPrefix(text, "只执行"):
			if p.State != "waiting_confirmation" {
				return a.wxReply(p, in)
			}
			if strings.HasPrefix(text, "只执行") {
				selected, ok := wxSelection(text, p.Steps)
				if !ok {
					return wxFeedback("waiting_confirmation", "请核对编号，提醒必须与对应日程一起执行。")
				}
				policy.Selected = selected
			}
			m.Action, m.Text, m.ModelID = "confirm", "", ""
		default:
			if text == "修改会议时间" {
				return wxFeedback("waiting_confirmation", "请指定时间，例如「会议改为十点」。")
			}
			steps, problem := dates.edit(p, text)
			if problem != "" {
				return wxFeedback(p.State, problem)
			}
			m.Action = "edit"
			if len(steps) == 0 {
				m.Action, m.Text, m.ModelID = "cancel", "", ""
			}
			policy.Steps = steps
		}
	} else {
		switch text {
		case "确认", "确认记账", "确认全部", "取消", "全部取消", "取消当前操作", "取消记账":
			return wxFeedback("expired", "没有待确认的有效计划。可发送「上一条结果」核对。")
		case "撤销刚才的操作", "撤销", "撤销上一笔记账", "刚才那次喝水记录错了":
			s, ok := wxUndo(h.Plans, text, now)
			if !ok {
				return wxFeedback("failed", "无法确定唯一可撤销的操作。多笔记账可指定「撤销上一笔记账」，其他情况请回本机核对。")
			}
			policy.Steps = []agent.PlanStep{s}
		default:
			if strings.HasPrefix(text, "只执行") || wxAmount.MatchString(text) || strings.HasPrefix(text, "再加") {
				return wxFeedback("expired", "没有可修改的有效计划。")
			}
			switch {
			case strings.HasPrefix(text, "/done "):
				text = "完成任务 " + strings.TrimSpace(strings.TrimPrefix(text, "/done "))
			case strings.HasPrefix(text, "/expense "):
				text = "支出 " + strings.TrimSpace(strings.TrimPrefix(text, "/expense "))
			case strings.HasPrefix(text, "/income "):
				text = "收入 " + strings.TrimSpace(strings.TrimPrefix(text, "/income "))
			}
			steps, known := dates.parse(text, in.Grants["task"])
			if !known {
				steps, known = agent.LocalSteps(text)
			}
			policy.Steps = steps
			if wxWeek.MatchString(text) || strings.HasSuffix(strings.TrimSpace(in.Text), "？") || strings.HasSuffix(strings.TrimSpace(in.Text), "?") {
				policy.Mode = "cautious"
			}
			if !known && in.Grants["model"] {
				if assistant.IsLedgerInput(text) && !in.Grants["finance"] {
					return wxFeedback("failed", agent.ErrForbidden.Error())
				}
				m.ModelID = ""
				m.ModelRevision, err = a.assistant.WechatModelRevision()
				if err != nil {
					return assistant.WechatResult{}, err
				}
			}
		}
	}
	plan, err := e.Handle(ctx, m)
	if err != nil {
		return assistant.WechatResult{}, err
	}
	return a.wxReply(plan, in)
}
