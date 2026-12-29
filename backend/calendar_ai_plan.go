package backend

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/assistant"
	"daybook/backend/internal/calendar"
	"daybook/backend/internal/tasks"
)

func aiDate(date string, delta int) string {
	day, _ := time.Parse(time.DateOnly, date)
	return day.AddDate(0, 0, delta).Format(time.DateOnly)
}
func aiWeekday(date string) int {
	d, _ := time.Parse(time.DateOnly, date)
	return (int(d.Weekday())+6)%7 + 1
}
func (p *aiPreview) note(format string, args ...any) {
	p.Notes = append(p.Notes, fmt.Sprintf(format, args...))
}
func (p *aiPreview) line(format string, args ...any) {
	if len(p.Lines) < 100 {
		p.Lines = append(p.Lines, fmt.Sprintf(format, args...))
	} else if len(p.Lines) == 100 {
		p.Lines = append(p.Lines, "仅展示前 100 条，请缩小查询范围。")
	}
}
func (p *aiPreview) add(row aiRow) {
	row.ID = strconv.Itoa(len(p.Rows) + 1)
	if row.Conflicts == nil {
		row.Conflicts = []string{}
	}
	p.Rows = append(p.Rows, row)
}

func buildAIPlan(ctx context.Context, tx *sql.Tx, b aiBinding, i assistant.CalendarIntent, now time.Time) (*aiPreview, error) {
	if err := assistant.ValidateCalendarIntent(i); err != nil {
		return nil, err
	}
	p := &aiPreview{aiBinding: b, Intent: i, Notes: []string{}, Rows: []aiRow{}, Lines: []string{}}
	loc, err := calendar.Zone(b.Zone)
	if err != nil {
		return nil, calendar.ErrInvalid
	}
	now = now.In(loc)
	switch i.Kind {
	case "task":
		err = p.newTask(tx, now)
	case "event":
		err = p.newEvent(ctx, tx, now)
	default:
		err = p.inspect(ctx, tx, now)
	}
	return p, err
}
func (p *aiPreview) newTask(tx *sql.Tx, now time.Time) error {
	i := &p.Intent
	loc, err := tasks.Location(tx)
	if err != nil {
		return err
	}
	if i.Time != "" && i.DueDate == "" {
		i.DueDate = now.In(loc).Format(time.DateOnly)
		p.note("只提供了截止时刻，默认任务个人时区的今天。")
	}
	if i.Priority == "" {
		i.Priority = "0"
		p.note("默认普通优先级。")
	}
	priority, _ := strconv.Atoi(i.Priority)
	d := tasks.CalendarTaskDraft{Title: i.Title, Priority: priority, EstimateMinutes: i.Duration, DueDate: i.DueDate, DueTime: i.Time}
	if err = d.Validate(tx); err != nil {
		return err
	}
	due := "无截止日期"
	if i.DueDate != "" {
		due = "截止 " + strings.TrimSpace(i.DueDate+" "+i.Time)
	}
	estimate := "未估时"
	if i.Duration > 0 {
		estimate = fmt.Sprintf("预计 %d 分钟", i.Duration)
	}
	p.note("仅新建待办，不占用执行时段，不设置提醒。截止日期按任务时区解释。")
	p.add(aiRow{Title: i.Title, Detail: fmt.Sprintf("%s · %s优先级 · %s", due, aiPriority(priority), estimate), task: &d})
	return nil
}
func aiPriority(n int) string {
	switch n {
	case 1:
		return "低"
	case 2:
		return "中"
	case 3:
		return "高"
	}
	return "普通"
}
func (p *aiPreview) newEvent(ctx context.Context, tx *sql.Tx, now time.Time) error {
	i := &p.Intent
	today := now.Format(time.DateOnly)
	if !i.AllDay {
		if p.Zone == "Local" {
			return fmt.Errorf("%w：请在日历设置中指定时区", calendar.ErrInvalid)
		}
		if i.Time == "" {
			i.Time = p.prefs.WorkStart
			p.note("未指定时间，默认采用工作开始时刻 %s。", i.Time)
		}
		if i.Duration == 0 {
			i.Duration = p.prefs.DefaultMinutes
			p.note("采用日历默认时长 %d 分钟。", i.Duration)
		}
	}
	if i.Date == "" {
		i.Date = today
		if !i.AllDay && i.Time <= now.Format("15:04") {
			i.Date = aiDate(today, 1)
		}
		for n := 0; len(i.Weekdays) > 0 && n < 7 && !slices.Contains(i.Weekdays, aiWeekday(i.Date)); n++ {
			i.Date = aiDate(i.Date, 1)
		}
		p.note("未明确首日，按最近匹配日期推断为 %s。", i.Date)
	}
	e := calendar.EventFields{CalendarID: p.prefs.DefaultCalendarID, Title: i.Title, Busy: true}
	e.Rule = calendar.Rule{Frequency: i.Frequency, Interval: i.Interval, Weekdays: i.Weekdays, Count: i.Count, Until: i.Until}
	e.StartDate, e.EndDate, e.AllDay = i.Date, aiDate(i.Date, 1), i.AllDay
	detail := i.Date + " 全天"
	if !i.AllDay {
		start, err := tasks.TimePoint(i.Date, i.Time, now.Location())
		if err != nil {
			return fmt.Errorf("%w：该日期在所选时区不存在此时刻", calendar.ErrInvalid)
		}
		end := start.Add(time.Duration(i.Duration) * time.Minute)
		_, offset := end.Zone()
		e.Timezone, e.StartTime, e.EndTime, e.EndDate, e.EndOffset = p.Zone, i.Time, end.Format("15:04"), end.Format(time.DateOnly), &offset
		detail = aiSpan(start.Unix(), end.Unix(), now.Location())
	}
	if err := e.Validate(tx); err != nil {
		return err
	}
	i.Frequency, i.Interval, i.Weekdays = e.Rule.Frequency, e.Rule.Interval, e.Rule.Weekdays
	calendars, err := calendar.List(tx, true, false)
	if err != nil {
		return err
	}
	for _, c := range calendars {
		if c.ID == e.CalendarID {
			detail += " · " + c.Name
		}
	}
	p.note("写入默认日历并标记忙碌，不创建外发提醒。")
	if i.Frequency != "none" {
		repeat := map[string]string{"daily": "天", "weekly": "周", "monthly": "个月", "yearly": "年"}[i.Frequency]
		detail += fmt.Sprintf(" · 每 %d %s", i.Interval, repeat)
		if len(i.Weekdays) > 0 {
			days := make([]string, 0, len(i.Weekdays))
			for _, n := range i.Weekdays {
				days = append(days, "周"+string([]rune("一二三四五六日")[n-1]))
			}
			detail += "（" + strings.Join(days, "、") + "）"
		}
		switch {
		case i.Count > 0:
			detail += fmt.Sprintf("，共 %d 次", i.Count)
		case i.Until != "":
			detail += "，截至 " + i.Until
		default:
			detail += "，无结束日期"
		}
		p.note("仅检查首日起 42 个自然日内的重复时段，后续可能另有冲突。")
	}
	row := aiRow{Title: i.Title, Detail: detail, event: &e}
	if row.past(now, p.Zone) {
		row.Conflicts = append(row.Conflicts, "开始时间已过，请调整。")
	}
	days := 2
	if i.Frequency != "none" {
		days = 42
	}
	w, err := calendar.NewWindow(i.Date, min("9999-01-01", aiDate(i.Date, days)), p.Zone)
	if err != nil {
		return calendar.ErrInvalid
	}
	items, err := aiItems(ctx, tx, w, "event", "task")
	if err != nil {
		return err
	}
	matches, err := e.Timing.Occurrences(ctx, w, 1000)
	if err != nil {
		return err
	}
	if len(matches) == 0 {
		return calendar.ErrInvalid
	}
	var last int64
	for _, o := range matches {
		a, b := w.Start, w.End
		if !o.AllDay {
			a, b = *o.StartAt, *o.EndAt
		} else {
			d, err := calendar.NewWindow(o.StartDate, o.EndDate, w.Zone)
			if err != nil {
				return calendar.ErrInvalid
			}
			a, b = d.Start, d.End
		}
		if a >= b {
			return calendar.ErrInvalid
		}
		if a < last {
			row.Conflicts = append(row.Conflicts, "系列内的相邻实例重叠")
		}
		last = b
		for _, x := range items {
			if x.TimeKind != "planned" || x.Source == "event" && x.Status != "busy" {
				continue
			}
			start, end := aiBounds(x, w)
			if a < end && b > start {
				row.Conflicts = append(row.Conflicts, aiSpan(start, end, w.Location)+" · "+x.Title)
			}
			if len(row.Conflicts) >= 20 {
				break
			}
		}
		if len(row.Conflicts) >= 20 {
			p.note("冲突仅展示前 20 条。")
			break
		}
	}
	p.add(row)
	return nil
}

// 预览及确认只请求所需投影，不触发面向 HTTP 查询的事务提交。
func aiItems(ctx context.Context, tx *sql.Tx, w calendar.Window, names ...string) ([]calendarItem, error) {
	var items []calendarItem
	for _, name := range names {
		project, err := calendarSources[name](ctx, tx, calendarFilter{window: w, local: true})
		if err != nil {
			return nil, err
		}
		rows, err := project(ctx, 10000-len(items))
		if err != nil {
			return nil, err
		}
		items = append(items, rows...)
		if len(items) > 10000 {
			return nil, calendar.ErrLimit
		}
	}
	slices.SortFunc(items, compareCalendarItems)
	return items, ctx.Err()
}
func aiBounds(x calendarItem, w calendar.Window) (int64, int64) {
	if x.AllDay {
		if x.EndDate <= w.From || x.StartDate >= w.Until {
			return 0, 0
		}
		d, err := tasks.CalendarRange(max(x.StartDate, w.From), min(x.EndDate, w.Until), w.Location)
		if err != nil {
			return 0, 0
		}
		return d.Start.Unix(), d.End.Unix()
	}
	end, _ := time.Parse(time.RFC3339, x.End)
	return x.unix, end.Unix()
}
func aiSpan(a, b int64, loc *time.Location) string {
	start, end := time.Unix(a, 0).In(loc), time.Unix(b, 0).In(loc)
	layout := "2006-01-02 15:04"
	tail := layout
	if start.Format(time.DateOnly) == end.Format(time.DateOnly) {
		tail = "15:04"
	}
	_, oa := start.Zone()
	_, ob := end.Zone()
	if oa != ob {
		layout += " -07:00"
		tail += " -07:00"
	}
	return start.Format(layout) + " – " + end.Format(tail)
}
