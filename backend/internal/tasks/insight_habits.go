package tasks

import (
	"database/sql"
	"time"
)

type habitScore struct {
	Done    int `json:"done"`
	Planned int `json:"planned"`
}

func (s *habitScore) add(done bool) {
	s.Planned++
	if done {
		s.Done++
	}
}

type habitOverview struct {
	habitScore
	TodayDone    int `json:"todayDone"`
	TodayPlanned int `json:"todayPlanned"`
}

// 保留原有含本期的汇总字段，另列已结算口径，避免把尚未结束的天或周算作失败。
type habitSettlement struct {
	habitScore
	InProgress        int      `json:"inProgress"`
	Transition        int      `json:"transition"`
	Unrecorded        int      `json:"unrecorded"`
	CompletionRate    *float64 `json:"completionRate"`
	AverageCompletion *float64 `json:"averageCompletion"`
	sum               float64
}

func (s *habitSettlement) include(d habitDay) {
	if d.Transition {
		s.Transition++
		return
	}
	if !d.Closed {
		s.InProgress++
		return
	}
	s.add(d.PeriodDone)
	s.sum += d.PeriodCompletion
	if !d.Recorded && (d.Goal.Kind != "weekly" || d.Progress == 0) {
		s.Unrecorded++
	}
}

func (s *habitSettlement) finish() {
	if s.Planned > 0 {
		rate, avg := float64(s.Done)/float64(s.Planned), s.sum/float64(s.Planned)
		s.CompletionRate, s.AverageCompletion = &rate, &avg
	}
}

type habitPeriod struct {
	Date string `json:"date"`
	habitScore
}

type habitBreakdown struct {
	ID       int64           `json:"id"`
	Name     string          `json:"name"`
	Archived bool            `json:"archived"`
	Streak   int             `json:"streak"`
	Longest  int             `json:"longest"`
	Unit     string          `json:"unit"`
	Category string          `json:"category"`
	Settled  habitSettlement `json:"settled"`
	habitScore
}

type habitHeatDay struct {
	Date string  `json:"date"`
	IDs  []int64 `json:"ids"`
}

type habitReport struct {
	habitOverview
	Settled habitSettlement  `json:"settled"`
	Weeks   []habitPeriod    `json:"weeks"`
	Months  []habitPeriod    `json:"months"`
	Items   []habitBreakdown `json:"items"`
	Days    []habitHeatDay   `json:"days"`
}

func insightHabitOverview(tx *sql.Tx, w insightWindow) (any, error) {
	report, err := habitInsights(tx, w, false)
	return report.habitOverview, err
}

func insightHabits(tx *sql.Tx, w insightWindow) (any, error) {
	return habitInsights(tx, w, true)
}

// 选区涉及的周按整周累计。今日看板只额外需要本周，当前及最长连续需要全部历史。
func habitRanges(start, end, today time.Time, details bool) []habitEntryRange {
	if details {
		return []habitEntryRange{{firstHabitGoal, habitISO(today)}}
	}
	current := habitMonday(today)
	if start.After(today) {
		return []habitEntryRange{{habitISO(current), habitISO(today)}}
	}
	first := habitISO(habitMonday(start))
	last := habitMonday(end.AddDate(0, 0, -1)).AddDate(0, 0, 6)
	if last.AddDate(0, 0, 1).Before(current) {
		return []habitEntryRange{{first, habitISO(last)}, {habitISO(current), habitISO(today)}}
	}
	return []habitEntryRange{{first, habitISO(today)}}
}

func habitInsights(tx *sql.Tx, w insightWindow, details bool) (habitReport, error) {
	out := habitReport{Weeks: []habitPeriod{}, Months: []habitPeriod{}, Items: []habitBreakdown{}, Days: []habitHeatDay{}}
	// 进入习惯域后只处理个人时区的自然日标签，避免夏令时的 23/25 小时日偏移。
	today := habitDate(habitISO(w.Today))
	start, end := habitDate(habitISO(w.Start)), habitDate(habitISO(w.End))
	if end.After(today) {
		end = today.AddDate(0, 0, 1)
	}
	list, err := readHabitData(tx, 0, habitRead{today: habitISO(today), periods: habitRanges(start, end, today, details)})
	if err != nil {
		return out, err
	}
	todayKey := habitISO(today)
	for _, h := range list {
		day := h.day(todayKey)
		if !h.Archived && day.Planned {
			out.TodayPlanned++
			if day.Done {
				out.TodayDone++
			}
		}
		if details {
			stats := h.stats(todayKey, todayKey)
			out.Items = append(out.Items, habitBreakdown{ID: h.ID, Name: h.Name, Archived: h.Archived, Category: h.Category,
				Streak: stats.Streak, Longest: stats.Longest, Unit: stats.StreakUnit})
		}
	}

	// 从周一开始识别各习惯的首个有效计划日，起点之前的周目标不能重复算入另一个月。
	lastWeek := make([]string, len(list))
	for d := habitMonday(start); d.Before(end); d = d.AddDate(0, 0, 1) {
		date, week := habitISO(d), habitISO(habitMonday(d))
		include := !d.Before(start)
		if details && include {
			out.Days = append(out.Days, habitHeatDay{date, []int64{}})
			out.Weeks = habitPeriodAt(out.Weeks, week)
			out.Months = habitPeriodAt(out.Months, date[:7])
		}
		for i, h := range list {
			day := h.day(date)
			if details && include && day.Planned && day.Recorded {
				heat := &out.Days[len(out.Days)-1]
				heat.IDs = append(heat.IDs, h.ID)
			}
			if !day.Planned || day.Goal.Kind == "weekly" && lastWeek[i] == week {
				continue
			}
			if day.Goal.Kind == "weekly" {
				lastWeek[i] = week
			}
			if !include {
				continue
			}
			out.add(day.Done)
			if details {
				out.Settled.include(day)
				out.Items[i].Settled.include(day)
				out.Items[i].add(day.Done)
				out.Weeks[len(out.Weeks)-1].add(day.Done)
				out.Months[len(out.Months)-1].add(day.Done)
			}
		}
	}
	out.Settled.finish()
	for i := range out.Items {
		out.Items[i].Settled.finish()
	}
	return out, nil
}

func habitPeriodAt(periods []habitPeriod, date string) []habitPeriod {
	if len(periods) == 0 || periods[len(periods)-1].Date != date {
		periods = append(periods, habitPeriod{Date: date})
	}
	return periods
}
