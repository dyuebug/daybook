package backend

import (
	"daybook/backend/internal/agent"
	"daybook/backend/internal/assistant"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// 发送端最多 2000 字，预留欢迎语 500 字与换行。组合回复另为编号、汇总和操作提示留出空间。
const wxStepsBudget = 1350

func wxClip(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	// 保留首尾，写入回执的对象编号常位于末尾。
	r := []rune(text)
	tail := min(limit/3, 40)
	return string(r[:limit-tail-1]) + "…" + string(r[len(r)-tail:])
}

func wxCents(amount string) int64 {
	whole, part, _ := strings.Cut(amount, ".")
	n, _ := strconv.ParseInt(whole, 10, 64)
	return n*100 + int64(wxInt((part + "00")[:2]))
}
func (a *App) wxReply(p agent.Plan, in assistant.WechatInput) (assistant.WechatResult, error) {
	if !in.Valid() {
		return assistant.WechatResult{}, agent.ErrForbidden
	}
	out := assistant.WechatResult{State: p.State, PlanID: p.ID, ExpiresAt: p.ExpiresAt.Unix(), Reply: p.Reply}
	for _, s := range p.Steps {
		if (wxLinkQueries[s.Tool] != "" || s.Tool == "inbox.create") && !in.Grants[strings.SplitN(s.Tool, ".", 2)[0]] {
			out.Reply = "请在本机核对业务授权。"
			return out, nil
		}
		if strings.HasPrefix(s.Tool, "finance.") && (!in.Grants["finance"] || a.agentPrivate()) {
			out.Reply = "请在本机核对账本隐私与授权。"
			return out, nil
		}
	}
	var b strings.Builder
	switch p.State {
	case "waiting_input":
		if len(p.Choices) > 0 {
			b.WriteString("请选择编号：")
			for i, s := range p.Choices {
				fmt.Fprintf(&b, "\n%d. %.100s", i+1, s.Preview)
			}
		} else {
			switch p.Text {
			case "喝水", "饮水":
				b.WriteString("请补充饮水量，例如「300毫升」。")
			case "体重", "今天体重":
				b.WriteString("请补充体重，例如「68.5公斤」。")
			case "开始专注":
				b.WriteString("请补充专注时长，例如「25分钟」。")
			case "/task":
				b.WriteString("请补充任务内容，例如「明天 买牛奶」。")
			case "收集", "放入收集箱", "/inbox":
				b.WriteString("请补充要保存到收集箱的内容。")
			case "记一下", "记一条":
				b.WriteString("请补充备忘录内容。")
			default:
				b.WriteString("未能确定操作或匹配目标，请核对名称和参数。")
			}
			b.WriteString("也可回复取消后发送完整指令。")
		}
	case "waiting_confirmation":
		b.WriteString("待确认")
		var total int64
		var entries int
		for i, s := range p.Steps {
			preview := s.Preview
			if s.Tool == "finance.confirm" {
				entries++
				direction := "支出"
				if s.Args.Kind == "income" {
					direction = "收入"
				}
				total += wxCents(s.Args.Amount)
				if in.Mask {
					preview = fmt.Sprintf("%s %s %s 元", s.Args.Date, direction, s.Args.Amount)
				}
			}
			if in.Mask && s.Tool == "health.weight" {
				preview = s.Args.Date + " " + s.Args.Time + " 体重记录（已隐藏）"
			}
			if in.Mask && s.Tool == "finance.undo" {
				preview = "撤销上一笔记账（详情已隐藏）"
			}
			fmt.Fprintf(&b, "\n%d. %s", i+1, wxClip(preview, min(280, wxStepsBudget/len(p.Steps))))
		}
		if entries > 1 {
			fmt.Fprintf(&b, "\n共%d笔，金额合计 %d.%02d 元", entries, total/100, total%100)
		}
		if len(p.Steps) > 1 {
			b.WriteString("\n按编号依次执行，失败即停，已完成项不会自动回滚。")
		}
		b.WriteString("\n回复「确认」或「取消」。")
	case "failed", "partial", "unknown", "succeeded":
		if p.State != "succeeded" {
			b.WriteString(p.Reply)
		}
		posted := 0
		for i, r := range p.Receipts {
			message := r.Message
			if r.State == "succeeded" {
				if r.Tool == "finance.confirm" {
					posted++
				}
				if in.Mask && r.Tool == "health.weight" {
					message = "体重已记录（已隐藏）"
				}
				if in.Mask && r.Tool == "finance.undo" {
					message = "已撤销记账"
				}
			}
			if len(p.Steps) > 1 {
				fmt.Fprintf(&b, "\n%d. %s", i+1, wxClip(message, min(800, wxStepsBudget/len(p.Steps))))
			} else if b.Len() == 0 {
				limit := 2000
				if !in.Mask {
					limit -= 501
				}
				if posted > 0 {
					limit -= 20
				}
				b.WriteString(wxClip(message, limit))
			}
		}
		if posted > 0 {
			fmt.Fprintf(&b, "\n已完成%d笔入账。", posted)
		}
		if len(p.Receipts) < len(p.Steps) && len(p.Receipts) > 0 {
			fmt.Fprintf(&b, "\n第%d项起未执行。", len(p.Receipts)+1)
		}
	}
	if b.Len() > 0 {
		out.Reply = strings.TrimSpace(b.String())
	}
	return out, nil
}
