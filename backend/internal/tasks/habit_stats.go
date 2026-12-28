package tasks

import (
	"slices"
	"strings"
	"time"
)

type habitDay struct {
	Date             string    `json:"date"`
	Planned          bool      `json:"planned"`
	Amount           float64   `json:"amount"`
	Progress         float64   `json:"progress"`
	Note             string    `json:"note"`
	Done             bool      `json:"done"`
	Goal             habitGoal `json:"goal"`
	Step             float64   `json:"step"`
	Recorded         bool      `json:"recorded"`
	State            string    `json:"state"`
	Completion       float64   `json:"completion"`
	PeriodCompletion float64   `json:"periodCompletion"`
	PeriodDone       bool      `json:"periodDone"`
	Closed           bool      `json:"closed"`
	Transition       bool      `json:"transition,omitempty"`
	periodRecorded   bool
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

	completedPeriods int // 只累计与当前连续单位一致的达标期，不改变旧接口 JSON。
}

func (h *habit) goalAt(date string) habitGoal {
	i := len(h.goals) - 1
	for i > 0 && h.goals[i].since > date {
		i--
	}
	return h.goals[i].habitGoal
}

// 空状态代表排期内。写入校验只看排期，以便能重新编辑一个已跳过的日期。
func (h *habit) outsidePlan(date string, g habitGoal) string {
	if date < h.StartDate {
		return "before_start"
	}
	if h.EndDate != "" && date > h.EndDate {
		return "ended"
	}
	for _, p := range h.pauses {
		if p.since <= date && (p.until == "" || date < p.until) {
			return "paused"
		}
	}
	if g.Kind == "weekdays" && !slices.Contains(g.Weekdays, habitWeekday(habitDate(date))) {
		return "non_plan"
	}
	return ""
}

func (h *habit) planned(date string, g habitGoal) bool {
	return h.outsidePlan(date, g) == ""
}

func (g habitGoal) met(amount int64, recorded bool) bool {
	if g.limited() {
		return recorded && amount <= habitUnits(g.Target)
	}
	return amount > 0 && amount >= habitUnits(g.Target)
}

func (g habitGoal) completion(amount int64, recorded bool) float64 {
	if g.met(amount, recorded) {
		return 1
	}
	if g.limited() || habitUnits(g.Target) <= 0 {
		return 0
	}
	return float64(amount) / float64(habitUnits(g.Target))
}

// 步长属于最新配置。回看历史或新目标尚未生效时，旧目标可能只允许整数或布尔值。
func (h *habit) stepFor(g habitGoal) float64 {
	if h.Step > 0 && g.validAmount(h.Step) {
		return h.Step
	}
	return 1
}

func (h *habit) day(date string) habitDay {
	e, exists := h.entries[date]
	g := h.goalAt(date)
	d := habitDay{Date: date, Goal: g, Step: h.stepFor(g), Amount: float64(e.amount) / 1000, Note: e.note, Recorded: exists && !e.skipped}
	d.State = h.outsidePlan(date, g)
	if h.today != "" && date > h.today {
		d.State = "future"
	}
	if d.State != "" {
		return d
	}
	if e.skipped {
		d.State = "skipped"
		return d
	}
	d.Planned = true
	d.periodRecorded = d.Recorded
	d.Closed = date < h.today
	progress := e.amount
	if g.Kind == "weekly" {
		monday := habitMonday(habitDate(date))
		progress, d.periodRecorded = h.weeks[habitISO(monday)]
		sunday := habitISO(monday.AddDate(0, 0, 6))
		d.Closed = sunday < h.today
		d.Transition = h.StartDate > habitISO(monday) || h.EndDate != "" && h.EndDate < sunday
	}
	// 保留旧 Done/Progress 的周累计语义。日格只根据当天贡献着色。
	d.Progress = float64(progress) / 1000
	d.PeriodDone = g.met(progress, d.Recorded)
	d.Done = d.PeriodDone
	d.Completion = g.completion(e.amount, d.Recorded)
	d.PeriodCompletion = g.completion(progress, d.Recorded)
	switch {
	case !d.Recorded:
		d.State = "unrecorded"
	case g.Kind == "weekly" && e.amount > 0:
		d.State = "contributed"
	case d.Completion == 1:
		d.State = "done"
	case d.Completion > 0:
		d.State = "partial"
	default:
		d.State = "failed"
	}
	return d
}

// 统计以所选日期所在周和月份为窗口。周目标按该周第一个有效计划日归月。
// 今日或本周仍未结束时，未达标只保留之前连续数，不提前令连续数归零。
func (h *habit) stats(date, today string) habitStats {
	var out habitStats
	selectedUnit := h.goalAt(date).Unit
	monday := habitMonday(habitDate(date))
	first, last := habitISO(monday), habitISO(monday.AddDate(0, 0, 6))
	var total, weekAmount int64
	for day, e := range h.entries {
		if day <= today && h.goalAt(day).Unit == selectedUnit {
			total += e.amount
			if day >= first && day <= last {
				weekAmount += e.amount
			}
		}
	}
	out.Total = float64(total) / 1000
	out.WeekAmount = float64(weekAmount) / 1000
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
	if h.EndDate != "" && h.EndDate < today {
		end = habitDate(h.EndDate)
	}
	if h.Archived {
		for _, p := range h.pauses {
			if p.until == "" && p.since <= today {
				end = habitDate(p.since).AddDate(0, 0, -1)
			}
		}
	}
	for d := habitDate(h.StartDate); !d.After(end); d = d.AddDate(0, 0, 1) {
		key := habitISO(d)
		day := h.day(key)
		goal := day.Goal
		if !day.Planned {
			continue
		}
		closed := key < today
		if goal.Kind == "weekly" {
			week := habitISO(habitMonday(d))
			if week == lastWeek {
				continue
			}
			lastWeek = week
			closed = week < currentWeek
		}
		done := day.Done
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
			out.completedPeriods++
			out.Streak++
			out.Longest = max(out.Streak, out.Longest)
		} else if closed && !day.Transition {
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
		day := h.day(keys[i])
		// 切换时区回退时，历史保留此前记录的原日结果，日历及统计仍排除未来日。
		if day.State == "future" && day.Goal.Kind != "weekly" && day.Recorded {
			day.Done = day.Goal.met(h.entries[day.Date].amount, true)
		}
		days = append(days, day)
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
