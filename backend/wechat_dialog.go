package backend

import (
	"daybook/backend/internal/agent"
	"daybook/backend/internal/assistant"
	"daybook/backend/internal/finance"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	wxSelect = regexp.MustCompile(`^只执行第?[1-5]项?(?:[、和,，]第?[1-5]项?)*$`)
	wxIndex  = regexp.MustCompile(`[1-5]`)
	wxChoice = regexp.MustCompile(`^(?:选择?|第)?第?([1-9][0-9]?)项?$`)
	wxRemove = regexp.MustCompile(`^(?:删除|去掉|取消)第?([1-5])(?:项|笔)$`)
	wxAmount = regexp.MustCompile(`^(?:第([1-5])[笔项])?改(?:成|为)([0-9]{1,9}(?:\.[0-9]{1,2})?)元?$`)
	wxMove   = regexp.MustCompile(`^(?:修改会议时间|会议时间|会议)(?:改成|改为|到|为)? *(.+)$`)
)

func wxSelection(s string, steps []agent.PlanStep) (map[int]bool, bool) {
	if !wxSelect.MatchString(s) {
		return nil, false
	}
	selected := map[int]bool{}
	for _, v := range wxIndex.FindAllString(s, -1) {
		i := wxInt(v) - 1
		if i >= len(steps) {
			return nil, false
		}
		selected[i] = true
	}
	for i := range selected {
		if steps[i].Tool == "calendar.remind" && !selected[i-1] {
			return nil, false
		}
	}
	return selected, true
}

func (d wxDates) edit(p agent.Plan, text string) ([]agent.PlanStep, string) {
	if len(p.Choices) > 0 {
		m := wxChoice.FindStringSubmatch(text)
		if m == nil || wxInt(m[1]) > len(p.Choices) {
			return nil, "请先回复候选编号，或回复取消。"
		}
		return []agent.PlanStep{p.Choices[wxInt(m[1])-1]}, ""
	}
	if p.State == "waiting_input" {
		more := strings.TrimSpace(p.Text) + text
		if p.Text == "开始专注" {
			more = "开始" + strings.TrimSuffix(text, "分钟") + "分钟专注"
		}
		if p.Text == "收集" || p.Text == "放入收集箱" || p.Text == "/inbox" {
			more = p.Text + " " + text
		}
		if p.Text == "/task" {
			more = "/task " + text
		}
		if p.Text == "体重" || p.Text == "今天体重" {
			if _, err := fmt.Sscanf(text, "%f", new(float64)); err == nil && !strings.ContainsAny(text, "公斤千克kg") {
				more += "公斤"
			}
		}
		steps, _ := d.parse(more, true)
		if len(steps) == 0 {
			return nil, "仍缺少参数，请取消后重新发送完整指令。"
		}
		return steps, ""
	}
	steps := append([]agent.PlanStep(nil), p.Steps...)
	for i := range steps {
		if steps[i].Tool == "finance.confirm" {
			steps[i].Tool = "finance.preview"
		}
	}
	switch {
	case wxAmount.MatchString(text):
		m := wxAmount.FindStringSubmatch(text)
		index := -1
		for i, s := range steps {
			if s.Tool != "finance.preview" || m[1] != "" && wxInt(m[1]) != i+1 {
				continue
			}
			if index != -1 {
				return nil, "有多笔账，请指定编号，例如「第2笔改成38」。"
			}
			index = i
		}
		if index < 0 {
			return nil, "没有匹配的账单，请核对编号。"
		}
		steps[index].Args.Amount = m[2]
	case strings.HasPrefix(text, "再加"):
		extra := strings.TrimSpace(strings.TrimPrefix(text, "再加"))
		if !strings.HasSuffix(extra, "元") {
			extra += "元"
		}
		s, _ := d.one(extra)
		if len(steps) >= 5 || s.Tool != "finance.preview" {
			return nil, "请核对追加的项目和金额，每次最多五项。"
		}
		steps = append(steps, s)
	case wxRemove.MatchString(text):
		i := wxInt(wxRemove.FindStringSubmatch(text)[1]) - 1
		if i >= len(steps) {
			return nil, "请核对要删除的编号。"
		}
		if steps[i].Tool == "calendar.create" && i+1 < len(steps) && steps[i+1].Tool == "calendar.remind" {
			return nil, "请先删除关联提醒。"
		}
		steps = append(steps[:i], steps[i+1:]...)
	case text == "取消记账":
		var keep []agent.PlanStep
		for _, s := range steps {
			if s.Tool != "finance.preview" {
				keep = append(keep, s)
			}
		}
		if len(keep) == len(steps) {
			return nil, "当前计划没有记账项目。"
		}
		steps = keep
	case wxMove.MatchString(text):
		clock := wxMove.FindStringSubmatch(text)[1]
		r, err := assistant.ParseWechatTask(clock+"提醒我会议", d.calendar, true)
		if err != nil || strings.HasPrefix(clock, "今天") || strings.HasPrefix(clock, "明天") || strings.HasPrefix(clock, "后天") {
			return nil, "请只指定新时间，例如「会议改为十点半」。"
		}
		found := false
		for i := range steps {
			if steps[i].Tool == "calendar.create" {
				if found {
					return nil, "有多场会议，请取消后分开发送。"
				}
				found = true
				steps[i].Args.Time = r.Time
			}
			if steps[i].Tool == "calendar.remind" {
				steps[i].Args.Time = r.Time
			}
		}
		if !found {
			return nil, "当前草稿没有会议。"
		}
	default:
		return nil, "请先确认或取消当前计划。"
	}
	for _, step := range steps {
		if step.Tool == "finance.preview" {
			if amount, err := finance.ParseMoney(step.Args.Amount); err != nil || amount <= 0 {
				return nil, "请填写大于零的有效金额，当前草稿未更改。"
			}
		}
	}
	return steps, ""
}

// 只引用本主体最近一次相符的成功写入。未知结果、跨域操作与已撤销操作均不向前猜测。
func wxUndo(plans []agent.Plan, text string, now time.Time) (agent.PlanStep, bool) {
	for _, p := range plans {
		if p.State == "unknown" || p.State == "executing" || !now.Before(p.ExpiresAt) {
			break
		}
		if p.State != "succeeded" && p.State != "partial" {
			continue
		}
		if text == "撤销" || text == "撤销刚才的操作" {
			writes := 0
			for _, r := range p.Receipts {
				if wxWritten(r) {
					writes++
				}
			}
			if writes > 1 {
				return agent.PlanStep{}, false
			}
		}
		for i := len(p.Receipts) - 1; i >= 0; i-- {
			r := p.Receipts[i]
			if !wxWritten(r) {
				continue
			}
			if strings.Contains(text, "记账") && !strings.HasPrefix(r.Tool, "finance.") {
				continue
			}
			if strings.Contains(text, "喝水") && r.Tool != "health.drink" && r.Tool != "health.undo" {
				continue
			}
			a := agent.Args{OriginRequest: agent.Execution{PlanID: p.ID, Index: i}.RequestID()}
			switch r.Tool {
			case "health.drink":
				return wxStep("health.undo", a), true
			case "finance.confirm":
				return wxStep("finance.undo", a), true
			case "task.complete":
				if i < len(p.Steps) {
					return wxStep("task.undo", agent.Args{ID: p.Steps[i].Args.ID, Version: p.Steps[i].Args.Version + 1, OriginRequest: a.OriginRequest}), true
				}
			}
			return agent.PlanStep{}, false
		}
	}
	return agent.PlanStep{}, false
}

func wxWritten(r agent.Receipt) bool {
	return r.State == "succeeded" && !strings.HasSuffix(r.Tool, ".query") && r.Tool != "task.list"
}
