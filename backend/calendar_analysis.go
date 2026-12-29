package backend

import (
	"context"
	"database/sql"
	"net/url"
	"slices"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/tasks"
)

type timeTotals struct {
	Planned  int64 `json:"plannedSeconds"`
	Busy     int64 `json:"busySeconds"`
	Conflict int64 `json:"conflictSeconds"`
	Work     int64 `json:"workSeconds"`
	Free     int64 `json:"freeSeconds"`
	Focus    int64 `json:"focusSeconds"`
}
type timeSlot struct {
	Start string `json:"start"`
	End   string `json:"end"`
}
type analysisDay struct {
	timeTotals
	Date      string     `json:"date"`
	FreeSlots []timeSlot `json:"free"`
	Conflicts []timeSlot `json:"conflicts"`
}
type analysisReport struct {
	calendarMeta
	Today      string           `json:"reviewToday"`
	Days       []analysisDay    `json:"days"`
	Totals     timeTotals       `json:"totals"`
	ByCalendar map[string]int64 `json:"byCalendar"`
	Tasks      int64            `json:"taskSeconds"`
	TaskCount  int              `json:"taskCount"`
	DoneCount  int              `json:"doneCount"`
	Habits     int              `json:"habits"`
	HabitDone  int              `json:"habitDone"`
}

func (a *App) calendarAnalysis(ctx context.Context, tx *sql.Tx, w calendar.Window, q url.Values, instance string, prefs calendar.Preferences) (any, error) {
	if !q.Has("sources") {
		q.Set("sources", "event,task")
	}
	allowed := map[string]calendarSource{}
	for _, k := range []string{"event", "task", "focus", "habit"} {
		allowed[k] = calendarSources[k]
	}
	loc, err := tasks.Location(tx)
	if err != nil {
		return nil, err
	}
	page, err := calendarRange(ctx, tx, w, q, instance, a.local, allowed)
	if err != nil {
		return nil, err
	}
	if !page.Complete || page.Layers["task"] == "" && (page.Layers["event"] == "" || q.Has("calendarIds") && q.Get("calendarIds") == "") {
		return nil, calendar.ErrInvalid
	}
	result := analysisReport{calendarMeta: page.calendarMeta, Today: time.Now().In(loc).Format(time.DateOnly), ByCalendar: map[string]int64{}}
	result.progress(page.Items)
	for _, day := range w.Days() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := result.analyzeDay(day, prefs, page.Items); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// 当前任务状态按实体去重。周目标只统计窗口触及的有效周期，排除未来日期。
func (r *analysisReport) progress(items []calendarItem) {
	seen := map[string]bool{}
	goals := map[string]bool{}
	for _, i := range items {
		if i.Source == "task" && i.TimeKind != "preview" && !seen[i.SourceID] {
			seen[i.SourceID] = true
			r.TaskCount++
			if i.Status == tasks.Done {
				r.DoneCount++
			}
		}
		if i.Habit == nil || i.day > i.Habit.Today {
			continue
		}
		d := i.Habit.Day
		if d.Goal.Kind != "weekly" {
			goals[i.Key] = d.Done
			continue
		}
		date, _ := time.Parse(time.DateOnly, i.day)
		monday := date.AddDate(0, 0, -(int(date.Weekday())+6)%7)
		key := i.SourceID + ":" + monday.Format(time.DateOnly)
		goals[key] = goals[key] || d.PeriodDone
	}
	r.Habits = len(goals)
	for _, done := range goals {
		if done {
			r.HabitDone++
		}
	}
}
func (r *analysisReport) analyzeDay(w calendar.Window, p calendar.Preferences, items []calendarItem) error {
	a, b := w.WorkInterval(p)
	day := analysisDay{Date: w.From, FreeSlots: []timeSlot{}, Conflicts: []timeSlot{}}
	day.Work = max(0, b-a)
	points := map[int64]int{}
	if b > a {
		points[a] = 0
		points[b] = 0
	}
	for _, i := range items {
		if i.Focus != nil && i.day == w.From {
			day.Focus += i.Focus.Seconds
		}
		if i.TimeKind != "planned" {
			continue
		}
		if i.AllDay {
			if i.Status == "busy" && i.StartDate <= w.From && w.From < i.EndDate && b > a {
				points[a]++
				points[b]--
			}
			continue
		}
		if i.unix >= w.End || i.day > w.From {
			continue
		}
		end, err := time.Parse(time.RFC3339, i.End)
		if err != nil {
			return err
		}
		startAt, endAt := max(w.Start, i.unix), min(w.End, end.Unix())
		if startAt >= endAt {
			continue
		}
		seconds := endAt - startAt
		day.Planned += seconds
		if i.Source == "task" {
			r.Tasks += seconds
		} else {
			r.ByCalendar[i.CalendarID] += seconds
		}
		if i.Source == "task" || i.Status == "busy" {
			points[startAt]++
			points[endAt]--
		}
	}
	day.scan(w.Location, a, b, points)
	t := &r.Totals
	t.Planned += day.Planned
	t.Busy += day.Busy
	t.Work += day.Work
	t.Free += day.Free
	t.Conflict += day.Conflict
	t.Focus += day.Focus
	r.Days = append(r.Days, day)
	return nil
}

// 相同端点先合并增减量，避免把首尾相接的执行块误判为冲突。
func (d *analysisDay) scan(loc *time.Location, a, b int64, points map[int64]int) {
	times := make([]int64, 0, len(points))
	for t := range points {
		times = append(times, t)
	}
	slices.Sort(times)
	format := func(t int64) string { return time.Unix(t, 0).In(loc).Format(time.RFC3339) }
	var prev int64
	active := 0
	for j, t := range times {
		appendSlot := func(list []timeSlot) []timeSlot {
			start, end := format(prev), format(t)
			if n := len(list); n > 0 && list[n-1].End == start {
				list[n-1].End = end
				return list
			}
			return append(list, timeSlot{start, end})
		}
		if j > 0 && active > 0 {
			d.Busy += t - prev
		}
		if j > 0 && active > 1 {
			d.Conflict += t - prev
			d.Conflicts = appendSlot(d.Conflicts)
		}
		if j > 0 && active == 0 && prev >= a && t <= b {
			d.Free += t - prev
			d.FreeSlots = appendSlot(d.FreeSlots)
		}
		active += points[t]
		prev = t
	}
}
