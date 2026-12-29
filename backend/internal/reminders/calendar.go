package reminders

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/storage"
)

type calendarJob struct {
	row                          int64
	attempt                      int
	channel, config, text, lease string
}

// 读取有限窗口的系列及移入例外。释放唯一连接后展开实例，入队再检查版本和规则。
func (a *Service) enqueueCalendar(ctx context.Context, now time.Time) error {
	tx, err := a.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rules, err := calendar.ActiveReminders(tx, "")
	if err != nil || len(rules) == 0 {
		return err
	}
	byID := map[string][]calendar.Reminder{}
	for _, r := range rules {
		byID[r.EventID] = append(byID[r.EventID], r)
	}
	p, err := calendar.GetPreferences(tx)
	if err != nil {
		return err
	}
	// 最长提前 30 天，两侧留出跨时区、夏令时及整日跳变的余量。
	utc := now.UTC()
	w, err := calendar.NewWindow(utc.AddDate(0, 0, -2).Format(time.DateOnly), utc.AddDate(0, 0, 33).Format(time.DateOnly), "UTC")
	if err != nil {
		return err
	}
	events, err := calendar.ReminderCandidates(ctx, tx, w)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	for _, e := range events {
		occurrences, err := e.Occurrences(ctx, w, 10000)
		if err != nil {
			return err
		}
		for _, o := range occurrences {
			for _, r := range byID[e.ID] {
				at, err := r.Fire(o.Timing, p.Timezone)
				if err != nil {
					return err
				}
				if at.Unix() < r.ActiveFrom || at.After(now) || now.Sub(at) > 10*time.Minute {
					continue
				}
				// 同一渠道同一实例的两个提前量碰巧落在同一秒也只投递一次。
				_, err = a.DB.ExecContext(ctx, `INSERT INTO calendar_deliveries(event_id,original_key,rule_id,channel,fire_at,event_version,state)
 SELECT ?1,?2,?3,?4,?5,?6,'queued' FROM calendar_events e JOIN calendar_event_reminders r ON r.event_id=e.id
 JOIN calendars cal ON cal.id=e.calendar_id JOIN channels c ON c.kind=r.channel
 WHERE e.id=?1 AND e.version=?6 AND e.deleted_at IS NULL AND cal.archived_at IS NULL AND `+activeChannel+`
 AND r.id=?3 AND r.enabled=1 AND r.active_from<=?5 AND r.channel=?4 AND NOT EXISTS(
 SELECT 1 FROM calendar_deliveries WHERE event_id=?1 AND original_key=?2 AND channel=?4 AND fire_at=?5 AND state!='cancelled')
 ON CONFLICT DO UPDATE SET state='queued',event_version=excluded.event_version WHERE state='cancelled' AND attempts<3`, e.ID, o.Key, r.ID, r.Channel, at.Unix(), e.Version)
				if err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (a *Service) dispatchCalendar(run context.Context, now time.Time, send sender) error {
	// 已经发出的网络请求没有可靠回执时不自动重发。
	if _, err := a.DB.Exec("UPDATE calendar_deliveries SET state='unknown' WHERE state='sending' AND lease_until<=?", now.Unix()); err != nil {
		return err
	}
	if _, err := a.DB.Exec("UPDATE calendar_deliveries SET state='expired' WHERE state='queued' AND fire_at<?", now.Add(-30*time.Minute).Unix()); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(run, 10*time.Second)
	defer cancel()
	scanErr := a.enqueueCalendar(ctx, now)
	rows, err := storage.Query(a.DB, `SELECT d.rowid FROM calendar_deliveries d JOIN channels c ON c.kind=d.channel
 WHERE d.state='queued' AND d.next_at<=? AND d.fire_at<=? AND `+activeChannel+`
 ORDER BY max(d.next_at,d.fire_at),d.rowid LIMIT 16`, func(rows *sql.Rows, row *int64) error { return rows.Scan(row) }, now.Unix(), now.Unix())
	if err != nil {
		return err
	}
	started := time.Now()
	for _, id := range rows {
		if run.Err() != nil {
			return nil
		}
		tick := now.Add(time.Since(started))
		j, err := a.claimCalendar(id, tick)
		if err != nil {
			return err
		}
		if j.lease == "" {
			continue
		}
		state := a.sendCalendar(run, j, send)
		if err = a.finishCalendar(j, tick, state); err != nil {
			return err
		}
	}
	return scanErr
}

func (a *Service) finishCalendar(j calendarJob, tick time.Time, state string) error {
	tx, err := a.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`UPDATE calendar_deliveries SET state=?,next_at=?,lease_id='',lease_until=0
 WHERE rowid=? AND state='sending' AND lease_id=?`, state, tick.Unix()+60*int64(j.attempt+1), j.row, j.lease)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return err
	}
	// 网络请求期间可能已有改期、删除或解绑。失败回执不可复活失效任务。
	if state == "queued" {
		if err = calendar.RecheckReminder(context.Background(), tx, j.row); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (a *Service) claimCalendar(row int64, now time.Time) (calendarJob, error) {
	var j calendarJob
	tx, err := a.DB.Begin()
	if err != nil {
		return j, err
	}
	defer tx.Rollback()
	err = tx.QueryRow(`SELECT d.channel,c.config,d.attempts FROM calendar_deliveries d JOIN channels c ON c.kind=d.channel
 WHERE `+activeChannel+` AND d.rowid=? AND d.state='queued' AND d.next_at<=? AND d.fire_at BETWEEN ? AND ?`, row, now.Unix(), now.Unix()-1800, now.Unix()).Scan(&j.channel, &j.config, &j.attempt)
	if err == sql.ErrNoRows {
		return j, nil
	}
	if err != nil {
		return j, err
	}
	f, version, err := calendar.CheckReminder(context.Background(), tx, row)
	if errors.Is(err, calendar.ErrNotFound) || errors.Is(err, calendar.ErrInvalid) {
		if _, err = tx.Exec("UPDATE calendar_deliveries SET state='cancelled' WHERE rowid=? AND state='queued'", row); err != nil {
			return j, err
		}
		return j, tx.Commit()
	}
	if err != nil {
		return j, err
	}
	when := f.StartDate + " 全天"
	if !f.AllDay {
		when = f.StartDate + " " + f.StartTime + " " + f.Timezone
	}
	j.text = "日序日程提醒 | " + when + " " + f.Title
	j.row, j.lease = row, rand.Text()
	result, err := tx.Exec(`UPDATE calendar_deliveries SET state='sending',attempts=attempts+1,event_version=?,lease_id=?,lease_until=?
 WHERE rowid=? AND state='queued'`, version, j.lease, now.Unix()+60, row)
	if err != nil {
		return calendarJob{}, err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return calendarJob{}, err
	}
	return j, tx.Commit()
}

func (a *Service) sendCalendar(run context.Context, j calendarJob, send sender) string {
	config, err := a.channelConfig(j.channel, j.config)
	if err != nil {
		return "failed"
	}
	ctx, cancel := context.WithTimeout(run, 15*time.Second)
	defer cancel()
	err = send(ctx, j.channel, config, j.text)
	if err == nil {
		return "sent"
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "unknown"
	}
	if j.attempt >= 2 {
		return "failed"
	}
	return "queued"
}
