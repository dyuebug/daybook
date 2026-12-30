package backend

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/agent"
	"daybook/backend/internal/calendar"
	"daybook/backend/internal/finance"
	"daybook/backend/internal/records"
	"daybook/backend/internal/tasks"
)

// 只扩展微信需要的动作，其余保持统一中枢的业务校验和写入规则。
func wechatSpecial(s agent.PlanStep) bool {
	if wxLinkQueries[s.Tool] != "" || s.Tool == "inbox.create" {
		return true
	}
	switch s.Tool {
	case "task.create":
		return s.Args.Time != ""
	case "task.update", "task.undo", "calendar.query", "calendar.create", "calendar.remind", "health.weight", "habit.check", "focus.start", "countdown.query", "health.undo", "finance.undo":
		return true
	}
	return false
}

func (a *App) prepareWechat(ctx context.Context, s agent.PlanStep, now time.Time) (agent.PlanStep, error) {
	if !a.local {
		return s, agent.ErrForbidden
	}
	if !wechatSpecial(s) {
		return a.Prepare(ctx, s)
	}
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return s, err
	}
	defer tx.Rollback()
	instance, clock, err := agentScope(tx)
	if err != nil {
		return s, err
	}
	err = wechatPrepareTx(ctx, tx, &s, instance, now.In(clock.Location()))
	return s, wechatToolError(err)
}

func wechatToolError(err error) error {
	switch {
	case errors.Is(err, calendar.ErrVersion), errors.Is(err, calendar.ErrRequest), errors.Is(err, calendar.ErrInstance), errors.Is(err, calendar.ErrNotFound):
		return agent.ErrConflict
	case errors.Is(err, calendar.ErrForbidden):
		return agent.ErrForbidden
	}
	return agentDomainError(err)
}

func wechatPrepareTx(ctx context.Context, tx *sql.Tx, s *agent.PlanStep, instance string, now time.Time) error {
	s.Binding = instance + "/" + now.Location().String()
	p := &s.Args
	p.Title = strings.TrimSpace(p.Title)
	if p.ID < 0 || p.Version < 0 || p.Date != "" && !records.ValidDate(p.Date) {
		return agent.ErrInput
	}
	if name := wxLinkQueries[s.Tool]; name != "" {
		if *p != (agent.Args{}) {
			return agent.ErrInput
		}
		s.Preview = "查询" + name + "数量"
		return nil
	}
	if s.Tool == "inbox.create" {
		item := linkFields{Kind: "inbox", Category: "wechat", Title: p.Title, Description: p.Body}
		if *p != (agent.Args{Title: p.Title, Body: p.Body}) || item.validate(true) != nil {
			return agent.ErrInput
		}
		s.Preview = "保存到收集箱"
		return nil
	}
	today := now.Format(time.DateOnly)
	switch s.Tool {
	case "task.update", "task.undo":
		if err := prepareAgentTask(tx, s); err != nil {
			return err
		}
		if s.Tool == "task.undo" {
			var ok bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM task_requests WHERE request_id=? AND result_id=? AND result_version=?)", p.OriginRequest, p.ID, p.Version).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return agent.ErrConflict
			}
		}
		t, err := tasks.Get(tx, p.ID)
		if err != nil {
			return err
		}
		p.Kind = ""
		if t.Remind {
			p.Kind = "reminder"
			targets, err := wechatReminderTargets(tx, s, false)
			if err != nil {
				return err
			}
			s.Preview += " · 保留到时提醒" + targets
		}
	case "task.create":
		if err := prepareAgentTask(tx, s); err != nil {
			return err
		}
		at, err := tasks.TimePoint(p.Date, p.Time, now.Location())
		if err != nil || !at.After(now) {
			return agent.ErrInput
		}
		targets, err := wechatReminderTargets(tx, s, false)
		if err != nil {
			return err
		}
		s.Preview += " " + p.Time + " · 到时提醒" + targets
	case "calendar.query":
		return prepareAgentCalendar(tx, s, now)
	case "calendar.create", "calendar.remind":
		return prepareWechatEvent(tx, s, now)
	case "health.weight":
		kg, err := strconv.ParseFloat(p.Amount, 64)
		if err != nil || math.IsNaN(kg) || kg <= 0 || kg > 1000 || p.Unit != "kg" {
			return agent.ErrInput
		}
		if p.Date == "" {
			p.Date = today
		}
		if p.Time == "" && p.Date == today {
			p.Time = now.Format("15:04")
		}
		at, err := tasks.TimePoint(p.Date, p.Time, now.Location())
		if err != nil || at.After(now) {
			return agent.ErrInput
		}
		s.Preview = fmt.Sprintf("%s %s · 体重 %g 公斤", p.Date, p.Time, kg)
	case "habit.check":
		if p.Date == "" {
			p.Date = today
		}
		if p.Date > today || p.Minutes < 0 || p.Minutes > 1440 {
			return agent.ErrInput
		}
		return wechatMatch(tx, s)
	case "countdown.query":
		p.Date = now.In(time.Local).Format(time.DateOnly)
		return wechatMatch(tx, s)
	case "focus.start":
		if p.Minutes < 1 || p.Minutes > 1440 {
			return agent.ErrInput
		}
		version, err := tasks.AgentFocusVersion(tx)
		if err != nil {
			return err
		}
		if p.Version != 0 && p.Version != version {
			return agent.ErrConflict
		}
		p.Version = version
		s.Preview = fmt.Sprintf("开始 %d 分钟专注", p.Minutes)
	case "health.undo", "finance.undo":
		return prepareWechatUndo(ctx, tx, s)
	default:
		return agent.ErrForbidden
	}
	return nil
}

func prepareWechatUndo(ctx context.Context, tx *sql.Tx, s *agent.PlanStep) error {
	p := &s.Args
	if p.OriginRequest == "" {
		return agent.ErrForbidden
	}
	var id, version int64
	var amount, date string
	if s.Tool == "health.undo" {
		err := tx.QueryRowContext(ctx, `SELECT r.id,h.version,r.amount,r.date FROM task_requests q
   JOIN records r ON r.id=q.result_id JOIN health_details h ON h.record_id=r.id
   WHERE q.request_id=? AND q.result_version=1 AND h.metric='water' AND h.deleted_at IS NULL`, p.OriginRequest).Scan(&id, &version, &amount, &date)
		if err != nil {
			return err
		}
		s.Preview = fmt.Sprintf("撤销饮水 #%d · %s · %s 毫升", id, date, amount)
	} else {
		ok, err := finance.AllowSearch(ctx, tx)
		if err != nil {
			return err
		}
		if !ok {
			return agent.ErrForbidden
		}
		var cents int64
		err = tx.QueryRowContext(ctx, `SELECT id,version,amount,day FROM finance_transactions WHERE source='agent' AND request=? AND deleted=0`, p.OriginRequest).Scan(&id, &version, &cents, &date)
		if err != nil {
			return err
		}
		s.Preview = fmt.Sprintf("撤销记账 #%d · %s · %s 元", id, date, finance.Money(cents))
	}
	if version != 1 || p.ID != 0 && p.ID != id || p.Version != 0 && p.Version != version {
		return agent.ErrConflict
	}
	p.ID, p.Version = id, version
	return nil
}

func (a *App) executeWechat(ctx context.Context, s agent.PlanStep, request string) (string, error) {
	if !a.local {
		return "", agent.ErrForbidden
	}
	if !wechatSpecial(s) && s.Tool != "health.drink" {
		return a.Execute(ctx, s, request)
	}
	read := s.Tool == "calendar.query" || s.Tool == "countdown.query" || wxLinkQueries[s.Tool] != ""
	if !read && request == "" {
		return "", agent.ErrInput
	}
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: read})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	instance, now, err := agentScope(tx)
	if err != nil {
		return "", err
	}
	if s.Tool == "health.drink" {
		if s.Binding != instance+"/"+now.Location().String() || s.Args.ML < 1 || s.Args.ML > 10000 || s.Args.Unit != "ml" {
			return "", agent.ErrConflict
		}
	} else {
		// 在写事务中再次复核目标、版本、时区和通知配置，禁止以会话旧快照覆盖新值。
		fresh := s
		if err = wechatPrepareTx(ctx, tx, &fresh, instance, now); err != nil {
			return "", wechatToolError(err)
		}
		if fresh != s {
			return "", agent.ErrConflict
		}
	}
	msg, err := wechatExecuteTx(ctx, tx, s, instance, request, now)
	if err != nil {
		return "", wechatToolError(err)
	}
	if err = tx.Commit(); err != nil {
		return "", agent.ErrUnknown
	}
	return msg, nil
}

func wechatExecuteTx(ctx context.Context, tx *sql.Tx, s agent.PlanStep, instance, request string, now time.Time) (string, error) {
	p := s.Args
	if name := wxLinkQueries[s.Tool]; name != "" {
		var n int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM link_items WHERE instance=? AND kind=? AND status!='archived' AND NOT(kind='goal' AND category='money')`, instance, strings.TrimSuffix(s.Tool, ".query")).Scan(&n)
		return fmt.Sprintf("%s · 未归档 %d 项", name, n), err
	}
	if s.Tool == "inbox.create" {
		_, err := createWechatInbox(tx, p.Title, p.Body, request)
		return "已保存到收集箱", err
	}
	var id int64
	var err error
	switch s.Tool {
	case "task.update", "task.undo":
		task, e := agentTask(s).Save(tx, instance, request)
		id, err = task.ID, e
	case "task.create":
		task, e := agentTask(s).SaveTimed(tx, instance, request, p.Time)
		if e != nil {
			return "", e
		}
		if !task.Remind || task.DueTime != p.Time {
			return "", agent.ErrConflict
		}
		return fmt.Sprintf("已创建待办 #%d · %s %s 到时提醒", task.ID, task.DueDate, task.DueTime), nil
	case "calendar.query":
		return wechatEvents(ctx, tx, p)
	case "calendar.create", "calendar.remind":
		return writeWechatEvent(ctx, tx, s, instance, request)
	case "health.drink":
		id, err = records.AgentDrink(tx, instance, request, p.Date, p.ML, now)
		if err != nil {
			return "", err
		}
		var total, goal float64
		err = tx.QueryRow(`SELECT coalesce(sum(r.amount),0),(SELECT value FROM prefs WHERE key='goal') FROM records r
   JOIN health_details h ON h.record_id=r.id WHERE h.deleted_at IS NULL AND h.metric='water' AND r.date=?`, p.Date).Scan(&total, &goal)
		if err != nil {
			return "", err
		}
		day := p.Date
		if day == now.Format(time.DateOnly) {
			day = "今日"
		}
		return fmt.Sprintf("已记录饮水 %d 毫升 · #%d，%s %g/%g 毫升", p.ML, id, day, total, goal), nil
	case "health.weight":
		kg, e := strconv.ParseFloat(p.Amount, 64)
		if e != nil {
			return "", agent.ErrInput
		}
		id, err = records.AgentWeight(tx, instance, request, p.Date, p.Time, kg, now)
	case "habit.check":
		if p.Minutes == 0 {
			id, err = tasks.AgentCheck(tx, instance, request, p.ID, p.Version, p.Date, now)
		} else {
			id, err = tasks.AgentCheckMinutes(tx, instance, request, p.ID, p.Version, p.Date, p.Minutes, now)
		}
	case "focus.start":
		if err = tasks.AgentStartFocus(ctx, tx, instance, request, p.Version, p.Minutes, now); err != nil {
			return "", err
		}
		return fmt.Sprintf("已开始 %d 分钟专注", p.Minutes), nil
	case "countdown.query":
		return wechatCountdown(tx, p)
	case "health.undo":
		if err = records.AgentUndoDrink(tx, instance, request, p.ID, p.Version, now); err != nil {
			return "", err
		}
		return "已" + s.Preview, nil
	case "finance.undo":
		if err = finance.AgentUndo(tx, p.OriginRequest, p.ID); err != nil {
			return "", err
		}
		return "已" + s.Preview, nil
	default:
		return "", agent.ErrForbidden
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("已完成 · %s · #%d", s.Preview, id), nil
}
