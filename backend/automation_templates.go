package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/finance"
	"daybook/backend/internal/tasks"
)

type automationTemplate struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Condition string `json:"condition"`
	Period    string `json:"period"`
	grants    []string
}

var automationTemplates = []automationTemplate{
	{"morning", "每日晨间简报", "今日开始或到期的未完成任务数、原生日程数", "daily", []string{"task", "calendar"}},
	{"evening", "每日晚间总结", "今日完成任务数、实际专注分钟", "daily", []string{"task", "focus"}},
	{"weekly", "每周效率报告", "周一汇总上周完成任务数与实际专注分钟", "weekly", []string{"task", "focus"}},
	{"monthly", "每月财务摘要", "每月 1 日统计上个自然月的收支笔数，隐私模式隐藏明细", "monthly", []string{"finance"}},
	{"tasks", "今日未完成任务提醒", "今日开始或到期且未完成", "daily", []string{"task"}},
	{"drink", "饮水未达标提醒", "当日已饮水量低于个人目标", "daily", []string{"drink"}},
	{"habit", "习惯未完成提醒", "今日应打卡且尚未达标", "daily", []string{"habit"}},
	{"meeting", "次日重要会议提醒", "次日原生日程标题含「重要」且含「会」或 meeting", "daily", []string{"calendar"}},
	{"subscription", "订阅到期提醒", "有效且未暂停的订阅恰好在指定天数后到期", "daily", []string{"finance"}},
	{"countdown", "重要倒数日提醒", "置顶且未归档的倒数日恰好在指定天数后发生", "daily", []string{"countdown"}},
	{"backup", "备份失败提醒", "本次启动后知识库自动备份仍有未恢复的失败", "daily", nil},
}

func automationSpec(id string) *automationTemplate {
	for i := range automationTemplates {
		if automationTemplates[i].ID == id {
			return &automationTemplates[i]
		}
	}
	return nil
}

// 只读取聚合结果，不访问模型、触发账本迁移或保存正文。空字符串表示条件未命中。
func (a *App) automationMessage(ctx context.Context, r automationRule, now time.Time) (string, error) {
	loc, err := time.LoadLocation(r.Zone)
	if err != nil {
		return "", err
	}
	now = now.In(loc)
	day := now.Format(time.DateOnly)
	if r.Template == "backup" {
		if a.jobs.Backup.Snapshot().ConsecutiveFailures > 0 {
			return "知识库自动备份失败，请查看系统诊断。", nil
		}
		return "", nil
	}
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var n int
	var format string
	switch r.Template {
	case "tasks", "morning":
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM task_meta WHERE deleted_at IS NULL AND archived_at IS NULL
   AND status!='done' AND (start_date=? OR due_date=?)`, day, day).Scan(&n)
		if err == nil && r.Template == "morning" {
			events, e := automationEvents(ctx, tx, day, false)
			return fmt.Sprintf("今日有 %d 项未完成任务，%d 项日程。", n, events), e
		}
		format = "今日还有 %d 项任务未完成。"
	case "evening", "weekly":
		offset, count, label := 0, 1, "今日"
		if r.Template == "weekly" {
			offset, count, label = -7-(int(now.Weekday())+6)%7, 7, "上周"
		}
		// 与复盘共用自然日边界，避免午夜夏令时跳变计入上一天。
		window, e := tasks.Days(now, loc, offset, count)
		if e != nil {
			return "", e
		}
		start, end := window.Start, window.End
		if now.Before(end) {
			end = now
		}
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM task_meta WHERE deleted_at IS NULL AND status='done'
   AND completed_at>=? AND completed_at<?`, start.Unix(), end.Unix()).Scan(&n); err != nil {
			return "", err
		}
		spans, e := tasks.CalendarFocusSpans(ctx, tx, start.Unix(), end.Unix(), now.Unix(), true)
		if e != nil {
			return "", e
		}
		if len(spans) > 100000 {
			return "", errors.New("专注片段过多")
		}
		var seconds int64
		for _, span := range spans {
			seconds += span.End - span.Start
		}
		return fmt.Sprintf("%s完成 %d 项任务，实际专注 %d 分钟。", label, n, seconds/60), nil
	case "drink":
		var total, goal float64
		err = tx.QueryRowContext(ctx, `SELECT coalesce(sum(r.amount),0),(SELECT value FROM prefs WHERE key='goal') FROM records r
   JOIN health_details h ON h.record_id=r.id WHERE h.deleted_at IS NULL AND h.metric='water' AND r.date=?`, day).Scan(&total, &goal)
		if err == nil && total < goal {
			return fmt.Sprintf("今日饮水 %g / %g 毫升，尚未达标。", total, goal), nil
		}
	case "habit":
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM habit_meta h JOIN records r ON r.id=h.record_id WHERE r.kind='habit'
   AND h.archived_at IS NULL AND r.date<=?1 AND `+tasks.HabitScheduledSQL("h.record_id", "?1")+" AND NOT "+tasks.HabitMetSQL("h.record_id", "?1"), day).Scan(&n)
		format = "今日还有 %d 项习惯未达标。"
	case "meeting":
		n, err = automationEvents(ctx, tx, aiDate(day, 1), true)
		format = "明天有 %d 场重要会议。"
	case "countdown":
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM records r JOIN countdown_meta m ON m.record_id=r.id
   WHERE r.kind='count' AND m.archived=0 AND m.pinned=1 AND daybook_count_due(r.date,?,m.repeat_type,m.repeat_interval,?)`, day, r.Threshold).Scan(&n)
		format = aiDate(day, r.Threshold) + " 有 %d 项重要倒数日。"
	case "monthly", "subscription":
		return automationFinance(ctx, tx, r, day)
	default:
		return "", errors.New("规则模板不存在")
	}
	if err != nil || n == 0 {
		return "", err
	}
	return fmt.Sprintf(format, n), nil
}

func automationFinance(ctx context.Context, tx *sql.Tx, r automationRule, day string) (string, error) {
	var raw string
	var cfg finance.Settings
	if err := tx.QueryRowContext(ctx, "SELECT settings FROM finance_books WHERE id=1").Scan(&raw); err != nil {
		return "", err
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return "", err
	}
	if r.Template == "monthly" {
		if cfg.Privacy {
			return "上月财务摘要已隐藏，请在账本内查看。", nil
		}
		end, _ := time.Parse(time.DateOnly, day[:8]+"01")
		start := end.AddDate(0, -1, 0)
		var incomes, expenses int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE kind='income'),count(*) FILTER(WHERE kind='expense')
   FROM finance_transactions WHERE book=1 AND deleted=0 AND stats AND day>=? AND day<?`, start.Format(time.DateOnly), end.Format(time.DateOnly)).Scan(&incomes, &expenses)
		return fmt.Sprintf("%s 收入 %d 笔，支出 %d 笔。", start.Format("2006-01"), incomes, expenses), err
	}
	var n int
	due := aiDate(day, r.Threshold)
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM finance_schedules WHERE book=1 AND json_extract(info,'$.subscription.status')='active'
  AND NOT coalesce(json_extract(info,'$.paused'),0) AND json_extract(info,'$.next')=?`, due).Scan(&n)
	if err != nil || n == 0 {
		return "", err
	}
	if cfg.Privacy {
		return "有订阅提醒，请在账本内查看。", nil
	}
	return fmt.Sprintf("%s 有 %d 项订阅到期。", due, n), nil
}

func automationEvents(ctx context.Context, tx *sql.Tx, day string, meetings bool) (int, error) {
	prefs, err := calendar.GetPreferences(tx)
	if err != nil {
		return 0, err
	}
	window, err := calendar.NewWindow(day, aiDate(day, 1), prefs.Timezone)
	if err != nil {
		return 0, err
	}
	events, err := calendar.Candidates(ctx, tx, window, nil)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, event := range events {
		items, err := event.Occurrences(ctx, window, 512)
		if err != nil {
			return 0, err
		}
		for _, item := range items {
			title := event.Title
			if item.Override != nil {
				title = item.Override.Title
			}
			if !meetings || strings.Contains(title, "重要") && (strings.Contains(title, "会") || strings.Contains(strings.ToLower(title), "meeting")) {
				count++
			}
		}
	}
	return count, nil
}
