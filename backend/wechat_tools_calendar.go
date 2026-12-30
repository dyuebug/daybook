package backend

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"daybook/backend/internal/agent"
	"daybook/backend/internal/calendar"
	"daybook/backend/internal/tasks"
)

// 任务沿用全渠道提醒；日程提醒只使用已绑定的微信。快照不持久化渠道配置正文。
func wechatReminderTargets(tx *sql.Tx, s *agent.PlanStep, wechatOnly bool) (string, error) {
	rows, err := tx.Query("SELECT kind,config FROM channels WHERE ?=0 OR kind='wechat' ORDER BY kind", wechatOnly)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var names []string
	snapshot := sha256.New()
	for rows.Next() {
		var name, config string
		if err = rows.Scan(&name, &config); err != nil {
			return "", err
		}
		names = append(names, name)
		fmt.Fprintf(snapshot, "%q:%q\n", name, config)
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	s.Binding += fmt.Sprintf("/%x", snapshot.Sum(nil))
	if len(names) == 0 {
		if wechatOnly {
			return "（尚未启用微信通知，当前无法设置）", nil
		}
		return "（当前无外发渠道）", nil
	}
	return "（外发至 " + strings.Join(names, "、") + "）", nil
}

func wechatEventFields(tx *sql.Tx, p agent.Args) (calendar.EventFields, error) {
	var e calendar.EventFields
	prefs, err := calendar.GetPreferences(tx)
	if err != nil {
		return e, err
	}
	loc, err := calendar.Zone(prefs.Timezone)
	if err != nil {
		return e, err
	}
	start, err := tasks.TimePoint(p.Date, p.Time, loc)
	if err != nil {
		return e, agent.ErrInput
	}
	end := start.Add(time.Duration(prefs.DefaultMinutes) * time.Minute)
	// Local 不是可持久化的时区标识。单次事件用等价 UTC 瞬间保存，展示仍按偏好时区。
	if prefs.Timezone == "Local" {
		start, end, prefs.Timezone = start.UTC(), end.UTC(), "UTC"
	}
	e = calendar.EventFields{CalendarID: prefs.DefaultCalendarID, Title: p.Title, Busy: true, Timing: calendar.Timing{
		Timezone: prefs.Timezone, StartDate: start.Format(time.DateOnly), StartTime: start.Format("15:04"), EndDate: end.Format(time.DateOnly), EndTime: end.Format("15:04"),
	}}
	err = e.Validate(tx)
	return e, err
}

func prepareWechatEvent(tx *sql.Tx, s *agent.PlanStep, now time.Time) error {
	p := s.Args
	e, err := wechatEventFields(tx, p)
	if err != nil {
		return err
	}
	s.Binding += fmt.Sprintf("/%s/%s/%d/%d", e.CalendarID, e.Timezone, *e.StartAt, *e.EndAt)
	if s.Tool == "calendar.create" {
		prefs, err := calendar.GetPreferences(tx)
		if err != nil {
			return err
		}
		loc, err := calendar.Zone(prefs.Timezone)
		if err != nil {
			return err
		}
		end := time.Unix(*e.EndAt, 0).In(loc)
		s.Preview = fmt.Sprintf("%s %s 至 %s · %s · 日程「%s」", p.Date, p.Time, end.Format("2006-01-02 15:04"), prefs.Timezone, p.Title)
		return nil
	}
	if p.OriginRequest == "" || p.Minutes < 0 || p.Minutes > 43200 || *e.StartAt-int64(p.Minutes)*60 <= now.Unix() {
		return agent.ErrInput
	}
	channels, err := wechatReminderTargets(tx, s, true)
	if err != nil {
		return err
	}
	s.Preview = fmt.Sprintf("「%s」提前 %d 分钟提醒%s", p.Title, p.Minutes, channels)
	return nil
}

func writeWechatEvent(ctx context.Context, tx *sql.Tx, s agent.PlanStep, instance, request string) (string, error) {
	p := s.Args
	e, err := wechatEventFields(tx, p)
	if err != nil {
		return "", err
	}
	op := "events/create"
	var raw []byte
	if s.Tool == "calendar.create" {
		raw, err = json.Marshal(struct {
			Instance  string `json:"instance"`
			RequestID string `json:"requestId"`
			calendar.EventFields
		}{instance, request, e})
	} else {
		// 只允许对同一计划刚创建的原件加规则，避免替换用户已有提醒。
		var id string
		err = tx.QueryRowContext(ctx, `SELECT result_id FROM calendar_requests WHERE instance=? AND request_id=?
    AND operation='events/create' AND result_version=1`, instance, p.OriginRequest).Scan(&id)
		if err != nil {
			return "", err
		}
		event, err := calendar.Detail(tx, id)
		if err != nil {
			return "", err
		}
		if event.Version != 1 || event.CalendarID != e.CalendarID || event.Title != e.Title || event.Rule.Frequency != "none" || event.AllDay ||
			*event.StartAt != *e.StartAt || *event.EndAt != *e.EndAt {
			return "", agent.ErrConflict
		}
		op = "reminders"
		raw, err = json.Marshal(map[string]any{"instance": instance, "requestId": request, "id": id, "version": event.Version, "occurrenceId": "single",
			"rules": []calendar.ReminderRule{{Value: p.Minutes, Unit: "minute", Channel: "wechat"}}})
		if err != nil {
			return "", err
		}
	}
	if err != nil {
		return "", err
	}
	receipt, err := calendar.WriteTx(ctx, tx, op == "reminders", op, raw)
	if err != nil {
		return "", err
	}
	if s.Tool == "calendar.create" {
		return fmt.Sprintf("已创建日程 #%s · %s %s", receipt.ID, p.Date, p.Time), nil
	}
	return fmt.Sprintf("已为日程 #%s 设置提前 %d 分钟微信提醒", receipt.ID, p.Minutes), nil
}

// 不使用混合投影，避免只授权日历时泄露任务、健康或财务数据。
func wechatEvents(ctx context.Context, tx *sql.Tx, p agent.Args) (string, error) {
	prefs, err := calendar.GetPreferences(tx)
	if err != nil {
		return "", err
	}
	w, err := calendar.NewWindow(p.From, aiDate(p.To, 1), prefs.Timezone)
	if err != nil {
		return "", err
	}
	candidates, err := calendar.Candidates(ctx, tx, w, nil)
	if err != nil {
		return "", err
	}
	var lines []string
	for _, e := range candidates {
		items, err := e.Occurrences(ctx, w, 512)
		if err != nil {
			return "", err
		}
		for _, item := range items {
			title := e.Title
			if item.Override != nil {
				title = item.Override.Title
			}
			when := item.StartDate + " 全天"
			if !item.AllDay {
				when = time.Unix(*item.StartAt, 0).In(w.Location).Format("2006-01-02 15:04")
			}
			lines = append(lines, when+" · "+title)
			if len(lines) > 10000 {
				return "", calendar.ErrLimit
			}
		}
	}
	if len(lines) == 0 {
		return "没有符合条件的日程。", nil
	}
	sort.Strings(lines)
	return agentLines(lines), nil
}
