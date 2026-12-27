package tasks

import (
	"slices"
	"strings"
	"time"
)

type habitDay struct {
	Date     string    `json:"date"`
	Planned  bool      `json:"planned"`
	Amount   float64   `json:"amount"`
	Progress float64   `json:"progress"`
	Note     string    `json:"note"`
	Done     bool      `json:"done"`
	Goal     habitGoal `json:"goal"`
}
type habitStats struct {
	Streak      int     `json:"streak"`
	Longest     int     `json:"longest"`
	Total       float64 `json:"total"`
	WeekAmount  float64 `json:"weekAmount"`
	WeekDone    float64 `json:"weekDone"`
	WeekTarget  float64 `json:"weekTarget"`
	MonthDone   int     `json:"monthDone"`
	MonthTarget int     `json:"monthTarget"`
	MonthRate   int     `json:"monthRate"`
	StreakUnit  string  `json:"streakUnit"`
	MonthUnit   string  `json:"monthUnit"`
}

func (h *habit) goalAt(date string) habitGoal {
	i := len(h.goals) - 1
	for i > 0 && h.goals[i].since > date {
		i--
	}
	return h.goals[i].habitGoal
}

func (h *habit) planned(date string, g habitGoal) bool {
	if date < h.StartDate {
		return false
	}
	for _, p := range h.pauses {
		if p.since <= date && (p.until == "" || date < p.until) {
			return false
		}
	}
	return g.Kind != "weekdays" || slices.Contains(g.Weekdays, habitWeekday(habitDate(date)))
}
func (h *habit) day(date string) habitDay {
	e := h.entries[date]
	g := h.goalAt(date)
	planned := h.planned(date, g)
	progress := e.amount
	if g.Kind == "weekly" {
		progress = h.weeks[habitISO(habitMonday(habitDate(date)))]
	}
	return habitDay{date, planned, float64(e.amount) / 1000, float64(progress) / 1000, e.note, planned && progress >= habitUnits(g.Target), g}
}

// 统计以所选日期所在周和月份为窗口。周目标按该周第一个有效计划日归月。
// 今日或本周仍未结束时，未达标只保留之前连续数，不提前令连续数归零。
func (h *habit) stats(date, today string) habitStats {
	var out habitStats
	selectedUnit := h.goalAt(date).Unit
	var total int64
	for day, e := range h.entries {
		if day <= today && h.goalAt(day).Unit == selectedUnit {
			total += e.amount
		}
	}
	out.Total = float64(total) / 1000
	monday := habitMonday(habitDate(date))
	out.WeekAmount = float64(h.weeks[habitISO(monday)]) / 1000
	for i := 0; i < 7; i++ {
		day := h.day(habitISO(monday.AddDate(0, 0, i)))
		if !day.Planned {
			continue
		}
		if day.Goal.Kind == "weekly" {
			out.WeekTarget = day.Goal.Target
			out.WeekDone = out.WeekAmount
			break
		}
		out.WeekTarget++
		if day.Date <= today && day.Done {
			out.WeekDone++
		}
	}
	// 当修改跨越按日和按周两种目标时，不混算天数和周数。
	weekly := h.goalAt(today).Kind == "weekly"
	out.StreakUnit = "天"
	if weekly {
		out.StreakUnit = "周"
	}
	lastWeek := ""
	currentWeek := habitISO(habitMonday(habitDate(today)))
	end := habitDate(today)
	if h.Archived {
		for _, p := range h.pauses {
			if p.until == "" && p.since <= today {
				end = habitDate(p.since).AddDate(0, 0, -1)
			}
		}
	}
	for d := habitDate(h.StartDate); !d.After(end); d = d.AddDate(0, 0, 1) {
		key := habitISO(d)
		goal := h.goalAt(key)
		if !h.planned(key, goal) {
			continue
		}
		amount := h.entries[key].amount
		closed := key < today
		if goal.Kind == "weekly" {
			week := habitISO(habitMonday(d))
			if week == lastWeek {
				continue
			}
			lastWeek = week
			amount = h.weeks[week]
			closed = week < currentWeek
		}
		done := amount >= habitUnits(goal.Target)
		if key[:7] == date[:7] {
			unit := "天"
			if goal.Kind == "weekly" {
				unit = "周"
			}
			if out.MonthUnit == "" {
				out.MonthUnit = unit
			} else if out.MonthUnit != unit {
				out.MonthUnit = "期"
			}
			out.MonthTarget++
			if done {
				out.MonthDone++
			}
		}
		if weekly != (goal.Kind == "weekly") {
			out.Streak = 0
			continue
		}
		if done {
			out.Streak++
			out.Longest = max(out.Streak, out.Longest)
		} else if closed {
			out.Streak = 0
		}
	}
	if out.MonthTarget > 0 {
		out.MonthRate = (100*out.MonthDone + out.MonthTarget/2) / out.MonthTarget
	}
	return out
}
func (h *habit) history(offset int) ([]habitDay, bool) {
	keys := make([]string, 0, len(h.entries))
	for key := range h.entries {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b string) int { return strings.Compare(b, a) })
	days := []habitDay{}
	end := min(len(keys), offset+50)
	for i := offset; i < end; i++ {
		days = append(days, h.day(keys[i]))
	}
	return days, end < len(keys)
}
func (h *habit) month(date string) []habitDay {
	start := habitDate(date[:7] + "-01")
	end := start.AddDate(0, 1, 0)
	days := make([]habitDay, 0, 31)
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		days = append(days, h.day(d.Format(time.DateOnly)))
	}
	return days
}
