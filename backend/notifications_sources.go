package backend

import (
	"database/sql"
	"fmt"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/finance"
	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
)

func notificationState(raw string) string {
	switch raw {
	case "queued", "pending":
		return "pending"
	case "processing", "sending":
		return "sending"
	case "sent", "failed", "expired", "cancelled":
		return raw
	default:
		return "unknown"
	}
}

func taskNotifications(tx *sql.Tx) ([]notification, error) {
	return storage.Query(tx, `SELECT a.id,a.revision,a.record_id,r.title,m.status,m.version,a.state,a.is_read,
 CASE WHEN a.dirty THEN 0 WHEN a.state='sent' AND a.sent_at>0 THEN a.sent_at ELSE a.fire_at END
 FROM task_alerts a JOIN records r ON r.id=a.record_id JOIN task_meta m ON m.record_id=a.record_id
 WHERE a.enabled=1 AND a.dismissed=0 AND m.deleted_at IS NULL AND m.archived_at IS NULL
 ORDER BY a.id DESC`, func(rows *sql.Rows, n *notification) error {
		var status string
		if err := rows.Scan(&n.AlertID, &n.AlertRevision, &n.TaskID, &n.Title, &status, &n.TaskVersion, &n.State, &n.Read, &n.At); err != nil {
			return err
		}
		n.State = notificationState(n.State)
		n.ID = fmt.Sprintf("task:%d:%d:%s", n.AlertID, n.At, n.State)
		n.Module, n.Route, n.Detail = "task", "task", "任务站内提醒"
		if status == "done" {
			n.TaskVersion = 0
			n.Detail = "任务已完成"
		}
		n.Pending = n.TaskVersion > 0 && n.State == "sent"
		return nil
	})
}

func habitNotifications(tx *sql.Tx) ([]notification, error) {
	return storage.Query(tx, `SELECT n.id,n.record_id,r.title,n.date,n.fire_at,n.state,h.archived_at IS NOT NULL
 FROM habit_notices n JOIN records r ON r.id=n.record_id JOIN habit_meta h ON h.record_id=n.record_id
 WHERE h.deleted_at IS NULL AND n.state<>'dismissed' ORDER BY n.id DESC`, func(rows *sql.Rows, n *notification) error {
		var state string
		if err := rows.Scan(&n.habitNotice, &n.HabitID, &n.Title, &n.Date, &n.At, &state, &n.Archived); err != nil {
			return err
		}
		n.Module, n.State, n.Detail = "habit", "sent", "习惯提醒 · "+n.Date
		n.Read = state != "unread"
		if state == "cancelled" {
			n.State = "cancelled"
		}
		n.ID = fmt.Sprintf("habit:%d:%d:%s", n.habitNotice, n.At, n.State)
		n.Route = fmt.Sprintf("habit/%d", n.HabitID)
		return nil
	})
}

func deliveryNotifications(tx *sql.Tx) ([]notification, error) {
	loc, err := tasks.Location(tx)
	if err != nil {
		return nil, err
	}
	return storage.Query(tx, `SELECT d.record,d.date,d.time,d.channel,d.state,d.attempts,d.next,r.kind,r.title,
 CASE WHEN m.status<>'done' AND m.archived_at IS NULL THEN m.version ELSE 0 END,
 m.archived_at IS NOT NULL OR coalesce(c.archived,0)
 FROM deliveries d JOIN records r ON r.id=d.record LEFT JOIN task_meta m ON m.record_id=r.id
 LEFT JOIN habit_meta h ON h.record_id=r.id AND r.kind='habit'
 LEFT JOIN countdown_meta c ON c.record_id=r.id AND r.kind='count'
 WHERE m.deleted_at IS NULL AND h.deleted_at IS NULL ORDER BY d.date DESC,d.time DESC,d.record DESC,d.channel`, func(rows *sql.Rows, n *notification) error {
		var id int64
		var day, clock, kind, title string
		if err := rows.Scan(&id, &day, &clock, &n.Channel, &n.State, &n.Attempts, &n.RetryAt, &kind, &title, &n.TaskVersion, &n.Archived); err != nil {
			return err
		}
		n.State = notificationState(n.State)
		n.ID = fmt.Sprintf("delivery:%d:%s:%s:%s:%s", id, day, clock, n.Channel, n.State)
		n.Title = records.PublicTitle(kind, title, "")
		n.Detail, n.Module, n.Route = "外部渠道提醒 · "+day+" "+clock, "system", "settings/notifications"
		zone := time.Local
		switch kind {
		case "task":
			n.Module, n.Route, n.TaskID, zone = "task", "task", id, loc
		case "habit":
			n.Module, n.Route, n.HabitID = "habit", fmt.Sprintf("habit/%d", id), id
		case "count":
			n.Module, n.Route, n.CountdownID = "countdown", "count", id
			if n.Archived {
				n.Title, n.Route, n.CountdownID = "原倒数日已归档", "", 0
			}
		case "note":
			n.Module, n.Route, n.NoteID = "note", "note", id
		}
		if t, err := tasks.TimePoint(day, clock, zone); err == nil {
			n.At = t.Unix()
		}
		return nil
	})
}

func calendarNotifications(tx *sql.Tx) ([]notification, error) {
	prefs, err := calendar.GetPreferences(tx)
	if err != nil {
		return nil, err
	}
	zone, err := calendar.Zone(prefs.Timezone)
	if err != nil {
		return nil, err
	}
	var instance string
	if err := tx.QueryRow("SELECT value FROM prefs WHERE key='tasks.instance'").Scan(&instance); err != nil {
		return nil, err
	}
	return storage.Query(tx, `SELECT d.event_id,d.original_key,d.rule_id,d.channel,d.fire_at,d.state,d.attempts,d.next_at,
 coalesce(json_extract(x.override_fields,'$.title'),e.title),coalesce(nullif(x.actual_start_date,''),e.start_date),
 CASE WHEN x.action IS NOT NULL THEN x.actual_start_at ELSE e.start_at END,e.start_time,e.tzid,x.action IS NOT NULL,
 e.deleted_at IS NOT NULL OR coalesce(x.action='cancel',0) OR c.archived_at IS NOT NULL
 FROM calendar_deliveries d JOIN calendar_events e ON e.id=d.event_id
 LEFT JOIN calendar_event_exceptions x ON x.event_id=d.event_id AND x.original_key=d.original_key
 JOIN calendars c ON c.id=coalesce(json_extract(x.override_fields,'$.calendarId'),e.calendar_id)
 ORDER BY d.fire_at DESC,d.rowid DESC`, func(rows *sql.Rows, n *notification) error {
		var rule int64
		var start sql.NullInt64
		var clock, tz string
		var overridden bool
		if err := rows.Scan(&n.EventID, &n.OriginalKey, &rule, &n.Channel, &n.At, &n.State, &n.Attempts, &n.RetryAt, &n.Title, &n.Date, &start, &clock, &tz, &overridden, &n.Archived); err != nil {
			return err
		}
		n.State = notificationState(n.State)
		n.ID = fmt.Sprintf("event:%d:%s:%d:%s:%d:%s", n.EventID, n.OriginalKey, rule, n.Channel, n.At, n.State)
		n.Module, n.Detail = "calendar", "日历渠道提醒"
		if n.Archived {
			n.Title = "原日程已移除或归档"
			n.EventID = 0
			return nil
		}
		if !overridden && n.OriginalKey != "single" {
			n.Date = n.OriginalKey
			if loc, err := calendar.Zone(tz); err == nil {
				if value, err := tasks.TimePoint(n.Date, clock, loc); err == nil {
					n.Date = value.In(zone).Format(time.DateOnly)
				}
			}
		} else if start.Valid {
			n.Date = time.Unix(start.Int64, 0).In(zone).Format(time.DateOnly)
		}
		n.Route = fmt.Sprintf("calendar/day/%s/event/%s/%d/%s", n.Date, instance, n.EventID, n.OriginalKey)
		return nil
	})
}

func automationNotifications(tx *sql.Tx) ([]notification, error) {
	return storage.Query(tx, `SELECT id,template,at,state,message,error,channel,attempts,next_at FROM automation_runs
 WHERE state<>'skipped' ORDER BY id DESC LIMIT 200`, func(rows *sql.Rows, n *notification) error {
		var id int64
		var template, problem string
		if err := rows.Scan(&id, &template, &n.At, &n.State, &n.Detail, &problem, &n.Channel, &n.Attempts, &n.RetryAt); err != nil {
			return err
		}
		n.State = notificationState(n.State)
		n.ID = fmt.Sprintf("automation:%d:%s", id, n.State)
		// 同一运行行会被重试覆盖，最终失败必须独立于上次失败的已读、延后与删除。
		if n.State == "failed" && n.Attempts > 1 {
			n.ID += fmt.Sprintf(":%d", n.Attempts)
		}
		n.Module, n.Title, n.Route = "automation", "自动化通知", "notifications/rules"
		if spec := automationSpec(template); spec != nil {
			n.Title = spec.Title
		}
		if template == "monthly" || template == "subscription" {
			n.Detail, n.Route = "请在账本中核对财务信息", "ledger"
		}
		if problem != "" {
			n.Detail += " 请核对规则执行历史。"
		}
		return nil
	})
}

func (a *App) notificationSnapshots(instance string, now time.Time) []notification {
	var out []notification
	if finance.Ready(a.db) {
		s, err := finance.StateAt(a.db, now)
		if err != nil {
			out = append(out, notification{ID: "finance:error:" + now.Format(time.DateOnly), Module: "finance", Title: "财务提醒暂不可用", Detail: "请检查账本状态", Route: "ledger", State: "failed", At: now.Truncate(time.Hour).Unix()})
		} else if len(s.Alerts) > 0 {
			detail := "请在账本中核对"
			if !s.Settings.Privacy {
				detail = fmt.Sprintf("有 %d 条财务提醒，请在账本中核对", len(s.Alerts))
			}
			zone, err := time.LoadLocation(s.Settings.Timezone)
			if err != nil {
				zone = time.Local
			}
			start, _ := time.ParseInLocation(time.DateOnly, s.Today, zone)
			out = append(out, notification{ID: "finance:" + s.Today, Module: "finance", Title: "财务提醒 · " + s.Today, Detail: detail, Route: "ledger", State: "sent", Pending: true, Date: s.Today, At: start.Unix()})
		}
	}
	if a.jobs != nil {
		names := map[string]string{"reminders": "普通提醒", "calendar": "日历提醒", "finance": "财务计划", "knowledgeBackup": "知识库备份", "wechatConnection": "微信连接", "wechatMessages": "微信消息", "automation": "自动化规则"}
		for _, j := range a.jobs.Snapshot() {
			if j.ConsecutiveFailures == 0 || j.LastFailure == nil {
				continue
			}
			n := notification{ID: fmt.Sprintf("job:%s:%d", j.Name, j.LastFailure.UnixNano()), At: j.LastFailure.Unix(), Module: "system", Route: "settings/system", Title: names[j.Name] + "异常", State: "failed", Detail: fmt.Sprintf("连续失败 %d 次 · %s", j.ConsecutiveFailures, j.ErrorCode)}
			if j.Name == "knowledgeBackup" {
				n.Module, n.Route = "backup", "settings/data"
			}
			out = append(out, n)
		}
	}
	if a.assistant == nil {
		return out
	}
	for _, w := range a.assistant.WechatNotices(instance, now) {
		n := notification{ID: "wechat:" + w.Key, Module: "wechat", Title: "微信助手执行结果", At: w.At, Route: "settings/wechat", Channel: "local", State: "unknown", Detail: "结果未知，请核对业务记录"}
		switch w.State {
		case "succeeded":
			n.State, n.Detail = "sent", "业务已执行"
		case "processing":
			n.State, n.Detail = "sending", "消息处理中"
		case "failed", "forbidden":
			n.State, n.Detail = "failed", "业务未完成，请核对记录和授权"
		case "partial":
			n.Detail = "业务部分完成，请逐项核对"
		case "waiting_confirmation", "waiting_input":
			n.State, n.Detail, n.Pending = "sent", "待确认或补充信息", true
		case "cancelled":
			n.State, n.Detail = "cancelled", "操作已取消"
		case "expired":
			n.State, n.Detail = "expired", "操作已过期"
		}
		if w.ReplyFailed {
			n.State = "failed"
			n.Detail += "。微信回复失败，请勿重复执行"
		}
		out = append(out, n)
	}
	return out
}
