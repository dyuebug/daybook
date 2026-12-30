package backend

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/tasks"
)

// 仅在本次计算中移除占用片段。保留两侧空档，稍后仍可容纳较短任务。
func reserveAI(slots []aiInterval, a, b int64) []aiInterval {
	if a >= b {
		return slots
	}
	next := make([]aiInterval, 0, len(slots)+1)
	for _, s := range slots {
		if b <= s.start || a >= s.end {
			next = append(next, s)
			continue
		}
		if s.start < a {
			next = append(next, aiInterval{s.start, a})
		}
		if b < s.end {
			next = append(next, aiInterval{b, s.end})
		}
	}
	return next
}
func (p *aiPreview) habitSpace(ctx context.Context, tx *sql.Tx, w calendar.Window, slots []aiInterval, now time.Time, loc *time.Location) ([]aiInterval, error) {
	from := time.Unix(w.Start, 0).In(loc).Format(time.DateOnly)
	until := aiDate(time.Unix(w.End-1, 0).In(loc).Format(time.DateOnly), 1)
	snap, err := tasks.ReadCalendarHabitPlan(ctx, tx, from, until, now.In(loc))
	if err != nil {
		return nil, err
	}
	gap := int64(p.Intent.HabitMinutes) * 60
	var fixed []aiInterval
	floating := map[string]int{}
	n := 0
	err = snap.Visit(ctx, func(_, _ int64, _, _ string, h tasks.CalendarHabit) error {
		if h.Day.Done || h.Day.Goal.Kind == "weekly" && h.Day.PeriodDone {
			return nil
		}
		n++
		if n > 10000 {
			return calendar.ErrLimit
		}
		if len(h.ReminderTimes) == 0 {
			floating[h.Day.Date]++
			return nil
		}
		for _, clock := range h.ReminderTimes {
			start, err := tasks.TimePoint(h.Day.Date, clock, loc)
			if err != nil {
				floating[h.Day.Date]++
				continue
			}
			fixed = append(fixed, aiInterval{start.Unix(), start.Unix() + gap})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return slots, nil
	}
	p.note("个人时区内有 %d 项未完成习惯计划。每个提醒预留 %d 分钟，无时刻的目标从当日剩余空档末尾等量预留。仅用于推荐。", n, p.Intent.HabitMinutes)
	slices.SortFunc(fixed, func(a, b aiInterval) int { return int(a.start - b.start) })
	var last int64
	for _, v := range fixed {
		if v.end <= last {
			continue
		}
		slots = reserveAI(slots, max(last, v.start), v.end)
		last = v.end
	}
	for day, count := range floating {
		d, err := tasks.CalendarRange(day, aiDate(day, 1), loc)
		if err != nil {
			return nil, err
		}
		left := gap * int64(count)
		for j := len(slots) - 1; j >= 0 && left > 0; j-- {
			a, b := max(slots[j].start, d.Start.Unix()), min(slots[j].end, d.End.Unix())
			if a >= b {
				continue
			}
			length := min(left, b-a)
			slots = reserveAI(slots, b-length, b)
			left -= length
		}
	}
	return slots, nil
}
func aiTaskLimits(t tasks.Task, loc *time.Location, w calendar.Window) (aiInterval, error) {
	span := aiInterval{w.Start, w.End}
	for _, e := range []struct {
		day, clock string
		due        bool
	}{{t.StartDate, t.StartTime, false}, {t.DueDate, t.DueTime, true}} {
		if e.day == "" {
			continue
		}
		d, err := tasks.CalendarRange(e.day, aiDate(e.day, 1), loc)
		if err != nil {
			return span, err
		}
		point := d.Start
		if e.due {
			point = d.End
		}
		if e.clock != "" {
			point, err = tasks.TimePoint(e.day, e.clock, loc)
			if err != nil {
				return span, err
			}
		}
		if e.due {
			span.end = min(span.end, point.Unix())
		} else {
			span.start = max(span.start, point.Unix())
		}
	}
	return span, nil
}

type aiBudget struct {
	minutes, focus int
}

// 日历窗口按显示时区，待办习惯与用户保存的限制按个人时区。只统计真实执行块。
func (p *aiPreview) taskSpace(ctx context.Context, tx *sql.Tx, slots []aiInterval, loc *time.Location) ([]aiInterval, map[string]*aiBudget, int64, error) {
	pref, configured, err := tasks.CalendarPlanPreferences(tx)
	if err != nil || !configured || len(slots) == 0 {
		return slots, nil, 0, err
	}
	if p.Intent.Duration == 0 {
		p.Intent.Duration = pref.DefaultMinutes
	}
	p.note("叠加待办个人工作日、%s–%s、午休及禁排设置。任务间隔 %d 分钟，每日最多 %d 分钟、%d 项高优先级任务。", pref.Start, pref.End, pref.Buffer, pref.MaxMinutes, pref.FocusLimit)
	first := time.Unix(slots[0].start, 0).In(loc).Format(time.DateOnly)
	last := time.Unix(slots[len(slots)-1].end-1, 0).In(loc).Format(time.DateOnly)
	buffer := int64(pref.Buffer) * 60
	rng, err := tasks.CalendarRange(first, aiDate(last, 1), loc)
	if err != nil {
		return nil, nil, 0, err
	}
	blocks, err := tasks.TimeBlocks(ctx, tx, rng.Start.Unix()-buffer, rng.End.Unix()+buffer)
	if err != nil {
		return nil, nil, 0, err
	}
	var allowed []aiInterval
	budgets := map[string]*aiBudget{}
	for date := first; date <= last; date = aiDate(date, 1) {
		if !slices.Contains(pref.Weekdays, aiWeekday(date)%7) {
			continue
		}
		d, err := tasks.CalendarRange(date, aiDate(date, 1), loc)
		if err != nil {
			return nil, nil, 0, err
		}
		w := calendar.Window{From: date, Start: d.Start.Unix(), End: d.End.Unix(), Location: loc}
		span := func(a, b string) (int64, int64) {
			return w.WorkInterval(calendar.Preferences{PreferenceFields: calendar.PreferenceFields{WorkWeek: 127, WorkStart: a, WorkEnd: b}})
		}
		a, b := span(pref.Start, pref.End)
		var day []aiInterval
		for _, s := range slots {
			x, y := max(a, s.start), min(b, s.end)
			if x < y {
				day = append(day, aiInterval{x, y})
			}
		}
		if len(day) == 0 {
			continue
		}
		budget := &aiBudget{pref.MaxMinutes, pref.FocusLimit}
		budgets[date] = budget
		if pref.LunchStart != "" {
			x, y := span(pref.LunchStart, pref.LunchEnd)
			day = reserveAI(day, x, y)
		}
		for _, blocked := range pref.Blocked {
			start, end, _ := strings.Cut(blocked, "-")
			x, y := span(start, end)
			day = reserveAI(day, x, y)
		}
		// TimeBlocks 依起点排序，重复占用只扣一次分钟数。
		lastEnd := w.Start
		counted := make(map[int64]bool)
		for _, task := range blocks {
			block := task.TimeBlock
			if block.EndAt+buffer <= w.Start || block.StartAt-buffer >= w.End {
				continue
			}
			if buffer > 0 {
				day = reserveAI(day, block.StartAt-buffer, block.EndAt+buffer)
			}
			if block.EndAt <= w.Start || block.StartAt >= w.End {
				continue
			}
			if task.Priority == 3 && !counted[task.ID] {
				counted[task.ID] = true
				budget.focus--
			}
			lo, hi := max(lastEnd, block.StartAt), min(w.End, block.EndAt)
			if hi > lo {
				budget.minutes -= int((hi - lo) / 60)
				lastEnd = hi
			}
		}
		allowed = append(allowed, day...)
	}
	return allowed, budgets, buffer, ctx.Err()
}

func (p *aiPreview) recommend(ctx context.Context, tx *sql.Tx, w calendar.Window, slots []aiInterval, now time.Time) error {
	if p.Zone == "Local" {
		return fmt.Errorf("%w：排程需要明确日历时区", calendar.ErrInvalid)
	}
	loc, err := tasks.Location(tx)
	if err != nil {
		return err
	}
	slots, budgets, buffer, err := p.taskSpace(ctx, tx, slots, loc)
	if err != nil {
		return err
	}
	if p.Intent.HabitMinutes == 0 {
		p.Intent.HabitMinutes = 10
	}
	slots, err = p.habitSpace(ctx, tx, w, slots, now, loc)
	if err != nil {
		return err
	}
	if p.Intent.Duration == 0 {
		p.Intent.Duration = p.prefs.DefaultMinutes
	}
	p.note("工作时间 %s–%s，按截止先后、同截止优先级从高到低安排。未估时默认 %d 分钟。只新增执行块，保留截止日期和任务状态。", p.prefs.WorkStart, p.prefs.WorkEnd, p.Intent.Duration)
	if p.Intent.Kind != "schedule" {
		var longest aiInterval
		for _, slot := range slots {
			if slot.end-slot.start > longest.end-longest.start {
				longest = slot
			}
		}
		if longest.start < longest.end {
			p.note("安排任务前最长的连续空档为 %s，可优先留给需要专注的任务。", aiSpan(longest.start, longest.end, w.Location))
		} else {
			p.note("所选时间内已无可用工作空档。建议保留现有安排，或换一天查找空档。")
		}
	}
	candidates, err := tasks.CalendarCandidates(ctx, tx, p.Intent.Preference)
	if err != nil {
		return err
	}
	if len(candidates) == 0 {
		p.line("没有符合条件的待安排任务。")
		return nil
	}
	if len(candidates) == 200 {
		p.note("本次最多检查前 200 个匹配任务。")
	}
	for _, t := range candidates {
		if len(p.Rows) == 20 {
			p.note("单次最多推荐 20 条。确认后可重新查询。")
			break
		}
		limits, err := aiTaskLimits(t, loc, w)
		if err != nil {
			p.line("%s · 个人时区中的任务起止时间无效，请先在待办中核对。", t.Title)
			continue
		}
		minutes := t.EstimateMinutes
		estimate := "预计"
		if minutes == 0 {
			minutes = p.Intent.Duration
			estimate = "默认"
		}
		due := "无截止"
		if t.DueDate != "" {
			due = "截止 " + strings.TrimSpace(t.DueDate+" "+t.DueTime)
		}
		var fit aiInterval
		for _, s := range slots {
			start := max(s.start, limits.start)
			// 留出确认时间，防止预览刚生成就已经过期。
			start = max(start, (now.Unix()+179)/60*60)
			available := min(limits.end, s.end) - start
			if minutes <= 0 || int64(minutes) > available/60 {
				continue
			}
			if budgets != nil {
				budget := budgets[time.Unix(start, 0).In(loc).Format(time.DateOnly)]
				if budget == nil || budget.minutes < minutes || t.Priority == 3 && budget.focus <= 0 {
					continue
				}
				budget.minutes -= minutes
				if t.Priority == 3 {
					budget.focus--
				}
			}
			fit = aiInterval{start, start + int64(minutes)*60}
			break
		}
		if fit.end <= fit.start {
			p.line("%s · %s · 当前时间与限额下无法连续安排 %d 分钟。", t.Title, due, minutes)
			continue
		}
		detail := fmt.Sprintf("%s · %s %d 分钟 · %s优先级 · %s", aiSpan(fit.start, fit.end, now.Location()), estimate, minutes, aiPriority(t.Priority), due)
		p.add(aiRow{Title: t.Title, Detail: detail, taskID: t.ID, version: t.Version, block: tasks.TimeBlock{StartAt: fit.start, EndAt: fit.end, Timezone: p.Zone}})
		slots = reserveAI(slots, fit.start-buffer, fit.end+buffer)
	}
	return ctx.Err()
}
