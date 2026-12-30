package backend

import (
	"daybook/backend/internal/agent"
	"daybook/backend/internal/assistant"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type wxDates struct{ task, calendar time.Time }

var (
	wxInboxPrefix = regexp.MustCompile(`^(?:收集|放入收集箱|/inbox)(?:[ ：:，,\n]+|$)`)
	wxLinkQueries = map[string]string{"project.query": "项目", "goal.query": "目标", "tag.query": "全局标签", "inbox.query": "收集箱"}

	wxDrink     = regexp.MustCompile(`^(?:今天)?(?:喝水|饮水|喝了水) *([0-9]{1,5}) *(?:毫升|ml|ML)?$`)
	wxWeight    = regexp.MustCompile(`^(?:今天)?(?:([0-9]{1,2}:[0-9]{2}) *)?体重 *([0-9]{1,3}(?:\.[0-9]{1,2})?) *(?:公斤|千克|kg)$`)
	wxFocus     = regexp.MustCompile(`^开始 *([0-9]{1,3}) *分钟专注$`)
	wxHabit     = regexp.MustCompile(`^(?:今天|打卡)([^0-9]+?) *([0-9]{1,4}) *分钟$`)
	wxExpense   = regexp.MustCompile(`^(?:今天)?(支出|收入)?([^0-9.，,；;?？+-]{1,40}?) *([0-9]{1,9}(?:\.[0-9]{1,2})?) *元$`)
	wxCountdown = regexp.MustCompile(`^距离(.+?)还有(?:几|多少)天$`)
	wxReminder  = regexp.MustCompile(`^提前(半小时|[0-9]{1,4}分钟)提醒$`)
	wxWeek      = regexp.MustCompile(`^周([日一二三四五六天])(.+)$`)
	wxSplit     = regexp.MustCompile(`[，,；;\n]+`)
	wxUnsafe    = regexp.MustCompile(`恢复数据库|数据库恢复|永久删除|批量删除|配对码|密钥|监听地址|系统权限|访问权限|导出|转账|改期|重复日程`)
)

func wxInt(s string) int { n, _ := strconv.Atoi(s); return n }
func wxStep(tool string, args agent.Args) agent.PlanStep {
	return agent.PlanStep{Tool: tool, Args: args}
}

// 收集箱和备忘录整段作为正文处理，避免将逗号、换行后的文本解释成指令。
func (d wxDates) parse(text string, includeTasks bool) ([]agent.PlanStep, bool) {
	if prefix := wxInboxPrefix.FindString(text); prefix != "" {
		body := strings.TrimSpace(strings.TrimPrefix(text, prefix))
		title, description, _ := strings.Cut(body, "\n")
		if body == "" {
			return nil, true
		}
		// 长段落没有标题时将原文完整保存在正文，用首句片段作标题。
		if r := []rune(title); len(r) > 200 {
			title, description = string(r[:80])+"…", body
		}
		return []agent.PlanStep{wxStep("inbox.create", agent.Args{Title: strings.TrimSpace(title), Body: description})}, true
	}
	for tool, name := range wxLinkQueries {
		if text == "查询"+name || text == name+"数量" {
			return []agent.PlanStep{wxStep(tool, agent.Args{})}, true
		}
	}
	for _, prefix := range []string{"记一下", "记一条", "/note ", "备忘录 ", "新建备忘录 "} {
		if body, ok := strings.CutPrefix(text, prefix); ok {
			title, rest, _ := strings.Cut(strings.TrimLeft(body, " ，,：:"), "\n")
			if title == "" {
				return nil, true
			}
			return []agent.PlanStep{wxStep("note.create", agent.Args{Title: title, Body: rest})}, true
		}
	}
	switch text {
	case "今天还有哪些任务没有完成", "今天有哪些待办", "今天的任务", "今天还有什么任务", "/today", "/tasks", "今日待办":
		return []agent.PlanStep{wxStep("task.list", agent.Args{Date: d.task.Format(time.DateOnly)})}, true
	case "明天有什么安排", "今天有什么安排", "后天有什么安排":
		n := map[string]int{"明天有什么安排": 1, "后天有什么安排": 2}[text]
		out := []agent.PlanStep{wxStep("calendar.query", agent.Args{Date: d.calendar.AddDate(0, 0, n).Format(time.DateOnly)})}
		if includeTasks {
			out = append(out, wxStep("task.list", agent.Args{Date: d.task.AddDate(0, 0, n).Format(time.DateOnly)}))
		}
		return out, true
	}
	var steps []agent.PlanStep
	parts := wxSplit.Split(text, -1)
	if len(parts) > 5 {
		return nil, true
	}
	for _, part := range parts {
		part = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(part), "另外"))
		step, known := d.one(part)
		if step.Tool == "" {
			return nil, known || len(parts) > 1
		}
		if step.Tool == "calendar.remind" {
			if len(steps) == 0 || steps[len(steps)-1].Tool != "calendar.create" {
				return nil, true
			}
			event := steps[len(steps)-1].Args
			step.Args.Title, step.Args.Date, step.Args.Time = event.Title, event.Date, event.Time
		}
		steps = append(steps, step)
	}
	return steps, true
}

func (d wxDates) one(s string) (agent.PlanStep, bool) {
	var p agent.Args
	switch {
	case wxDrink.MatchString(s):
		p.ML = wxInt(wxDrink.FindStringSubmatch(s)[1])
		p.Unit = "ml"
		return wxStep("health.drink", p), true
	case wxWeight.MatchString(s):
		m := wxWeight.FindStringSubmatch(s)
		p.Amount, p.Unit, p.Date, p.Time = m[2], "kg", d.task.Format(time.DateOnly), m[1]
		if len(p.Time) == 4 {
			p.Time = "0" + p.Time
		}
		return wxStep("health.weight", p), true
	case wxFocus.MatchString(s):
		p.Minutes = wxInt(wxFocus.FindStringSubmatch(s)[1])
		return wxStep("focus.start", p), true
	case wxHabit.MatchString(s):
		m := wxHabit.FindStringSubmatch(s)
		p.Title, p.Minutes, p.Date = strings.TrimSpace(m[1]), wxInt(m[2]), d.task.Format(time.DateOnly)
		if p.Minutes == 0 {
			return agent.PlanStep{}, true
		}
		return wxStep("habit.check", p), true
	case wxCountdown.MatchString(s):
		p.Title = wxCountdown.FindStringSubmatch(s)[1]
		return wxStep("countdown.query", p), true
	case wxReminder.MatchString(s):
		lead := wxReminder.FindStringSubmatch(s)[1]
		p.Minutes = wxInt(strings.TrimSuffix(lead, "分钟"))
		if lead == "半小时" {
			p.Minutes = 30
		}
		return wxStep("calendar.remind", p), true
	case strings.Contains(s, "安排") || strings.Contains(s, "提醒我") || strings.HasPrefix(s, "/task "):
		tool, clock := "task.create", d.task
		explicit := strings.HasPrefix(s, "/task ")
		if !explicit && strings.Contains(s, "安排") {
			tool, clock = "calendar.create", d.calendar
			s = strings.Replace(s, "安排", "提醒我", 1)
		}
		r, err := assistant.ParseWechatTask(strings.TrimSpace(strings.TrimPrefix(s, "/task ")), clock, !explicit)
		if err != nil || r.Title == "" || r.Date < clock.Format(time.DateOnly) {
			return agent.PlanStep{}, true
		}
		p.Title, p.Date, p.Time = r.Title, r.Date, r.Time
		return wxStep(tool, p), true
	case wxWeek.MatchString(s):
		m := wxWeek.FindStringSubmatch(s)
		weekday := map[string]int{"日": 0, "天": 0, "一": 1, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6}
		offset := (weekday[m[1]] - int(d.task.Weekday()) + 7) % 7
		p.Date, p.Title = d.task.AddDate(0, 0, offset).Format(time.DateOnly), strings.TrimSpace(m[2])
		return wxStep("task.create", p), true
	case wxExpense.MatchString(s):
		m := wxExpense.FindStringSubmatch(s)
		p.Kind, p.Unit, p.Title, p.Amount = "expense", "元", strings.TrimSpace(m[2]), m[3]
		if m[1] == "收入" {
			p.Kind = "income"
		} else {
			switch p.Title {
			case "午餐", "午饭", "晚饭", "早餐", "咖啡", "奶茶":
				p.Category = "餐饮"
			case "打车":
				p.Category = "交通"
			}
		}
		return wxStep("finance.preview", p), true
	}
	switch s {
	case "喝水", "饮水", "体重", "今天体重", "开始专注", "/task", "记一下":
		return agent.PlanStep{}, true
	}
	return agent.PlanStep{}, false
}
