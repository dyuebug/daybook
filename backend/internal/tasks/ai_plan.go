package tasks

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"
)

type aiPlanPrefs struct {
	Start          string   `json:"start"`
	End            string   `json:"end"`
	LunchStart     string   `json:"lunchStart"`
	LunchEnd       string   `json:"lunchEnd"`
	Blocked        []string `json:"blocked"`
	MaxMinutes     int      `json:"maxMinutes"`
	DefaultMinutes int      `json:"defaultMinutes"`
	Buffer         int      `json:"buffer"`
	FocusLimit     int      `json:"focusLimit"`
	Weekdays       []int    `json:"weekdays"`
	Locked         []int64  `json:"locked"`
}

func defaultAIPlan() aiPlanPrefs {
	return aiPlanPrefs{Start: "09:00", End: "18:00", LunchStart: "12:00", LunchEnd: "13:00", Blocked: []string{},
		MaxMinutes: 360, DefaultMinutes: 30, Buffer: 10, FocusLimit: 3, Weekdays: []int{1, 2, 3, 4, 5}, Locked: []int64{}}
}

func planMinute(s string) int {
	v, err := time.Parse("15:04", s)
	if err != nil || v.Format("15:04") != s {
		return -1
	}
	return v.Hour()*60 + v.Minute()
}

func planClock(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

func planSpan(a, b string) bool {
	start := planMinute(a)
	return start >= 0 && start < planMinute(b)
}

func (p aiPlanPrefs) validate() error {
	if !planSpan(p.Start, p.End) || (p.LunchStart != "" || p.LunchEnd != "") && !planSpan(p.LunchStart, p.LunchEnd) ||
		p.MaxMinutes < 1 || p.MaxMinutes > 1440 || p.DefaultMinutes < 1 || p.DefaultMinutes > 1440 ||
		p.Buffer < 0 || p.Buffer > 180 || p.FocusLimit < 1 || p.FocusLimit > 100 ||
		len(p.Weekdays) < 1 || len(p.Weekdays) > 7 || len(p.Blocked) > 32 || len(p.Locked) > 1000 {
		return fmt.Errorf("%w：请检查工作时段、午休、工作日和每日限额", ErrInvalid)
	}
	for i, v := range p.Weekdays {
		if v < 0 || v > 6 || slices.Contains(p.Weekdays[:i], v) {
			return ErrInvalid
		}
	}
	for _, s := range p.Blocked {
		a, b, _ := strings.Cut(s, "-")
		if !planSpan(a, b) {
			return fmt.Errorf("%w：禁排时段应为 HH:mm-HH:mm，结束须晚于开始", ErrInvalid)
		}
	}
	for _, id := range p.Locked {
		if id <= 0 {
			return ErrInvalid
		}
	}
	return nil
}

// 与日历 spans 一致。纯日期是计划边界，不占用整天；单时刻按估时或一小时占位。
func planBusy(t Task, date string) (int, int) {
	s := t.Schedule
	if t.Status == Done || s.StartTime == "" && s.DueTime == "" ||
		s.StartDate != "" && date < s.StartDate || s.DueDate != "" && date > s.DueDate {
		return 0, 0
	}
	single := s.StartDate == "" || s.DueDate == ""
	if single && date != max(s.StartDate, s.DueDate) {
		return 0, 0
	}
	a, b := 0, 1440
	if s.StartDate == date && s.StartTime != "" {
		a = planMinute(s.StartTime)
	}
	if s.DueDate == date && s.DueTime != "" {
		b = planMinute(s.DueTime)
	}
	if single || a == b && s.StartDate == s.DueDate {
		a = planMinute(max(s.StartTime, s.DueTime))
		duration := t.EstimateMinutes
		if duration <= 0 {
			duration = 60
		}
		b = min(1440, a+min(1440, duration))
	}
	if a < 0 || b < 0 {
		return 0, 1440
	}
	return a, b
}

type aiPlanDay struct {
	date             string
	first, last      int
	free             [1440]bool
	remaining, focus int
	elapsed          planMinutes
}

type planMinutes []int

// 仅在变长、变短的自然日记录每个钟面时刻距当天开始的实际分钟。
// 回拨取首次出现的分钟，跳过的钟面时刻对齐到缺口结束。
func planElapsed(date time.Time, loc *time.Location) planMinutes {
	start, end := dayStart(date, loc), dayStart(date.AddDate(0, 0, 1), loc)
	if end.Sub(start) == 24*time.Hour {
		return nil
	}
	minutes := make([]int, 1441)
	minutes[1440] = int(end.Sub(start) / time.Minute)
	for m := 1439; m >= 0; m-- {
		point := time.Date(date.Year(), date.Month(), date.Day(), m/60, m%60, 0, 0, loc)
		if point.Day() != date.Day() || point.Hour()*60+point.Minute() != m {
			minutes[m] = minutes[m+1]
		} else {
			minutes[m] = int(firstOccurrence(point).Sub(start) / time.Minute)
		}
	}
	return minutes
}

func (e planMinutes) minutes(a, b int) int {
	if e != nil {
		return e[b] - e[a]
	}
	return b - a
}

func (e planMinutes) gap(a, b int) int {
	return min(b-a, e.minutes(a, b))
}

// 差分合并重叠日程，只计一次已安排时长。缓冲不计入工作时长。
func (d *aiPlanDay) init(page *calendarPage, p aiPlanPrefs, before, after planMinutes) {
	var spans [1441]int
	for i := d.first; i < d.last; i++ {
		d.free[i] = true
	}
	date := naturalDate(d.date)
	prev, next := date.AddDate(0, 0, -1).Format(time.DateOnly), date.AddDate(0, 0, 1).Format(time.DateOnly)
	add := func(t Task) {
		// 靠近午夜的工作时段要预留相邻日缓冲，不重复扣减可用时长。
		if d.elapsed.gap(0, d.first) < p.Buffer {
			if a, b := planBusy(t, prev); b > a && before.gap(b, 1440) < p.Buffer {
				d.block(0, 0, p.Buffer-before.gap(b, 1440))
			}
		}
		if d.elapsed.gap(d.last, 1440) < p.Buffer {
			if a, b := planBusy(t, next); b > a && after.gap(0, a) < p.Buffer {
				d.block(1440, 1440, p.Buffer-after.gap(0, a))
			}
		}
		a, b := planBusy(t, d.date)
		if b <= a {
			return
		}
		spans[a]++
		spans[b]--
		if t.Priority == 3 {
			d.focus--
		}
	}
	for i := range page.Items {
		add(page.Items[i].Task)
	}
	for i := range page.Previews {
		add(page.Previews[i].Task)
	}
	active, start := 0, 0
	for m, delta := range spans {
		if active == 0 && delta > 0 {
			start = m
		}
		active += delta
		if active == 0 && delta < 0 {
			d.remaining -= d.elapsed.minutes(start, m)
			d.block(start, m, p.Buffer)
		}
	}
	if p.LunchStart != "" {
		d.block(planMinute(p.LunchStart), planMinute(p.LunchEnd), 0)
	}
	for _, s := range p.Blocked {
		a, b, _ := strings.Cut(s, "-")
		d.block(planMinute(a), planMinute(b), 0)
	}
}

func (d *aiPlanDay) block(a, b, buffer int) {
	left, right := max(0, a-buffer), min(1440, b+buffer)
	// 跳时缺口不算休息时间。两侧既要留出钟面间隔，也要满足实际间隔。
	for left > 0 && d.elapsed.minutes(left, a) < buffer {
		left--
	}
	for right < 1440 && d.elapsed.minutes(b, right) < buffer {
		right++
	}
	clear(d.free[left:right])
}

func aiPlanDays(tx *sql.Tx, now time.Time, mode string, p aiPlanPrefs) ([]aiPlanDay, error) {
	today := now.Format(time.DateOnly)
	first := naturalDate(today)
	count := 1
	switch mode {
	case "today":
	case "tomorrow":
		first = first.AddDate(0, 0, 1)
	case "week":
		count = 7 - (int(first.Weekday())+6)%7
	case "overdue", "unscheduled", "replan":
		count = 7
	default:
		return nil, ErrInvalid
	}
	start, end := first, first.AddDate(0, 0, count)
	// 查询窗口与实际分配共用相邻自然日的时差，覆盖跨午夜且遇到跳时的间隔。
	clocks := make([]planMinutes, count+2)
	for i := range clocks {
		clocks[i] = planElapsed(first.AddDate(0, 0, i-1), now.Location())
	}
	if clocks[1].gap(0, planMinute(p.Start)) < p.Buffer {
		start = start.AddDate(0, 0, -1)
	}
	if clocks[count].gap(planMinute(p.End), 1440) < p.Buffer {
		end = end.AddDate(0, 0, 1)
	}
	from, until := start.Format(time.DateOnly), end.Format(time.DateOnly)
	page := calendarPage{Today: today}
	if err := page.readScheduled(context.Background(), tx, from, until, now); err != nil {
		return nil, err
	}
	if err := page.readPreviews(context.Background(), tx, from, until, now); err != nil {
		return nil, err
	}
	var days []aiPlanDay
	for i := 0; i < count; i++ {
		date := first.AddDate(0, 0, i)
		if !slices.Contains(p.Weekdays, int(date.Weekday())) {
			continue
		}
		d := aiPlanDay{date: date.Format(time.DateOnly), first: planMinute(p.Start), last: planMinute(p.End), remaining: p.MaxMinutes, focus: p.FocusLimit}
		d.elapsed = clocks[i+1]
		d.init(&page, p, clocks[i], clocks[i+2])
		days = append(days, d)
	}
	return days, nil
}

func planRestriction(t *Task, mode string, overdue bool, p aiPlanPrefs) string {
	switch {
	case slices.Contains(p.Locked, t.ID):
		return "任务已锁定"
	case t.SeriesID != 0 || t.Repeating:
		return "保留重复任务原计划"
	case t.StartTime != "" || t.DueTime != "":
		return "已有固定时刻，请在日历中单独调整"
	case mode == "overdue" && !overdue:
		return "任务未逾期"
	}
	return ""
}

func planAdjacent(days []aiPlanDay, i int, s Schedule, buffer int) {
	date := naturalDate(days[i].date)
	a, b := planMinute(s.StartTime), planMinute(s.DueTime)
	before, after := days[i].elapsed.gap(0, a), days[i].elapsed.gap(b, 1440)
	if before < buffer && i > 0 && days[i-1].date == date.AddDate(0, 0, -1).Format(time.DateOnly) {
		days[i-1].block(1440, 1440, buffer-before)
	}
	if after < buffer && i+1 < len(days) && days[i+1].date == date.AddDate(0, 0, 1).Format(time.DateOnly) {
		days[i+1].block(0, 0, buffer-after)
	}
}

func (d *aiPlanDay) reserve(now time.Time, item *aiItem, p aiPlanPrefs, apply bool) string {
	duration := item.EstimateMinutes
	important := item.Original.Priority == 3
	if important && d.focus <= 0 {
		return "已达当日重点任务上限"
	}
	if duration > d.remaining {
		return "当日剩余计划时长不足"
	}
	first, last := d.first, d.last
	if d.date == now.Format(time.DateOnly) {
		minute := now.Hour()*60 + now.Minute()
		if now.Second() != 0 || now.Nanosecond() != 0 {
			minute++
		}
		if !apply {
			minute = (minute + 4) / 5 * 5
		}
		first = max(first, minute)
	}
	if apply {
		a, b := planMinute(item.StartTime), planMinute(item.DueTime)
		if a < first || b > last {
			return "时段已过去或超出工作时间"
		}
		first, last = a, b
	}
	// 按本地钟面找连续区间，同时排除时区跳时、回拨带来的无效时刻和时长偏差。
	run := 0
	for m := first; m < last; m++ {
		if !d.free[m] {
			run = 0
			continue
		}
		run++
		if run < duration {
			continue
		}
		a, b := m+1-duration, m+1
		start, end := planClock(a), planClock(b)
		from, e1 := TimePoint(d.date, start, now.Location())
		to, e2 := TimePoint(d.date, end, now.Location())
		if e1 != nil || e2 != nil || from.Before(now) || to.Sub(from) != time.Duration(duration)*time.Minute {
			continue
		}
		if !apply {
			item.Schedule = Schedule{StartDate: d.date, StartTime: start, DueDate: d.date, DueTime: end}
		}
		d.block(a, b, p.Buffer)
		d.remaining -= duration
		if important {
			d.focus--
		}
		return ""
	}
	return "时间冲突或连续空档不足，请检查休息、禁排及缓冲时段"
}

func planOne(days []aiPlanDay, now time.Time, mode string, p aiPlanPrefs, item *aiItem, apply bool) string {
	t := item.Original
	overdue := t.DueDate != "" && t.DueDate < now.Format(time.DateOnly)
	if reason := planRestriction(t, mode, overdue, p); reason != "" {
		return reason
	}
	if apply {
		if item.StartDate == "" || item.StartDate != item.DueDate || !planSpan(item.StartTime, item.DueTime) ||
			item.AllDay || planMinute(item.DueTime)-planMinute(item.StartTime) != item.EstimateMinutes {
			return "请提供同日有效起止时间，估时与时段长度须一致"
		}
	} else {
		if item.EstimateMinutes == 0 {
			item.EstimateMinutes = t.EstimateMinutes
		}
		if item.EstimateMinutes == 0 {
			item.EstimateMinutes = p.DefaultMinutes
		}
		if item.EstimateMinutes < 1 || item.EstimateMinutes > 1440 {
			return "估时超出可安排范围"
		}
	}
	reason := "所选范围没有符合工作日、开始日与截止日的日期"
	for i := range days {
		day := &days[i]
		if apply && day.date != item.StartDate || day.date < t.StartDate || !overdue && t.DueDate != "" && day.date > t.DueDate {
			continue
		}
		reason = day.reserve(now, item, p, apply)
		if reason != "" {
			continue
		}
		planAdjacent(days, i, item.Schedule, p.Buffer)
		if !apply && item.Reason == "" {
			item.Reason = "按建议顺序匹配连续空档，已核对日历和每日限额"
		}
		if !apply && overdue {
			const prefix = "已逾期，将延后原截止日。"
			if len(item.Reason)+len(prefix) > 2400 {
				item.Reason = ""
			}
			item.Reason = prefix + item.Reason
		}
		break
	}
	return reason
}

// 预览与确认在各自事务的最新快照上使用相同约束。不在此处写入或调用模型。
func aiPlan(tx *sql.Tx, now time.Time, mode string, p aiPlanPrefs, items []aiItem, apply bool) error {
	if err := p.validate(); err != nil {
		return err
	}
	days, err := aiPlanDays(tx, now, mode, p)
	if err != nil {
		return err
	}
	for i := range items {
		item := &items[i]
		if item.Original == nil || item.ID != item.Original.ID {
			return ErrInvalid
		}
		if !apply {
			item.Schedule = Schedule{}
		}
		reason := planOne(days, now, mode, p, item, apply)
		if !apply {
			item.Warning = reason
		} else if reason != "" {
			return fmt.Errorf("%w：第 %d 项排期不可用，%s", ErrConflict, i+1, reason)
		}
	}
	return nil
}
