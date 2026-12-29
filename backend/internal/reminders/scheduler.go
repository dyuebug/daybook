package reminders

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"log"
	"time"

	"daybook/backend/internal/countdate"
	"daybook/backend/internal/jobs"
	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"modernc.org/sqlite"
)

// 在服务打开数据库之前注册。日期匹配只用于运行时查询，数据库文件不依赖自定义函数。
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("daybook_count_due", 5, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		anchor, _ := args[0].(string)
		day, _ := args[1].(string)
		repeat, _ := args[2].(string)
		interval, _ := args[3].(int64)
		advance, _ := args[4].(int64)
		if countdate.Due(anchor, day, repeat, interval, advance) {
			return int64(1), nil
		}
		return int64(0), nil
	})
}

// 调度与状态展示共用资格判断。已终结的发送仍作为历史保留。
const countdownMeta = ` LEFT JOIN countdown_meta m ON r.kind='count' AND m.record_id=r.id `
const reminderMeta = countdownMeta + ` LEFT JOIN prefs ms ON r.kind='count' AND ms.key='` + records.MilestonePrefix + `'||r.id `

var dueOnDay = `CASE WHEN r.kind='count' THEN
 coalesce(m.archived,0)=0 AND daybook_count_due(r.date,d.date,coalesce(m.repeat_type,'none'),
 coalesce(m.repeat_interval,1),coalesce(m.reminder_days,0))
 WHEN r.kind='task' THEN r.date=d.date AND NOT EXISTS (
 SELECT 1 FROM task_meta tm WHERE tm.record_id=r.id AND (tm.deleted_at IS NOT NULL OR tm.archived_at IS NOT NULL))
 WHEN r.kind IN ('habit','health','med','water','weight','sport') THEN 0
 ELSE r.date=d.date END`

// 习惯和健康只保留站内提醒。老队列重试也必须经过 dueOnDay。
const unchecked = `NOT EXISTS(SELECT 1 FROM checks WHERE record=r.id AND date=d.date)`

var ordinaryDue = `r.remind=1 AND r.time=d.time AND ` + dueOnDay
var eligibleReminder = `r.done=0 AND ((` + ordinaryDue + `) OR (` + milestoneLabel + `)!='')
 AND ` + unchecked

// Run 启动时立即补发，之后每 20 秒检查一次。服务关闭后停止轮询。
func (a *Service) Run(ctx context.Context, send sender, status *jobs.Registry) {
	// 两条队列沿用同样的调度节奏，慢渠道不挤占另一条队列的时间。
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.poll(ctx, status.Calendar, send, a.dispatchCalendar)
	}()
	a.poll(ctx, status.Records, send, a.dispatchRecords)
	<-done
}

func (a *Service) poll(ctx context.Context, job *jobs.Job, send sender, dispatch func(context.Context, time.Time, sender) error) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	defer job.Stop()
	for ctx.Err() == nil {
		now := time.Now()
		job.Start(now)
		err := dispatch(ctx, now, send)
		if ctx.Err() != nil {
			return
		}
		job.Finish(time.Now(), err)
		if err != nil {
			log.Println("提醒队列处理失败", job.Snapshot().ErrorCode)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type sender func(context.Context, string, notify.Config, string) error

type reminderJob struct {
	id                   int64
	date, clock, channel string
	attempt              int
	raw, kind, title     string
}

func (j reminderJob) due(taskLoc *time.Location) (time.Time, error) {
	if j.kind == "task" {
		return tasks.TimePoint(j.date, j.clock, taskLoc)
	}
	return time.ParseInLocation("2006-01-02 15:04", j.date+" "+j.clock, time.Local)
}

// 只清理已超出重试窗口的失效项，窗口内撤销完成仍可重试。
func (a *Service) retireReminders(now time.Time, taskLoc *time.Location) error {
	cutoff := now.Add(-30 * time.Minute)
	taskCutoff := cutoff.In(taskLoc)
	_, err := a.DB.Exec(`UPDATE deliveries AS d SET state='cancelled'
 WHERE d.state='queued' AND EXISTS(SELECT 1 FROM records r `+reminderMeta+` WHERE r.id=d.record
 AND CASE WHEN r.kind='task' THEN (d.date,d.time)<(?,?) ELSE (d.date,d.time)<(?,?) END
 AND NOT (`+eligibleReminder+`))`,
		taskCutoff.Format(time.DateOnly), taskCutoff.Format("15:04"), cutoff.Format(time.DateOnly), cutoff.Format("15:04"))
	return err
}

// 同一条提醒按日期、时间和渠道去重。停机后补发最近 10 分钟内的提醒。
func (a *Service) Dispatch(now time.Time, send sender) error {
	ctx := context.Background()
	return errors.Join(a.dispatchRecords(ctx, now, send), a.dispatchCalendar(ctx, now, send))
}

func (a *Service) dispatchRecords(ctx context.Context, now time.Time, send sender) error {
	// 各子任务都要执行，局部错误计入本轮且不阻止后续队列。
	return errors.Join(tasks.DispatchFocus(a.DB, now), tasks.DispatchHabitAlerts(a.DB, now),
		tasks.DispatchAlerts(a.DB, now), a.dispatchChannels(ctx, now, send))
}

func (a *Service) dispatchChannels(ctx context.Context, now time.Time, send sender) error {
	var active bool
	if e := a.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM channels)").Scan(&active); e != nil || !active {
		return e
	}
	taskLoc, err := tasks.Location(a.DB)
	if err != nil {
		return err
	}
	if err := a.retireReminders(now, taskLoc); err != nil {
		return err
	}
	slots := make(map[string]string, 11)
	for n := 0; n <= 10; n++ {
		tick := now.Add(-time.Duration(n) * time.Minute)
		clock, day := tick.Format("15:04"), tick.Format(time.DateOnly)
		taskTick := tick.In(taskLoc)
		slots[clock] = day
		// 以两种日历时刻分别命中 by_reminder，其他类别继续使用电脑本地时间。
		_, e := a.DB.Exec(`INSERT OR IGNORE INTO deliveries(record,date,time,channel,state)
   SELECT r.id,d.date,r.time,c.kind,'queued'
   FROM (SELECT ?1 AS date,?2 AS clock,0 AS task UNION ALL SELECT ?3,?4,1) d
   CROSS JOIN records r `+countdownMeta+` CROSS JOIN channels c
   WHERE `+activeChannel+` AND r.remind=1 AND r.time=d.clock AND (r.kind='task')=d.task AND r.done=0 AND `+dueOnDay+`
    AND `+unchecked,
			day, clock, taskTick.Format(time.DateOnly), taskTick.Format("15:04"))
		if e != nil {
			return e
		}
	}
	if err := a.enqueueMilestones(slots); err != nil {
		return err
	}
	// 因改时区暂未到点的任务排在末尾，避免占满一批名额。实际到点与否仍按时间点判断。
	taskNow := now.In(taskLoc)
	query := `SELECT d.record,d.date,d.time,d.channel,d.attempts,r.kind FROM deliveries d
 JOIN records r ON r.id=d.record ` + reminderMeta + ` JOIN channels c ON c.kind=d.channel
 WHERE d.state='queued' AND d.next<=? AND ` + activeChannel + ` AND ` + eligibleReminder + `
 ORDER BY (r.kind='task' AND (d.date,d.time)>(?,?)),d.date,d.time LIMIT 32`
	// 整批读出再发送，避免网络等待占用唯一连接。
	jobs, e := storage.Query(a.DB, query, func(rows *sql.Rows, j *reminderJob) error {
		return rows.Scan(&j.id, &j.date, &j.clock, &j.channel, &j.attempt, &j.kind)
	}, now.Unix(), taskNow.Format(time.DateOnly), taskNow.Format("15:04"))
	if e != nil {
		return e
	}
	for _, j := range jobs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		due, parseErr := j.due(taskLoc)
		if j.kind == "task" && parseErr == nil && due.After(now) {
			// next 仅用于发送失败后的退避。下一轮重读时区，防止再次改区后错过重试。
			continue
		}
		// 前一条发送期间可能已暂停、改期或断开。发送前重读配置，避免使用旧凭据。
		if err := a.refreshReminder(&j); errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return err
		}
		state, reason := "expired", ""
		if parseErr == nil && now.Sub(due) <= 30*time.Minute {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			state, reason = a.deliver(j, send)
		}
		if e = a.finishDelivery(j, now, state, reason); e != nil {
			return e
		}
	}
	return nil
}

func (a *Service) refreshReminder(j *reminderJob) error {
	query := `SELECT c.config,r.title,coalesce(m.reminder_days,0),(` + ordinaryDue + `),` + milestoneLabel + ` FROM deliveries d
 JOIN records r ON r.id=d.record ` + reminderMeta + ` JOIN channels c ON c.kind=d.channel
 WHERE ` + activeChannel + ` AND d.record=? AND d.date=? AND d.time=? AND d.channel=? AND d.state='queued' AND ` + eligibleReminder
	var advance int
	var ordinary bool
	var label string
	err := a.DB.QueryRow(query, j.id, j.date, j.clock, j.channel).Scan(&j.raw, &j.title, &advance, &ordinary, &label)
	if err != nil {
		return err
	}
	if ordinary && advance > 0 {
		j.title += fmt.Sprintf("（还有 %d 天）", advance)
	} else if ordinary && label != "" {
		j.title += "（就是今天）"
	}
	if label != "" {
		j.title += " · " + label
	}
	return nil
}

func (a *Service) deliver(j reminderJob, send sender) (string, string) {
	c, err := a.channelConfig(j.channel, j.raw)
	if err != nil {
		return "failed", "无法读取通知配置，请使用原电脑账户或重新绑定"
	}
	label := records.PublicTitle(j.kind, j.title, "")
	// 已发出的请求等待本次回执，避免因停服中断而在下次启动时误重发。
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err = send(ctx, j.channel, c, "日序提醒 | "+j.clock+" "+label)
	if err == nil {
		return "sent", ""
	}
	state := "queued"
	if j.attempt >= 2 {
		state = "failed"
	}
	return state, deliveryFailure(j.channel, err)
}

// 错误详情与一次具体投递关联，重试成功时同事务清除，避免不同提醒串用。
func (a *Service) finishDelivery(j reminderJob, now time.Time, state, reason string) error {
	tx, err := a.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`UPDATE deliveries SET state=?,attempts=attempts+?,next=?
 WHERE record=? AND date=? AND time=? AND channel=? AND state='queued'`,
		state, state != "expired", now.Unix()+60*int64(j.attempt+1), j.id, j.date, j.clock, j.channel)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return err
	}
	key := fmt.Sprintf("delivery.error.%d.%s.%s.%s", j.id, j.date, j.clock, j.channel)
	if reason != "" {
		_, err = tx.Exec("INSERT OR REPLACE INTO prefs(key,value) VALUES(?,?)", key, reason)
	} else if j.attempt > 0 {
		_, err = tx.Exec("DELETE FROM prefs WHERE key=?", key)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
