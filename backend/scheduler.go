package backend

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"daybook/backend/internal/notify"
)

func (a *App) settings() (map[string]any, error) {
	rows, e := a.db.Query(`SELECT kind,coalesce((SELECT state FROM deliveries WHERE channel=kind ORDER BY date DESC,time DESC LIMIT 1),'ready') FROM channels`)
	if e != nil {
		return nil, e
	}
	channels := map[string]string{}
	for rows.Next() {
		var k, s string
		if e = rows.Scan(&k, &s); e != nil {
			rows.Close()
			return nil, e
		}
		channels[k] = s
	}
	rows.Close()
	return map[string]any{"channels": channels, "feed": a.pref("feed"), "pair": a.pref("pair")}, rows.Err()
}
func (a *App) scheduler() {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		if e := a.dispatch(time.Now(), notify.Send); e != nil {
			log.Println("提醒队列处理失败", e)
		}
		<-ticker.C
	}
}

type sender func(context.Context, string, notify.Config, string) error

// 同一条提醒按日期、时间和渠道去重。停机后补发最近 10 分钟内的提醒。
func (a *App) dispatch(now time.Time, send sender) error {
	var active bool
	if e := a.db.QueryRow("SELECT EXISTS(SELECT 1 FROM channels)").Scan(&active); e != nil || !active {
		return e
	}
	for n := 0; n <= 10; n++ {
		tick := now.Add(-time.Duration(n) * time.Minute)
		_, e := a.db.Exec(`INSERT OR IGNORE INTO deliveries(record,date,time,channel,state)
   SELECT r.id,?1,r.time,c.kind,'queued' FROM records r CROSS JOIN channels c
   WHERE r.remind=1 AND r.time=?2 AND r.done=0 AND (r.date=?1 OR (r.kind='habit' AND r.date<=?1))
    AND NOT EXISTS(SELECT 1 FROM checks WHERE record=r.id AND date=?1)`, tick.Format(time.DateOnly), tick.Format("15:04"))
		if e != nil {
			return e
		}
	}
	rows, e := a.db.Query(`SELECT d.record,d.date,d.time,d.channel,d.attempts,c.config,r.kind,r.title FROM deliveries d
 JOIN records r ON r.id=d.record JOIN channels c ON c.kind=d.channel
 WHERE d.state='queued' AND d.next<=? AND r.remind=1 AND r.done=0 AND r.time=d.time
 AND (r.date=d.date OR (r.kind='habit' AND r.date<=d.date))
 AND NOT EXISTS(SELECT 1 FROM checks WHERE record=d.record AND date=d.date)
 ORDER BY d.date,d.time LIMIT 32`, now.Unix())
	if e != nil {
		return e
	}
	type job struct {
		id                   int64
		date, clock, channel string
		attempt              int
		raw, kind, title     string
	}
	var jobs []job
	for rows.Next() {
		var j job
		if e = rows.Scan(&j.id, &j.date, &j.clock, &j.channel, &j.attempt, &j.raw, &j.kind, &j.title); e != nil {
			rows.Close()
			return e
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	for _, j := range jobs {
		var c notify.Config
		data, decodeErr := readConfig(j.raw)
		if decodeErr == nil {
			decodeErr = json.Unmarshal(data, &c)
		}
		label := kinds[j.kind]
		if j.kind == "task" || j.kind == "habit" || j.kind == "count" {
			label += " · " + j.title
		}
		state := "sent"
		due, _ := time.ParseInLocation("2006-01-02 15:04", j.date+" "+j.clock, time.Local)
		if decodeErr != nil {
			state = "failed"
		} else if now.Sub(due) > 30*time.Minute {
			state = "expired"
		} else if send(context.Background(), j.channel, c, "日序提醒 | "+j.clock+" "+label) != nil {
			state = "queued"
			if j.attempt >= 2 {
				state = "failed"
			}
		}
		_, e = a.db.Exec(`UPDATE deliveries SET state=?,attempts=attempts+1,next=? WHERE record=? AND date=? AND time=? AND channel=?`, state, now.Unix()+60*int64(j.attempt+1), j.id, j.date, j.clock, j.channel)
		if e != nil {
			return e
		}
	}
	return nil
}
