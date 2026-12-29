package calendar

import (
	"errors"
	"fmt"
	"time"
	_ "time/tzdata"
)

// Timing 的全天日期与定时时间均采用左闭右开区间。精确秒只由服务端派生。
type Timing struct {
	AllDay      bool   `json:"allDay"`
	StartDate   string `json:"startDate"`
	EndDate     string `json:"endDate"`
	StartTime   string `json:"startTime,omitempty"`
	EndTime     string `json:"endTime,omitempty"`
	Timezone    string `json:"timezone,omitempty"`
	StartOffset *int   `json:"startOffset,omitempty"`
	EndOffset   *int   `json:"endOffset,omitempty"`
	Rule        Rule   `json:"rule"`
	StartAt     *int64 `json:"-"`
	EndAt       *int64 `json:"-"`
}

type Window struct {
	From, Until   string
	Start, End    int64
	Zone          string
	Location      *time.Location
	summary       bool
	remindersOnly bool
}

const lastBoundary = "9999-01-01"
const wallLayout = "2006-01-02 15:04"

func Zone(name string) (*time.Location, error) {
	if name != "" && len(name) <= 128 {
		if loc, err := time.LoadLocation(name); err == nil {
			return loc, nil
		}
	}
	return nil, errors.New("时区无效")
}

func civilDay(date string, boundary bool) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil || d.Year() < 1900 || (d.Year() > 9998 && !(boundary && date == lastBoundary)) {
		return time.Time{}, errors.New("日期无效或超出支持范围")
	}
	return d, nil
}

func NewWindow(from, until, zone string) (Window, error) {
	loc, err := Zone(zone)
	if err != nil {
		return Window{}, err
	}
	a, e1 := civilDay(from, false)
	b, e2 := civilDay(until, true)
	if e1 != nil || e2 != nil || !a.Before(b) || b.After(a.AddDate(0, 0, 42)) {
		return Window{}, errors.New("日历查询范围必须为 1 至 42 个自然日")
	}
	return Window{From: from, Until: until, Start: midnight(a, loc), End: midnight(b, loc), Zone: zone, Location: loc}, nil
}

// NewYearWindow 只用于年度计数，不放宽明细接口的 42 日限制。
func NewYearWindow(year, zone string) (Window, error) {
	loc, err := Zone(zone)
	if err != nil {
		return Window{}, err
	}
	a, err := civilDay(year+"-01-01", false)
	if err != nil {
		return Window{}, err
	}
	b := a.AddDate(1, 0, 0)
	return Window{From: a.Format(time.DateOnly), Until: b.Format(time.DateOnly), Start: midnight(a, loc), End: midnight(b, loc), Zone: zone, Location: loc, summary: true}, nil
}

// Days 在民用日期上步进，跳时日、回拨日和被跳过的整日分别按实际长度裁剪。
func (w Window) Days() []Window {
	a, _ := civilDay(w.From, false)
	end, _ := civilDay(w.Until, true)
	var result []Window
	for start := w.Start; a.Before(end); {
		b := a.AddDate(0, 0, 1)
		next := midnight(b, w.Location)
		result = append(result, Window{From: a.Format(time.DateOnly), Until: b.Format(time.DateOnly), Start: start, End: next, Zone: w.Zone, Location: w.Location})
		a, start = b, next
	}
	return result
}

// 回拨产生两个相同的钟面时刻时，默认使用第一次。
func firstWall(value time.Time) time.Time {
	change, _ := value.ZoneBounds()
	if !change.IsZero() {
		_, previous := change.Add(-time.Second).Zone()
		_, current := value.Zone()
		if previous > current {
			earlier := value.Add(time.Duration(current-previous) * time.Second)
			if earlier.Before(change) {
				return earlier
			}
		}
	}
	return value
}

// 午夜跳时或整日跳过时，使用跳变后的第一个有效瞬间。
func afterGap(value time.Time, wall string) time.Time {
	before, after := value.ZoneBounds()
	if value.Format(wallLayout) < wall {
		return after
	}
	return before
}

func midnight(day time.Time, loc *time.Location) int64 {
	y, m, d := day.Date()
	value := time.Date(y, m, d, 0, 0, 0, 0, loc)
	wall := day.Format(time.DateOnly) + " 00:00"
	if value.Format(wallLayout) != wall || value.Second() != 0 {
		return afterGap(value, wall).Unix()
	}
	return firstWall(value).Unix()
}

var errGap = errors.New("当前时区不存在该时间")

func resolveWall(day, clock string, loc *time.Location, offset *int) (*int64, *int, error) {
	wall := day + " " + clock
	value, err := time.ParseInLocation(wallLayout, wall, loc)
	if err != nil || len(clock) != 5 {
		return nil, nil, errors.New("时间格式应为 HH:mm")
	}
	if value.Format(wallLayout) != wall {
		return nil, nil, fmt.Errorf("%w，下一有效时间为 %s", errGap, afterGap(value, wall).Format(wallLayout))
	}
	if offset == nil {
		value = firstWall(value)
	} else {
		_, actual := value.Zone()
		if *offset < -86400 || *offset > 86400 {
			return nil, nil, errors.New("时区偏移超出范围")
		}
		value = value.Add(time.Duration(actual-*offset) * time.Second)
	}
	_, actual := value.Zone()
	if offset != nil && actual != *offset {
		return nil, nil, errors.New("时区偏移与日期时间不符")
	}
	sec := value.Unix()
	return &sec, &actual, nil
}

func (t *Timing) resolve(loc *time.Location) error {
	var err error
	t.StartAt, t.StartOffset, err = resolveWall(t.StartDate, t.StartTime, loc, t.StartOffset)
	if err != nil {
		return err
	}
	t.EndAt, t.EndOffset, err = resolveWall(t.EndDate, t.EndTime, loc, t.EndOffset)
	if err != nil {
		return err
	}
	if *t.EndAt <= *t.StartAt {
		return errors.New("结束时刻必须晚于开始时刻")
	}
	return nil
}

func (t *Timing) Validate() error {
	start, e1 := civilDay(t.StartDate, false)
	end, e2 := civilDay(t.EndDate, true)
	if e1 != nil || e2 != nil || end.Before(start) {
		return errors.New("日程起止日期无效")
	}
	if err := t.Rule.normalize(start); err != nil {
		return err
	}
	if t.AllDay {
		if !end.After(start) || t.StartTime != "" || t.EndTime != "" || t.Timezone != "" || t.StartOffset != nil || t.EndOffset != nil {
			return errors.New("全天日程仅接受起止日期，结束日期不包含在内")
		}
		t.StartAt, t.EndAt = nil, nil
		return nil
	}
	if t.EndDate == lastBoundary && t.EndTime != "00:00" {
		return errors.New("结束时刻超出支持范围")
	}
	loc, err := Zone(t.Timezone)
	if err != nil || t.Timezone == "Local" {
		return errors.New("定时日程需要明确的时区")
	}
	if t.Rule.Frequency != "none" && t.StartDate == t.EndDate && t.EndTime <= t.StartTime {
		return errors.New("重复日程的结束钟面时间必须晚于开始时间")
	}
	return t.resolve(loc)
}

// WorkInterval 在显示区按民用日构造工作窗口。缺口顺延至第一个有效瞬间，回拨取第一次。
func (w Window) WorkInterval(p Preferences) (int64, int64) {
	day, _ := civilDay(w.From, false)
	weekday := (int(day.Weekday()) + 6) % 7
	if p.WorkWeek&(1<<weekday) == 0 || w.Start >= w.End {
		return 0, 0
	}
	wall := func(clock string) int64 {
		value := w.From + " " + clock
		t, _ := time.ParseInLocation(wallLayout, value, w.Location)
		if t.Format(wallLayout) != value {
			return afterGap(t, value).Unix()
		}
		return firstWall(t).Unix()
	}
	return max(w.Start, wall(p.WorkStart)), min(w.End, wall(p.WorkEnd))
}
