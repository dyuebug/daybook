package tasks

import (
	"fmt"
	"time"
)

type repeatRule struct {
	Unit     string `json:"unit"`
	Interval int    `json:"interval"`
	Weekdays []int  `json:"weekdays"`
	MonthDay int    `json:"monthDay"`
	Mode     string `json:"mode"`
	Until    string `json:"until"`
	Count    int    `json:"count"`
}

func (r repeatRule) validate(day string) error {
	if !ValidDate(day) {
		return fmt.Errorf("%w：请先设置开始或截止日期", ErrInvalid)
	}
	switch r.Unit {
	case "day", "weekday", "week", "month", "year":
	default:
		return ErrInvalid
	}
	if r.Interval < 1 || r.Interval > 999 || r.Unit == "weekday" && r.Interval != 1 ||
		r.Mode != "plan" && r.Mode != "completion" || r.Count < 0 || r.Count > 99999 ||
		r.MonthDay < 0 || r.MonthDay > 31 || r.MonthDay != 0 && r.Unit != "month" ||
		len(r.Weekdays) > 0 && r.Unit != "week" {
		return ErrInvalid
	}
	if r.Until != "" && (r.Count != 0 || !ValidDate(r.Until) || day > r.Until) {
		return fmt.Errorf("%w：结束日期不能早于本次日期，也不能同时限制次数", ErrInvalid)
	}
	var seen [8]bool
	for _, d := range r.Weekdays {
		if d < 1 || d > 7 || seen[d] {
			return ErrInvalid
		}
		seen[d] = true
	}
	return nil
}

// naturalDate 仅对已校验的民用日期做公历运算，避免夏令时改变天数。
func naturalDate(s string) time.Time {
	t, _ := time.Parse(time.DateOnly, s)
	return t
}

func (r repeatRule) nextDate(from time.Time, anchor int) time.Time {
	switch r.Unit {
	case "day":
		return from.AddDate(0, 0, r.Interval)
	case "weekday":
		for {
			from = from.AddDate(0, 0, 1)
			if from.Weekday() != time.Saturday && from.Weekday() != time.Sunday {
				return from
			}
		}
	case "week":
		// 先找本周余下的指定日期，再从下一个间隔周的周一开始。
		offset := 7 * r.Interval
		if len(r.Weekdays) > 0 {
			offset += 7
			today := (int(from.Weekday())+6)%7 + 1
			for _, day := range r.Weekdays {
				n := day - today
				if n <= 0 {
					n += 7 * r.Interval
				}
				offset = min(offset, n)
			}
		}
		return from.AddDate(0, 0, offset)
	default:
		months := r.Interval
		if r.Unit == "year" {
			months *= 12
		}
		if r.MonthDay > 0 {
			anchor = r.MonthDay
		}
		// 不能直接向 1 月 31 日加一个月。每次都使用原始锚点。
		end := time.Date(from.Year(), from.Month()+time.Month(months)+1, 0, 0, 0, 0, 0, time.UTC)
		return end.AddDate(0, 0, min(end.Day(), anchor)-end.Day())
	}
}

// 跳时缺口内取其后第一个存在的分钟，模板仍保留原时钟。
func repeatClock(day, clock string, loc *time.Location) string {
	if clock == "" {
		return ""
	}
	if _, err := TimePoint(day, clock, loc); err == nil {
		return clock
	}
	t := naturalDate(day)
	hhmm, _ := time.Parse("15:04", clock)
	t = t.Add(time.Duration(hhmm.Hour()*60+hhmm.Minute()) * time.Minute)
	for i := 0; i < 1440; i++ {
		t = t.Add(time.Minute)
		if t.Format(time.DateOnly) != day {
			break
		}
		c := t.Format("15:04")
		if _, err := TimePoint(day, c, loc); err == nil {
			return c
		}
	}
	return clock
}

func shiftRepeatDates(template Schedule, day time.Time) Schedule {
	ref, _ := template.Legacy()
	delta := int((day.Unix() - naturalDate(ref).Unix()) / 86400)
	shift := func(s string) string {
		if s == "" {
			return ""
		}
		return naturalDate(s).AddDate(0, 0, delta).Format(time.DateOnly)
	}
	template.StartDate = shift(template.StartDate)
	template.DueDate = shift(template.DueDate)
	return template
}

func repeatSchedule(template Schedule, day time.Time, loc *time.Location) Schedule {
	template = shiftRepeatDates(template, day)
	template.StartTime = repeatClock(template.StartDate, template.StartTime, loc)
	template.DueTime = repeatClock(template.DueDate, template.DueTime, loc)
	return template
}
