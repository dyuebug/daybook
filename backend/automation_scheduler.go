package backend

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
)

type automationSend func(context.Context, string, string, []string, time.Time, string) (string, string)

func (a *App) runAutomation(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	job := a.jobs.Automation
	defer job.Stop()
	recovered := false
	for ctx.Err() == nil {
		job.Start(time.Now())
		var err error
		if !recovered {
			err = a.recoverAutomation(ctx)
			recovered = err == nil
		}
		if recovered {
			err = a.automationTick(ctx, time.Now, a.assistant.SendAutomation)
		}
		if ctx.Err() != nil {
			return
		}
		job.Finish(time.Now(), err)
		if err != nil {
			log.Print("自动化规则恢复、读取或执行记录保存失败，请核对历史")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (a *App) recoverAutomation(ctx context.Context) error {
	_, err := a.db.ExecContext(ctx, `UPDATE automation_runs SET state='unknown',error='上次发送中断，请核对，未自动重发',next_at=0 WHERE state='sending'`)
	return err
}

func (a *App) automationTick(ctx context.Context, clock func() time.Time, send automationSend) error {
	rules, err := a.automationRules(ctx, true)
	if err != nil || len(rules) == 0 {
		return err
	}
	instance := storage.Pref(a.db, "tasks.instance")
	if instance == "" {
		return errors.New("数据实例不可用")
	}
	var first error
	for _, r := range rules {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := a.automationDue(ctx, r, clock, instance, send); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// 以规则时区的触发日期标识周期。只补发当日已到点的通知，周报限周一、月报限一日。
func (r automationRule) due(now time.Time) (string, string) {
	day := now.Format(time.DateOnly)
	period := automationSpec(r.Template).Period
	if day < r.Start || r.End != "" && day > r.End || period == "weekly" && now.Weekday() != time.Monday || period == "monthly" && now.Day() != 1 {
		return "", ""
	}
	at, err := tasks.TimePoint(day, r.Time, now.Location())
	wall := now.Format("15:04")
	if err != nil {
		// 缺失时刻之后才启用的规则不产生历史过期记录。
		activated := time.Unix(r.since, 0).In(now.Location())
		if wall >= r.Time && activated.Format("2006-01-02 15:04") <= day+" "+r.Time {
			return day, "expired"
		}
		return "", ""
	}
	if now.Before(at) || at.Add(time.Minute).Unix() <= r.since {
		return "", ""
	}
	if r.QuietStart != "" {
		quiet := func(v string) bool {
			if r.QuietStart < r.QuietEnd {
				return v >= r.QuietStart && v < r.QuietEnd
			}
			return v >= r.QuietStart || v < r.QuietEnd
		}
		if quiet(r.Time) || quiet(wall) {
			return day, "cancelled"
		}
	}
	return day, ""
}

func (a *App) automationDue(ctx context.Context, r automationRule, clock func() time.Time, instance string, send automationSend) error {
	loc, err := time.LoadLocation(r.Zone)
	if err != nil {
		return err
	}
	now := clock().In(loc)
	cycle, skip := r.due(now)
	// 过夜的明确失败即使下一周期尚未开始也不再补发。
	_, err = a.db.ExecContext(ctx, `UPDATE automation_runs SET state='expired',error='重试已过期',next_at=0
 WHERE rule_id=? AND next_at>0 AND cycle<?`, r.ID, now.Format(time.DateOnly))
	if err != nil || cycle == "" {
		return err
	}
	var attempts int
	var retry int64
	err = a.db.QueryRowContext(ctx, "SELECT attempts,next_at FROM automation_runs WHERE rule_id=? AND cycle=?", r.ID, cycle).Scan(&attempts, &retry)
	if err == nil && (retry == 0 || retry > now.Unix()) {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	out := automationRun{RuleID: r.ID, At: now.Unix(), Template: r.Template, Channel: r.Channel, Cycle: cycle, Attempts: attempts + 1, State: skip}
	switch skip {
	case "expired":
		out.Error = "夏令时跳过了该时刻"
	case "cancelled":
		out.Error = "规则免打扰时段"
	default:
		read, cancel := context.WithTimeout(ctx, 5*time.Second)
		out.Message, err = a.automationMessage(read, r, now)
		cancel()
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			out.State, out.Error, out.Message = "failed", "业务数据暂不可用", ""
		case out.Message == "":
			out.State = "skipped"
		case r.Channel == "local":
			out.State = "sent"
		case r.binding == "" || r.sensitive() && !r.Sensitive:
			out.State, out.Error = "cancelled", "请重新授予微信推送权限"
		default:
			out.State = "sending"
		}
	}
	return a.commitAutomation(ctx, r, out, func() time.Time { return clock().In(loc) }, instance, send)
}

// 取数和周期抢占可能跨入免打扰或次日。旧周期摘要不能在新窗口投递。
func (out *automationRun) checkWindow(r automationRule, now time.Time) {
	cycle, skip := r.due(now)
	if cycle != out.Cycle || skip == "expired" {
		out.State, out.Error, out.Message = "expired", "触发时段已过期", ""
	} else if skip == "cancelled" {
		out.State, out.Error, out.Message = "cancelled", "规则免打扰时段", ""
	}
}

func (r automationRun) retry() int64 {
	if r.State == "failed" && r.Attempts < 3 {
		return r.At + int64(r.Attempts)*60
	}
	return 0
}

// 版本检查与周期抢占在同一 SQL 完成。网络期间不持锁、不占事务。
// disabled / 编辑可撤销在途 context，真正进入传输后仍按发送器回报保守处理。
func (a *App) commitAutomation(ctx context.Context, r automationRule, out automationRun, clock func() time.Time, instance string, send automationSend) error {
	gate := &a.automationGate
	gate.Lock()
	if out.State == "sent" || out.State == "sending" {
		out.checkWindow(r, clock())
	}
	result, err := a.db.ExecContext(ctx, `INSERT INTO automation_runs(rule_id,version,cycle,template,at,state,message,error,channel,attempts,next_at)
 SELECT id,version,?,?,?,?,?,?,?,?,? FROM automation_rules WHERE id=? AND version=? AND enabled=1
 AND EXISTS(SELECT 1 FROM prefs WHERE key='tasks.instance' AND value=?)
 ON CONFLICT(rule_id,cycle) DO UPDATE SET at=excluded.at,state=excluded.state,message=excluded.message,
 error=excluded.error,attempts=excluded.attempts,next_at=excluded.next_at
 WHERE automation_runs.next_at>0 AND automation_runs.next_at<=excluded.at AND automation_runs.attempts=excluded.attempts-1`,
		out.Cycle, r.Template, out.At, out.State, out.Message, out.Error, r.Channel, out.Attempts, out.retry(), r.ID, r.Version, instance)
	if err != nil || out.State != "sending" {
		gate.Unlock()
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		gate.Unlock()
		return err
	}
	sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	if gate.active == nil {
		gate.active = map[string]context.CancelFunc{}
	}
	gate.active[r.ID] = cancel
	gate.Unlock()
	now := clock()
	out.checkWindow(r, now)
	if out.State == "sending" {
		out.State, out.Error = send(sendCtx, instance, r.binding, automationSpec(r.Template).grants, now, out.Message)
	}
	cancel()
	gate.Lock()
	defer gate.Unlock()
	delete(gate.active, r.ID)
	finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	_, err = a.db.ExecContext(finish, `UPDATE automation_runs SET state=?,error=?,message=?,next_at=CASE WHEN EXISTS(
 SELECT 1 FROM automation_rules WHERE id=? AND version=? AND enabled=1) THEN ? ELSE 0 END
 WHERE rule_id=? AND cycle=? AND state='sending'`, out.State, out.Error, out.Message, r.ID, r.Version, out.retry(), r.ID, out.Cycle)
	return err
}
