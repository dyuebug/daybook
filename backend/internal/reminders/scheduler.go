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
	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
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
const dueOnDay = `CASE WHEN r.kind='count' THEN
 coalesce(m.archived,0)=0 AND daybook_count_due(r.date,d.date,coalesce(m.repeat_type,'none'),
 coalesce(m.repeat_interval,1),coalesce(m.reminder_days,0))
 ELSE r.date=d.date OR (r.kind='habit' AND r.date<=d.date) END`
const ordinaryDue = `r.remind=1 AND r.time=d.time AND ` + dueOnDay
const eligibleReminder = `r.done=0 AND ((` + ordinaryDue + `) OR (` + milestoneLabel + `)!='')
 AND NOT EXISTS(SELECT 1 FROM checks WHERE record=d.record AND date=d.date)`

// Run 启动时立即补发，之后每 20 秒检查一次。服务关闭后停止轮询。
func (a *Service) Run(ctx context.Context, send sender) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		if e := a.Dispatch(time.Now(), send); e != nil {
			log.Println("提醒队列处理失败", e)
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

// 只清理已超出重试窗口的失效项，窗口内撤销完成仍可重试。
func (a *Service) retireReminders(now time.Time) error {
	cutoff := now.Add(-30 * time.Minute)
	_, err := a.DB.Exec(`UPDATE deliveries AS d SET state='cancelled'
 WHERE d.state='queued' AND (d.date,d.time)<(?,?)
 AND NOT EXISTS(SELECT 1 FROM records r `+reminderMeta+` WHERE r.id=d.record AND `+eligibleReminder+`)`,
		cutoff.Format(time.DateOnly), cutoff.Format("15:04"))
	return err
}

// 同一条提醒按日期、时间和渠道去重。停机后补发最近 10 分钟内的提醒。
func (a *Service) Dispatch(now time.Time, send sender) error {
	var active bool
	if e := a.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM channels)").Scan(&active); e != nil || !active {
		return e
	}
	if err := a.retireReminders(now); err != nil {
		return err
	}
	slots := make(map[string]string, 11)
	for n := 0; n <= 10; n++ {
		tick := now.Add(-time.Duration(n) * time.Minute)
		clock, day := tick.Format("15:04"), tick.Format(time.DateOnly)
		slots[clock] = day
		_, e := a.DB.Exec(`INSERT OR IGNORE INTO deliveries(record,date,time,channel,state)
   SELECT r.id,?1,r.time,c.kind,'queued' FROM records r `+countdownMeta+`
   CROSS JOIN (SELECT ?1 AS date) d CROSS JOIN channels c
   WHERE r.remind=1 AND r.time=?2 AND r.done=0 AND `+dueOnDay+`
    AND NOT EXISTS(SELECT 1 FROM checks WHERE record=r.id AND date=?1)`, day, clock)
		if e != nil {
			return e
		}
	}
	if err := a.enqueueMilestones(slots); err != nil {
		return err
	}
	const query = `SELECT d.record,d.date,d.time,d.channel,d.attempts,c.config,r.kind,r.title FROM deliveries d
 JOIN records r ON r.id=d.record ` + reminderMeta + ` JOIN channels c ON c.kind=d.channel
 WHERE d.state='queued' AND d.next<=? AND ` + eligibleReminder + `
 ORDER BY d.date,d.time LIMIT 32`
	// 整批读出再发送，避免网络等待占用唯一连接。
	jobs, e := storage.Query(a.DB, query, func(rows *sql.Rows, j *reminderJob) error {
		return rows.Scan(&j.id, &j.date, &j.clock, &j.channel, &j.attempt, &j.raw, &j.kind, &j.title)
	}, now.Unix())
	if e != nil {
		return e
	}
	for _, j := range jobs {
		if j.kind == "count" {
			// 同批前一条网络发送期间，用户可能已经归档、改期或关闭了提醒。
			if err := a.refreshCountdown(&j); errors.Is(err, sql.ErrNoRows) {
				continue
			} else if err != nil {
				return err
			}
		}
		state, reason := a.deliver(j, now, send)
		if e = a.finishDelivery(j, now, state, reason); e != nil {
			return e
		}
	}
	return nil
}

func (a *Service) refreshCountdown(j *reminderJob) error {
	const query = `SELECT r.title,coalesce(m.reminder_days,0),(` + ordinaryDue + `),` + milestoneLabel + ` FROM deliveries d
 JOIN records r ON r.id=d.record ` + reminderMeta + `
 WHERE d.record=? AND d.date=? AND d.time=? AND d.channel=? AND d.state='queued' AND ` + eligibleReminder
	var advance int
	var ordinary bool
	var label string
	err := a.DB.QueryRow(query, j.id, j.date, j.clock, j.channel).Scan(&j.title, &advance, &ordinary, &label)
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

func (a *Service) deliver(j reminderJob, now time.Time, send sender) (string, string) {
	due, err := time.ParseInLocation("2006-01-02 15:04", j.date+" "+j.clock, time.Local)
	if err != nil || now.Sub(due) > 30*time.Minute {
		return "expired", ""
	}
	c, err := a.channelConfig(j.channel, j.raw)
	if err != nil {
		return "failed", "无法读取通知配置，请使用原电脑账户或重新绑定"
	}
	label := records.PublicTitle(j.kind, j.title, "")
	err = send(context.Background(), j.channel, c, "日序提醒 | "+j.clock+" "+label)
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
