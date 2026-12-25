package assistant

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/finance"
)

var (
	advisorDay      = regexp.MustCompile(`(?:(\d{4})[-年/](\d{1,2})[月/-](\d{1,2})|(\d{1,2})[月/](\d{1,2}))[日号]?`)
	advisorMonth    = regexp.MustCompile(`(?:(\d{4})[-年/])?(\d{1,2})月|(\d{4})-(\d{2})`)
	advisorYear     = regexp.MustCompile(`(\d{4})年`)
	advisorRecent   = regexp.MustCompile(`(?:最近|近|过去)([0-9]{1,4}|[零一二两三四五六七八九十]{1,3})个?(天|日|周|月|年)`)
	advisorUntil    = regexp.MustCompile(`(?:至|到|截至)(?:今日|今天|现在|目前)|以来|至今`)
	advisorRelative = regexp.MustCompile(`今天|今日|昨天|昨日|前天|上周[一二三四五六日天]|本周|这周|上周|上星期|本星期|本月|这个月|这月|上个月|上月|本季度|本季|上个季度|上季度|上季|今年|本年|去年|上年|前年`)
	badRange        = errors.New("请写明有效的起止日期，查询范围限五年内，例如 2025-01-01 至 2025-03-31")
)

func calendarDate(year, month, day int) time.Time {
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}
func number(s string) int { n, _ := strconv.Atoi(s); return n }
func namedYear(s string, y int) int {
	switch {
	case strings.Contains(s, "去年") || strings.Contains(s, "上年"):
		return y - 1
	case strings.Contains(s, "前年"):
		return y - 2
	}
	return y
}

func explicitPeriod(text string, today time.Time) (time.Time, time.Time, string, error) {
	y := namedYear(text, today.Year())
	var start, end time.Time
	days := advisorDay.FindAllStringSubmatch(text, -1)
	if len(days) > 0 {
		if len(days) > 2 {
			return start, end, "", badRange
		}
		for i, d := range days {
			if d[1] != "" {
				y = number(d[1])
			}
			m, n := number(d[2]+d[4]), number(d[3]+d[5])
			end = calendarDate(y, m, n)
			if int(end.Month()) != m || end.Day() != n {
				return start, end, "", badRange
			}
			if i == 0 {
				start = end
			}
		}
		if len(days) == 1 {
			return start, end, "day", nil
		}
		return start, end, "custom", nil
	}
	months := advisorMonth.FindAllStringSubmatch(text, -1)
	if len(months) > 0 {
		if len(months) > 2 {
			return start, end, "", badRange
		}
		for i, m := range months {
			if m[1]+m[3] != "" {
				y = number(m[1] + m[3])
			}
			month := number(m[2] + m[4])
			if month < 1 || month > 12 {
				return start, end, "", badRange
			}
			if i == 0 {
				start = calendarDate(y, month, 1)
			}
			end = calendarDate(y, month+1, 0)
		}
		if len(months) == 1 {
			return start, end, "month", nil
		}
		return start, end, "custom", nil
	}
	years := advisorYear.FindAllStringSubmatch(text, -1)
	if len(years) > 0 {
		start = calendarDate(number(years[0][1]), 1, 1)
		end = calendarDate(number(years[len(years)-1][1]), 12, 31)
		if len(years) == 1 {
			return start, end, "year", nil
		}
		return start, end, "custom", nil
	}
	return start, end, "", nil
}

func (t *ledgerTurn) advisorPeriod(text string, q *finance.InsightQuery) error {
	today, _ := time.Parse(time.DateOnly, t.Today)
	month := t.monthStart()
	first := calendarDate(today.Year(), int(today.Month()), 1)
	start, end, unit, err := explicitPeriod(advisorRecent.ReplaceAllString(text, ""), today)
	if err != nil {
		return err
	}
	recent := advisorRecent.FindStringSubmatch(text)
	rel := advisorRelative.FindString(text)
	switch {
	case q.Kind == "forecast":
		if unit != "" || rel != "" || strings.Contains(text, "下周") || strings.Contains(text, "明年") || strings.Contains(text, "下季度") {
			return errors.New("预测仅支持下个账期，例如「预测下月支出」")
		}
		start, end, unit = t.periodStart(month, 1), t.periodStart(month, 2).AddDate(0, 0, -1), "month"
	case strings.Contains(text, "下月") || strings.Contains(text, "下个月") || strings.Contains(text, "下周") || strings.Contains(text, "明天") || strings.Contains(text, "明年"):
		return errors.New("未来尚无实际收支，可查询「预测下月支出」")
	case unit != "":
	case recent != nil:
		n := parseHour(recent[1])
		if n <= 0 || n > 1827 {
			return badRange
		}
		end, unit = today, "custom"
		switch recent[2] {
		case "天", "日":
			start = end.AddDate(0, 0, 1-n)
		case "周":
			start = end.AddDate(0, 0, 1-7*n)
		case "月", "年":
			if recent[2] == "年" {
				n *= 12
			}
			if n > 60 {
				return badRange
			}
			if q.Kind == "fixed" {
				start, end = t.periodStart(month, -n), month.AddDate(0, 0, -1)
			} else {
				base := first.AddDate(0, -n, 0)
				start = base.AddDate(0, 0, min(today.Day(), base.AddDate(0, 1, -1).Day()))
			}
		}
	case rel == "":
		switch {
		case q.Kind == "fixed":
			start, end, unit = t.periodStart(month, -3), month.AddDate(0, 0, -1), "custom"
		case q.Kind == "savings" && (strings.Contains(text, "每月") || strings.Contains(text, "每个月") || strings.Contains(text, "月度")):
			start, end, unit = month, today, "month"
		case strings.Contains(text, "年度") || strings.Contains(text, "年报") || q.Kind == "savings":
			start, end, unit = calendarDate(today.Year(), 1, 1), today, "year"
		default:
			start, end, unit = month, today, "month"
		}
	default:
		end = today
		switch rel {
		case "今天", "今日":
			start, unit = today, "day"
		case "昨天", "昨日", "前天":
			offset := -1
			if rel == "前天" {
				offset = -2
			}
			start = today.AddDate(0, 0, offset)
			end, unit = start, "day"
		case "本周", "这周", "上周", "上星期", "本星期":
			unit = "week"
			start = today.AddDate(0, 0, -(int(today.Weekday())+7-int(t.Settings.WeekStart))%7)
			if strings.HasPrefix(rel, "上") {
				start, end = start.AddDate(0, 0, -7), start.AddDate(0, 0, -1)
			}
		case "本月", "这个月", "这月":
			start, unit = month, "month"
		case "上月", "上个月":
			start, end, unit = t.periodStart(month, -1), month.AddDate(0, 0, -1), "month"
		case "本季度", "本季", "上个季度", "上季度", "上季":
			start, unit = first.AddDate(0, -(int(first.Month())-1)%3, 0), "quarter"
			if strings.HasPrefix(rel, "上") {
				start, end = start.AddDate(0, -3, 0), start.AddDate(0, 0, -1)
			}
		case "今年", "本年", "去年", "上年", "前年":
			y := namedYear(rel, today.Year())
			start, end, unit = calendarDate(y, 1, 1), calendarDate(y, 12, 31), "year"
		default:
			start, _ = time.Parse(time.DateOnly, ledgerDate(rel, t.now))
			end, unit = start, "day"
		}
	}
	if q.Kind != "forecast" && advisorUntil.MatchString(text) {
		end, unit = today, "custom"
	}
	q.From, q.To, q.Period = start.Format(time.DateOnly), end.Format(time.DateOnly), unit
	if q.Kind != "forecast" && q.To > t.Today {
		q.To = t.Today
	}
	if q.From < "1900-01-01" || q.From > q.To || q.To > start.AddDate(5, 0, -1).Format(time.DateOnly) {
		return badRange
	}
	return nil
}
