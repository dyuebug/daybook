package tasks

import (
	"context"
	"math"
	"slices"
)

type habitReportData struct {
	habitReportWindow
	Options         []reportOption `json:"options"`
	CategoryOptions []string       `json:"categoryOptions"`
	Summary         reportScore    `json:"summary"`
	Previous        *reportPeriod  `json:"previous,omitempty"`
	CompletionDelta *int           `json:"completionDelta"`
	Items           []reportItem   `json:"items"`
	Categories      []reportGroup  `json:"categories"`
	Days            []reportCell   `json:"days"`
	Weekdays        []reportRate   `json:"weekdays,omitempty"`
	Streak          *reportStreak  `json:"streak,omitempty"`
	Export          *reportExport  `json:"export,omitempty"`
}

type reportPeriod struct {
	From    string      `json:"from"`
	To      string      `json:"to"`
	Summary reportScore `json:"summary"`
}

type reportOption struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	Color    string `json:"color"`
	Category string `json:"category"`
	Archived bool   `json:"archived"`
}

type reportItem struct {
	reportOption
	reportScore
	Unit string `json:"unit"`
}

type reportGroup struct {
	Name string `json:"name"`
	reportScore
}

type reportRate struct {
	habitScore
	Rate       *int `json:"rate"`
	Completion *int `json:"completion"`
	sum        float64
}

func (r *reportRate) addResult(done bool, completion float64) {
	r.add(done)
	r.sum += completion
}

func (r *reportRate) finish() {
	if r.Planned == 0 {
		return
	}
	rate := (100*r.Done + r.Planned/2) / r.Planned
	avg := int(math.Round(100 * r.sum / float64(r.Planned)))
	r.Rate, r.Completion = &rate, &avg
}

type reportScore struct {
	reportRate
	Settled struct {
		reportRate
		InProgress int `json:"inProgress"`
		Transition int `json:"transition"`
	} `json:"settled"`
	closed habitSettlement
}

func (s *reportScore) include(d habitDay) {
	s.addResult(d.PeriodDone, d.PeriodCompletion)
	s.closed.include(d)
}

func (s *reportScore) finish() {
	s.reportRate.finish()
	s.Settled.InProgress = s.closed.InProgress
	s.Settled.Transition = s.closed.Transition
	s.Settled.habitScore, s.Settled.sum = s.closed.habitScore, s.closed.sum
	s.Settled.finish()
}

type reportCell struct {
	reportRate
	Date     string `json:"date"`
	State    string `json:"state"`
	Recorded int    `json:"recorded"`
}

// 周目标只按该日的实际贡献着色，不能把整周达标状态铺满七天。
func (c *reportCell) include(d habitDay, single, fullDay bool) {
	if single {
		c.State = d.State
	}
	if !d.Planned {
		return
	}
	// 全部或分类的连续页按全勤日展示，完整周只在周日贡献整周的结算结果。
	if fullDay {
		if !countsForFullDay(d) {
			return
		}
		d.Completion = d.PeriodCompletion
		// 整周只有显式零也是已记录，跳过不算记录。
		d.Recorded = d.periodRecorded
	}
	if d.Recorded {
		c.Recorded++
	}
	c.addResult(d.Completion == 1, d.Completion)
}

func (c *reportCell) finish(single bool) {
	c.reportRate.finish()
	if single || c.Planned == 0 {
		return
	}
	switch {
	case c.Done == c.Planned:
		c.State = "done"
	case c.sum > 0:
		c.State = "partial"
	case c.Recorded > 0:
		c.State = "failed"
	default:
		c.State = "unrecorded"
	}
}

type reportStreak struct {
	Current int    `json:"current"`
	Longest int    `json:"longest"`
	Total   int    `json:"total"`
	Unit    string `json:"unit"`
}

func (s *reportStreak) include(done, closed bool) {
	if done {
		s.Current++
		s.Total++
		s.Longest = max(s.Longest, s.Current)
	} else if closed {
		s.Current = 0
	}
}

func (out *habitReportData) populate(ctx context.Context, list []*habit, q habitReportQuery) error {
	out.Options = []reportOption{}
	out.CategoryOptions = []string{}
	out.Items = []reportItem{}
	out.Categories = []reportGroup{}
	if q.view == "streak" {
		out.Streak = &reportStreak{Unit: "天"}
	} else {
		out.Weekdays = make([]reportRate, 7)
		if out.Prev != "" {
			out.Previous = &reportPeriod{From: out.Prev, To: habitISO(habitDate(out.From).AddDate(0, 0, -1))}
		}
	}
	first, last := habitISO(out.firstWeek()), out.To
	single := q.id != 0
	var selected []*habit
	groups := map[string]int{}
	seen := map[string]bool{}
	for _, h := range list {
		opt := reportOption{h.ID, h.Name, h.Icon, h.Color, h.Category, h.Archived}
		out.Options = append(out.Options, opt)
		if !seen[h.Category] {
			seen[h.Category] = true
			out.CategoryOptions = append(out.CategoryOptions, h.Category)
		}
		if single && q.id != h.ID || q.filterCategory && q.category != h.Category {
			continue
		}
		selected = append(selected, h)
		if !single && out.Streak != nil {
			first, last = min(first, h.StartDate), max(last, out.Today)
		}
		out.Items = append(out.Items, reportItem{reportOption: opt})
		if _, ok := groups[h.Category]; !ok {
			groups[h.Category] = len(out.Categories)
			out.Categories = append(out.Categories, reportGroup{Name: h.Category})
		}
	}
	slices.Sort(out.CategoryOptions)
	if single && len(selected) == 0 {
		return ErrNotFound
	}
	if single && out.Streak != nil {
		stats := selected[0].stats(out.Today, out.Today)
		out.Streak = &reportStreak{Current: stats.Streak, Longest: stats.Longest, Total: stats.completedPeriods, Unit: stats.StreakUnit}
	}

	if err := out.scan(ctx, selected, groups, single, first, last); err != nil {
		return err
	}
	out.Summary.finish()
	for i := range out.Weekdays {
		out.Weekdays[i].finish()
	}
	if prev := out.Previous; prev != nil {
		prev.Summary.finish()
		if a, b := out.Summary.Completion, prev.Summary.Completion; a != nil && b != nil {
			delta := *a - *b
			out.CompletionDelta = &delta
		}
	}
	for i := range out.Items {
		it := &out.Items[i]
		it.finish()
		if it.Unit == "" {
			it.Unit = "期"
		}
	}
	for i := range out.Categories {
		out.Categories[i].finish()
	}
	return nil
}

func (out *habitReportData) scan(ctx context.Context, selected []*habit, groups map[string]int, single bool, first, last string) error {
	lastWeek := make([]string, len(selected))
	end := habitDate(last)
	for t := habitDate(first); !t.After(end); t = t.AddDate(0, 0, 1) {
		if err := ctx.Err(); err != nil {
			return err
		}
		day := habitISO(t)
		week := habitISO(habitMonday(t))
		cell := reportCell{Date: day, State: "non_plan"}
		if day > out.Today {
			cell.State = "future"
		}
		inRange := day >= out.From && day <= out.To
		inPrevious := out.Previous != nil && day >= out.Previous.From && day <= out.Previous.To
		var fullDay habitScore
		for i, h := range selected {
			if !inRange && (day < h.StartDate || h.EndDate != "" && day > h.EndDate) {
				continue
			}
			d := h.day(day)
			if inRange && !(out.Range == "today" && h.Archived) {
				cell.include(d, single, out.View == "streak" && !single)
			}
			if !d.Planned {
				continue
			}
			if !single && out.Streak != nil && countsForFullDay(d) {
				fullDay.add(d.Done)
			}
			// 周期按首个有效计划日归属。今日看板包含当天在执行的周目标。
			if d.Goal.Kind == "weekly" && out.Range != "today" {
				if lastWeek[i] == week {
					continue
				}
				lastWeek[i] = week
			}
			if inRange && !(out.Range == "today" && h.Archived) {
				out.include(d, i, groups[h.Category])
			} else if inPrevious {
				out.Previous.Summary.include(d)
			}
		}
		if fullDay.Planned > 0 {
			out.Streak.include(fullDay.Done == fullDay.Planned, day < out.Today)
		}
		if inRange {
			// 周一至周日分别累计每日原始贡献，避免对已取整的日百分比再次平均。
			if out.Weekdays != nil {
				weekday := &out.Weekdays[habitWeekday(t)-1]
				weekday.Planned += cell.Planned
				weekday.Done += cell.Done
				weekday.sum += cell.sum
			}
			cell.finish(single)
			out.Days = append(out.Days, cell)
		}
	}
	return nil
}

func (out *habitReportData) include(d habitDay, idx, group int) {
	item := &out.Items[idx]
	unit := "天"
	if d.Goal.Kind == "weekly" {
		unit = "周"
	}
	if item.Unit != "" && item.Unit != unit {
		unit = "期"
	}
	item.Unit = unit
	item.include(d)
	out.Summary.include(d)
	out.Categories[group].include(d)
}
