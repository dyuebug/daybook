package reminders

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
)

// 调度与状态展示共用资格判断。已终结的发送仍作为历史保留。
const eligibleReminder = `r.remind=1 AND r.done=0 AND r.time=d.time
 AND (r.date=d.date OR (r.kind='habit' AND r.date<=d.date))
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
 AND NOT EXISTS(SELECT 1 FROM records r WHERE r.id=d.record AND `+eligibleReminder+`)`,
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
	for n := 0; n <= 10; n++ {
		tick := now.Add(-time.Duration(n) * time.Minute)
		_, e := a.DB.Exec(`INSERT OR IGNORE INTO deliveries(record,date,time,channel,state)
   SELECT r.id,?1,r.time,c.kind,'queued' FROM records r CROSS JOIN channels c
   WHERE r.remind=1 AND r.time=?2 AND r.done=0 AND (r.date=?1 OR (r.kind='habit' AND r.date<=?1))
    AND NOT EXISTS(SELECT 1 FROM checks WHERE record=r.id AND date=?1)`, tick.Format(time.DateOnly), tick.Format("15:04"))
		if e != nil {
			return e
		}
	}
	const query = `SELECT d.record,d.date,d.time,d.channel,d.attempts,c.config,r.kind,r.title FROM deliveries d
 JOIN records r ON r.id=d.record JOIN channels c ON c.kind=d.channel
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
		state, reason := a.deliver(j, now, send)
		if e = a.finishDelivery(j, now, state, reason); e != nil {
			return e
		}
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
