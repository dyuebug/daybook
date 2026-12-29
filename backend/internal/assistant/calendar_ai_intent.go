package assistant

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// CalendarIntent 不含记录标识、版本、提醒、权限或任何写入指令。零值留给预览层展示默认值。
type CalendarIntent struct {
	// 仅供本机编辑，不在模型解码白名单内。
	HabitMinutes int    `json:"habitMinutes,omitempty"`
	Kind         string `json:"kind"`
	Title        string `json:"title,omitempty"`
	Date         string `json:"date,omitempty"`
	Until        string `json:"until,omitempty"`
	Time         string `json:"time,omitempty"`
	Frequency    string `json:"frequency,omitempty"`
	DueDate      string `json:"dueDate,omitempty"`
	Priority     string `json:"priority,omitempty"`
	After        string `json:"after,omitempty"`
	Before       string `json:"before,omitempty"`
	Preference   string `json:"preference,omitempty"`
	Duration     int    `json:"duration,omitempty"`
	Interval     int    `json:"interval,omitempty"`
	Count        int    `json:"count,omitempty"`
	Weekdays     []int  `json:"weekdays,omitempty"`
	AllDay       bool   `json:"allDay,omitempty"`
}

var (
	calendarRequestDay = regexp.MustCompile(`今天|明天|大后天|后天|昨天|前天|[0-9]{4}-[0-9]{2}-[0-9]{2}|(上上|下下|上|下|本|这)(?:周|星期)([一二三四五六日天])`)
	calendarReviewWeek = regexp.MustCompile(`上上周|下下周|上周|下周|本周|这周`)
	calendarWeeklyDay  = regexp.MustCompile(`每个?(?:周|星期)([一二三四五六日天])`)
	calendarWeekdays   = map[string]int{"一": 1, "二": 2, "三": 3, "四": 4, "五": 5, "六": 6, "日": 7, "天": 7}
)

// 周复盘的相对周按日历周一计算，避免模型跨年或跨月选错一周。
func (i *CalendarIntent) resolveReviewWeek(text, today string) {
	parts := calendarReviewWeek.FindAllString(text, 2)
	if len(parts) != 1 {
		return
	}
	delta := map[string]int{"上上周": -2, "上周": -1, "下周": 1, "下下周": 2}[parts[0]]
	day, _ := time.Parse(time.DateOnly, today)
	monday := day.AddDate(0, 0, delta*7-(int(day.Weekday())+6)%7)
	i.Date = monday.Format(time.DateOnly)
	i.Until = monday.AddDate(0, 0, 6).Format(time.DateOnly)
}

// 对无歧义的单个日期做本地核对。多日期表达仍依照完整范围和领域规则校验。
func (i CalendarIntent) matchesCalendarRequest(text, today string, weekStart int) bool {
	if i.Kind == "event" || i.Kind == "task" {
		text = strings.TrimSpace(strings.Replace(text, i.Title, "", 1))
		if nonActionRequest.MatchString(text) {
			return false
		}
	}
	if i.Kind == "event" {
		for _, match := range calendarWeeklyDay.FindAllStringSubmatch(text, -1) {
			n := calendarWeekdays[match[1]]
			if i.Frequency != "weekly" || !slices.Contains(i.Weekdays, n) && !calendarDayMatches(i.Date, n) {
				return false
			}
		}
	}
	dates := calendarRequestDay.FindAllStringSubmatch(text, 2)
	if len(dates) != 1 || i.Kind == "review" || i.Frequency != "" && i.Frequency != "none" {
		return true
	}
	day := i.Date
	base, _ := time.Parse(time.DateOnly, today)
	switch i.Kind {
	case "task":
		// 没有明确截止日的执行意愿，不能强制写成截止日期。
		day = i.DueDate
		if day == "" {
			return true
		}
	case "today":
		day = today
	case "tomorrow":
		day = base.AddDate(0, 0, 1).Format(time.DateOnly)
	}
	match := dates[0]
	want := match[0]
	if offset, ok := map[string]int{"前天": -2, "昨天": -1, "今天": 0, "明天": 1, "后天": 2, "大后天": 3}[want]; ok {
		want = base.AddDate(0, 0, offset).Format(time.DateOnly)
	} else if match[1] != "" {
		delta := map[string]int{"上上": -2, "上": -1, "下": 1, "下下": 2}[match[1]]
		weekday := (int(base.Weekday())+6)%7 + 1
		offset := 7*delta + (calendarWeekdays[match[2]]-weekStart+7)%7 - (weekday-weekStart+7)%7
		want = base.AddDate(0, 0, offset).Format(time.DateOnly)
	}
	return day == want || i.Until == want
}

func calendarDayMatches(day string, n int) bool {
	d, err := time.Parse(time.DateOnly, day)
	return err == nil && (int(d.Weekday())+6)%7+1 == n
}

func calendarDateOK(value string) bool {
	if value == "" {
		return true
	}
	day, err := time.Parse(time.DateOnly, value)
	return err == nil && day.Year() >= 1900 && day.Year() <= 9998
}

func calendarTextOK(value string, limit int) bool {
	return utf8.ValidString(value) && strings.TrimSpace(value) == value &&
		utf8.RuneCountInString(value) <= limit && strings.IndexFunc(value, unicode.IsControl) < 0
}

// ValidateCalendarIntent 解析与编辑共用。业务日期、时区、冲突及版本仍须由对应领域复核。
func ValidateCalendarIntent(i CalendarIntent) error {
	if i.HabitMinutes < 0 || i.HabitMinutes > 180 || i.HabitMinutes != 0 && i.Kind != "today" && i.Kind != "tomorrow" && i.Kind != "schedule" {
		return ErrCalendarIntent
	}
	if !calendarDateOK(i.Date) || !calendarDateOK(i.DueDate) || !calendarDateOK(i.Until) ||
		i.Until != "" && i.Until < i.Date || i.Duration < 0 || i.Duration > 1440 {
		return ErrCalendarIntent
	}
	for _, clock := range []string{i.Time, i.After, i.Before} {
		if clock == "" {
			continue
		}
		if _, err := time.Parse("15:04", clock); err != nil || len(clock) != 5 {
			return ErrCalendarIntent
		}
	}
	if i.Before != "" && i.Before <= i.After || !calendarTextOK(i.Preference, 120) {
		return ErrCalendarIntent
	}
	if i.Kind != "event" && (i.Frequency != "" || i.AllDay || i.Interval != 0 || i.Count != 0 || len(i.Weekdays) != 0) ||
		i.Kind != "task" && (i.Priority != "" || i.DueDate != "") {
		return ErrCalendarIntent
	}
	if i.Kind == "event" || i.Kind == "task" {
		if i.Title == "" || i.After != "" || i.Before != "" || i.Preference != "" {
			return ErrCalendarIntent
		}
	} else if i.Title != "" || i.Time != "" {
		return ErrCalendarIntent
	}
	switch i.Kind {
	case "event":
		return validateCalendarEvent(i)
	case "task":
		if !calendarTextOK(i.Title, 120) || i.Date != "" || i.Until != "" ||
			i.Priority != "" && (len(i.Priority) != 1 || i.Priority < "0" || i.Priority > "3") {
			return ErrCalendarIntent
		}
	case "agenda", "free", "conflicts":
		if i.Preference != "" {
			return ErrCalendarIntent
		}
	case "schedule", "today", "tomorrow":
		// 批量候选由服务端按时间窗与任务标题关键词筛选。
	case "review":
		if i.Preference != "" || i.After != "" || i.Before != "" || i.Duration != 0 {
			return ErrCalendarIntent
		}
	default:
		return ErrCalendarIntent
	}
	return nil
}

func validateCalendarEvent(i CalendarIntent) error {
	if !calendarTextOK(i.Title, 240) || i.AllDay && (i.Time != "" || i.Duration != 0) {
		return ErrCalendarIntent
	}
	switch i.Frequency {
	case "", "none":
		if i.Interval != 0 || i.Count != 0 || i.Until != "" {
			return ErrCalendarIntent
		}
	case "daily", "weekly", "monthly", "yearly":
		if i.Interval < 0 || i.Interval > 999 || i.Count < 0 || i.Count > 1000 || i.Count > 0 && i.Until != "" {
			return ErrCalendarIntent
		}
	default:
		return ErrCalendarIntent
	}
	if len(i.Weekdays) == 0 {
		return nil
	}
	if i.Frequency != "weekly" || len(i.Weekdays) > 7 {
		return ErrCalendarIntent
	}
	var seen [8]bool
	for _, day := range i.Weekdays {
		if day < 1 || day > 7 || seen[day] {
			return ErrCalendarIntent
		}
		seen[day] = true
	}
	if i.Date != "" {
		start, _ := time.Parse(time.DateOnly, i.Date)
		if !seen[(int(start.Weekday())+6)%7+1] {
			return ErrCalendarIntent
		}
	}
	return nil
}
