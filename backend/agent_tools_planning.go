package backend

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"daybook/backend/internal/agent"
	"daybook/backend/internal/assistant"
	"daybook/backend/internal/calendar"
	"daybook/backend/internal/tasks"
)

func agentTask(s agent.PlanStep) tasks.AgentTask {
	p := s.Args
	t := tasks.AgentTask{ID: p.ID, Version: p.Version, ListID: p.ListID, Title: p.Title, Body: p.Body, DueDate: p.Date}
	switch s.Tool {
	case "task.complete":
		t.Status = tasks.Done
	case "task.undo":
		t.Status = tasks.Todo
	}
	return t
}

func prepareAgentTask(tx *sql.Tx, s *agent.PlanStep) error {
	p := &s.Args
	var current tasks.Task
	if s.Tool == "task.create" {
		if p.ID != 0 || p.Version != 0 || p.Title == "" {
			return agent.ErrInput
		}
		if p.ListID == 0 {
			p.ListID = tasks.InboxID
		}
		var name string
		if err := tx.QueryRow("SELECT name FROM task_lists WHERE id=? AND archived_at IS NULL", p.ListID).Scan(&name); err != nil {
			return err
		}
		s.Preview = fmt.Sprintf("在「%s」创建待办「%s」", name, p.Title)
	} else {
		t, err := tasks.Get(tx, p.ID)
		if err != nil {
			return err
		}
		if p.Version != 0 && p.Version != t.Version || s.Tool == "task.complete" && t.Status == tasks.Done || s.Tool == "task.undo" && t.Status != tasks.Done {
			return agent.ErrConflict
		}
		current, p.Version = t, t.Version
		action := map[string]string{"task.update": "修改", "task.complete": "完成", "task.undo": "恢复未完成"}[s.Tool]
		s.Preview = fmt.Sprintf("%s #%d「%s」", action, t.ID, t.Title)
		if s.Tool == "task.update" && p.Title != "" {
			s.Preview += " → 「" + p.Title + "」"
		}
		if s.Tool == "task.complete" && t.Repeating {
			s.Preview += " · 按重复规则生成下一项"
		}
	}
	if p.Body != "" {
		s.Preview += " · 设置描述"
	}
	if p.Date != "" {
		s.Preview += " · 截止 " + p.Date
	}
	return agentTask(*s).Validate(tx, current)
}

func prepareAgentHabit(tx *sql.Tx, s *agent.PlanStep) error {
	p := &s.Args
	if p.ID == 0 {
		if p.Title == "" {
			return agent.ErrInput
		}
		var matches int
		err := tx.QueryRow(`SELECT count(*),coalesce(min(r.id),0) FROM records r JOIN habit_meta h ON r.id=h.record_id
			WHERE r.kind='habit' AND r.title=? AND h.archived_at IS NULL AND h.deleted_at IS NULL`, p.Title).Scan(&matches, &p.ID)
		if err != nil {
			return err
		}
		if matches != 1 {
			return agent.ErrInput
		}
	}
	name, version, amount, unit, err := tasks.AgentHabit(tx, p.ID, p.Date)
	if err != nil {
		return err
	}
	if p.Title != "" && name != p.Title || p.Version != 0 && p.Version != version {
		return agent.ErrConflict
	}
	p.Version, p.Title = version, ""
	s.Preview = fmt.Sprintf("%s · 打卡 #%d「%s」· 增加 %g%s", p.Date, p.ID, name, amount, unit)
	return nil
}

func listAgentTasks(ctx context.Context, tx *sql.Tx, p agent.Args) (string, error) {
	f := tasks.Filter{Search: p.Title, ListID: p.ListID, ExcludeDone: true, Sort: "due", Limit: 11}
	if p.Date != "" {
		f.DueFrom, f.DueUntil = p.Date, aiDate(p.Date, 1)
	}
	items, err := tasks.AgentList(ctx, tx, f)
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "没有符合条件的未完成待办。", nil
	}
	lines := make([]string, 0, len(items))
	for _, t := range items {
		line := fmt.Sprintf("#%d · %s", t.ID, t.Title)
		if t.DueDate != "" {
			line += " · " + strings.TrimSpace(t.DueDate+" "+t.DueTime)
		}
		lines = append(lines, line)
	}
	return agentLines(lines), nil
}

func prepareAgentCalendar(tx *sql.Tx, s *agent.PlanStep, now time.Time) error {
	prefs, err := calendar.GetPreferences(tx)
	if err != nil {
		return err
	}
	loc, err := calendar.Zone(prefs.Timezone)
	if err != nil {
		return err
	}
	p := &s.Args
	if p.From == "" && p.To == "" {
		if p.Date == "" {
			p.Date = now.In(loc).Format(time.DateOnly)
		}
		p.From, p.To, p.Date = p.Date, p.Date, ""
	}
	if p.Date != "" || !tasks.ValidDate(p.From) || !tasks.ValidDate(p.To) {
		return agent.ErrInput
	}
	if _, err = calendar.NewWindow(p.From, aiDate(p.To, 1), prefs.Timezone); err != nil {
		return err
	}
	s.Preview = fmt.Sprintf("查询日历 · %s 至 %s · %s", p.From, p.To, prefs.Timezone)
	return nil
}

func queryAgentCalendar(ctx context.Context, tx *sql.Tx, p agent.Args, now time.Time) (string, error) {
	prefs, err := calendar.GetPreferences(tx)
	if err != nil {
		return "", err
	}
	b := aiBinding{Zone: prefs.Timezone, TaskZone: now.Location().String(), prefs: prefs}
	plan, err := buildAIPlan(ctx, tx, b, assistant.CalendarIntent{Kind: "agenda", Date: p.From, Until: p.To}, now)
	if err != nil {
		return "", err
	}
	return agentLines(plan.Lines), nil
}

func agentLines(lines []string) string {
	if len(lines) > 10 {
		lines = append(lines[:10], "仅显示前 10 项，请缩小查询范围。")
	}
	r := []rune(strings.Join(lines, "\n"))
	if len(r) > 2000 {
		return string(r[:1999]) + "…"
	}
	return string(r)
}
