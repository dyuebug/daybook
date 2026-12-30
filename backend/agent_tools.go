package backend

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"daybook/backend/internal/agent"
	"daybook/backend/internal/calendar"
	"daybook/backend/internal/finance"
	"daybook/backend/internal/records"
	"daybook/backend/internal/tasks"
)

// 模型只能提供已筛选的参数。实例、时区、版本与展示内容均从本机领域快照重建。
func (a *App) Prepare(ctx context.Context, s agent.PlanStep) (agent.PlanStep, error) {
	if !a.local {
		return s, agent.ErrForbidden
	}
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return s, err
	}
	defer tx.Rollback()
	instance, now, err := agentScope(tx)
	if err != nil {
		return s, err
	}
	s.Binding = instance + "/" + now.Location().String()
	p := &s.Args
	p.Title = strings.TrimSpace(p.Title)
	if p.Date != "" && !records.ValidDate(p.Date) || p.ID < 0 || p.ListID < 0 || p.Version < 0 {
		return s, agent.ErrInput
	}
	switch s.Tool {
	case "task.list":
		s.Preview = "查询未完成待办"
		if p.Date != "" {
			s.Preview += " · 截止 " + p.Date
		}
	case "task.create", "task.update", "task.complete", "task.undo":
		err = prepareAgentTask(tx, &s)
	case "calendar.query":
		err = prepareAgentCalendar(tx, &s, now)
	case "health.drink", "habit.check":
		if p.Date == "" {
			p.Date = now.Format(time.DateOnly)
		}
		if p.Date > now.Format(time.DateOnly) {
			return s, agent.ErrInput
		}
		if s.Tool == "habit.check" {
			err = prepareAgentHabit(tx, &s)
		} else {
			if p.ML <= 0 || p.ML > 10000 || p.Unit != "" && p.Unit != "ml" {
				return s, agent.ErrInput
			}
			p.Unit = "ml"
			s.Preview = fmt.Sprintf("%s · 记录饮水 %d 毫升", p.Date, p.ML)
		}
	case "note.create":
		if p.Date == "" {
			p.Date = time.Now().Format(time.DateOnly)
		}
		if p.Title == "" || records.ValidateAgentNote(agentNote(*p, "")) != nil {
			return s, agent.ErrInput
		}
		s.Preview = fmt.Sprintf("%s · 新建备忘录「%s」", p.Date, p.Title)
	case "finance.preview", "finance.confirm":
		_, err = prepareAgentFinance(ctx, tx, &s)
	default:
		return s, agent.ErrForbidden
	}
	return s, agentDomainError(err)
}

func agentScope(tx *sql.Tx) (string, time.Time, error) {
	var instance string
	if err := tx.QueryRow("SELECT value FROM prefs WHERE key='tasks.instance'").Scan(&instance); err != nil {
		return "", time.Time{}, err
	}
	if instance == "" {
		return "", time.Time{}, agent.ErrConflict
	}
	loc, err := tasks.Location(tx)
	if err != nil {
		return "", time.Time{}, err
	}
	return instance, time.Now().In(loc), nil
}

func agentDomainError(err error) error {
	switch {
	case errors.Is(err, tasks.ErrConflict), errors.Is(err, tasks.ErrNotFound), errors.Is(err, sql.ErrNoRows):
		return agent.ErrConflict
	case errors.Is(err, tasks.ErrInvalid), errors.Is(err, calendar.ErrInvalid):
		return agent.ErrInput
	default:
		return err
	}
}

func agentNote(p agent.Args, requestID string) records.Record {
	return records.Record{Kind: "note", Title: p.Title, Body: p.Body, Date: p.Date, RequestID: requestID}
}

// Execute 只接受编排层已确认的写步骤。各领域沿用自身回执，同一步重试复用请求编号。
func (a *App) Execute(ctx context.Context, s agent.PlanStep, requestID string) (string, error) {
	if !a.local || s.Tool == "finance.preview" {
		return "", agent.ErrForbidden
	}
	read := s.Tool == "task.list" || s.Tool == "calendar.query"
	if !read && requestID == "" {
		return "", agent.ErrInput
	}
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: read || s.Tool == "note.create"})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	instance, now, err := agentScope(tx)
	if err != nil {
		return "", err
	}
	if s.Binding != instance+"/"+now.Location().String() {
		return "", agent.ErrConflict
	}
	p := s.Args
	var id int64
	switch s.Tool {
	case "task.list":
		return listAgentTasks(ctx, tx, p)
	case "calendar.query":
		return queryAgentCalendar(ctx, tx, p, now)
	case "task.create", "task.update", "task.complete", "task.undo":
		saved, e := agentTask(s).Save(tx, instance, requestID)
		id, err = saved.ID, e
	case "habit.check":
		id, err = tasks.AgentCheck(tx, instance, requestID, p.ID, p.Version, p.Date, now)
	case "health.drink":
		id, err = records.AgentDrink(tx, instance, requestID, p.Date, p.ML, now)
	case "note.create":
		// 备忘录服务持有自己的事务，先释放单连接读取快照。
		if err = tx.Rollback(); err != nil {
			return "", err
		}
		if err = ctx.Err(); err != nil {
			return "", err
		}
		r := agentNote(p, requestID)
		if err = records.Save(a.db, &r); err != nil {
			return "", err
		}
		return fmt.Sprintf("备忘录已创建 · #%d", r.ID), nil
	case "finance.confirm":
		fresh := s
		draft, e := prepareAgentFinance(ctx, tx, &fresh)
		if e != nil {
			return "", e
		}
		if fresh != s {
			return "", agent.ErrConflict
		}
		draft.RequestID = requestID
		id, err = finance.AgentPost(tx, draft)
	default:
		return "", agent.ErrForbidden
	}
	if err != nil {
		return "", agentDomainError(err)
	}
	if err = tx.Commit(); err != nil {
		return "", agent.ErrUnknown
	}
	return fmt.Sprintf("已完成 · #%d", id), nil
}

func prepareAgentFinance(ctx context.Context, tx *sql.Tx, s *agent.PlanStep) (finance.Transaction, error) {
	var t finance.Transaction
	ok, err := finance.AllowSearch(ctx, tx)
	if err != nil {
		return t, err
	}
	if !ok {
		return t, agent.ErrForbidden
	}
	p := &s.Args
	if p.Title == "" || p.Unit != "" && p.Unit != "CNY" && p.Unit != "元" || p.CategoryID < 0 || p.AccountID < 0 {
		return t, agent.ErrInput
	}
	t = finance.Transaction{Type: p.Kind, Title: p.Title, Date: p.Date, Amount: p.Amount, AccountID: p.AccountID, CategoryID: p.CategoryID}
	t, account, category, err := finance.AgentPreview(tx, t, p.Category)
	if err != nil {
		return t, agent.ErrInput
	}
	p.Amount, p.Date, p.AccountID, p.CategoryID, p.Category = t.Amount, t.Date, t.AccountID, t.CategoryID, ""
	direction := "支出"
	if p.Kind == "income" {
		direction = "收入"
	}
	s.Preview = fmt.Sprintf("%s · %s %s 元 · %s · %s #%d · %s #%d", p.Date, direction, p.Amount, p.Title, account, p.AccountID, category, p.CategoryID)
	return t, nil
}
