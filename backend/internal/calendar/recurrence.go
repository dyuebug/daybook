package calendar

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

type Rule struct {
	Frequency string `json:"frequency"`
	Interval  int    `json:"interval,omitempty"`
	Weekdays  []int  `json:"weekdays,omitempty"`
	Count     int    `json:"count,omitempty"`
	Until     string `json:"until,omitempty"`
}

// 请求省略间隔时按 1 处理，显式给 0 则拒绝，避免把错误的次数变成无限系列。
func (r *Rule) UnmarshalJSON(data []byte) error {
	type fields Rule
	var input struct {
		fields
		Interval *int `json:"interval"`
		Count    *int `json:"count"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&input); err != nil {
		return err
	}
	if input.Interval != nil {
		if *input.Interval < 1 {
			return errors.New("重复间隔必须为正数")
		}
		input.fields.Interval = *input.Interval
	}
	if input.Count != nil {
		if *input.Count < 1 {
			return errors.New("重复次数必须为正数")
		}
		input.fields.Count = *input.Count
	}
	*r = Rule(input.fields)
	return nil
}

type Occurrence struct {
	Timing
	Key      string
	Override *EventFields
}

var ErrLimit = errors.New("日历候选或结果过多，请缩小查询范围")

func weekday(day time.Time) int {
	return (int(day.Weekday())+6)%7 + 1
}

func (r *Rule) normalize(start time.Time) error {
	switch r.Frequency {
	case "", "none":
		if r.Interval != 0 || r.Count != 0 || len(r.Weekdays) > 0 || r.Until != "" {
			return errors.New("单次日程不能带重复参数")
		}
		r.Frequency = "none"
		return nil
	case "daily", "weekly", "monthly", "yearly":
	default:
		return errors.New("重复类型无效")
	}
	if r.Interval == 0 {
		r.Interval = 1
	}
	if r.Interval < 1 || r.Interval > 999 || r.Count < 0 || r.Count > 1000 || (r.Count > 0 && r.Until != "") {
		return errors.New("重复间隔应为 1 至 999，最多 1000 次，次数和截止日期只能选一项")
	}
	if r.Until != "" {
		day, err := civilDay(r.Until, false)
		if err != nil || day.Before(start) {
			return errors.New("重复截止日期无效或早于日程开始")
		}
	}
	if r.Frequency != "weekly" {
		if len(r.Weekdays) > 0 {
			return errors.New("仅按周重复可指定星期")
		}
		return nil
	}
	if len(r.Weekdays) == 0 {
		r.Weekdays = []int{weekday(start)}
	}
	if len(r.Weekdays) > 7 || !slices.Contains(r.Weekdays, weekday(start)) {
		return errors.New("重复星期应包含开始日")
	}
	r.Weekdays = slices.Clone(r.Weekdays)
	slices.Sort(r.Weekdays)
	for i, d := range r.Weekdays {
		if d < 1 || d > 7 || i > 0 && d == r.Weekdays[i-1] {
			return errors.New("重复星期应为不重复的 1 至 7")
		}
	}
	return nil
}

// 参数均为 UTC 的公历零点。使用 Unix 秒避免 time.Duration 在长历史窗口溢出。
func civilDays(start, end time.Time) int {
	return int((end.Unix() - start.Unix()) / 86400)
}

// 按周期跳到窗口附近。周一为周首，同一周按指定星期依次返回。
func (r Rule) candidates(anchor, from, until time.Time) func(func(time.Time) bool) {
	return func(yield func(time.Time) bool) {
		base := anchor
		delta := civilDays(anchor, from)
		switch r.Frequency {
		case "weekly":
			base = anchor.AddDate(0, 0, 1-weekday(anchor))
			delta = civilDays(base, from) / 7
		case "monthly":
			delta = (from.Year()-anchor.Year())*12 + int(from.Month()-anchor.Month())
		case "yearly":
			delta = from.Year() - anchor.Year()
		}
		for n := max(0, delta/r.Interval) * r.Interval; ; n += r.Interval {
			var d time.Time
			switch r.Frequency {
			case "daily":
				d = base.AddDate(0, 0, n)
			case "weekly":
				monday := base.AddDate(0, 0, n*7)
				if !monday.Before(until) {
					return
				}
				for _, wd := range r.Weekdays {
					d = monday.AddDate(0, 0, wd-1)
					if !d.Before(from) && d.Before(until) && !yield(d) {
						return
					}
				}
				continue
			case "monthly":
				d = base.AddDate(0, n, 0)
			case "yearly":
				d = base.AddDate(n, 0, 0)
			}
			if !d.Before(until) {
				return
			}
			// AddDate 会把不存在的月日顺延到次月，系列应跳过它并保留原锚点。
			if d.Before(from) || (r.Frequency != "daily" && d.Day() != anchor.Day()) {
				continue
			}
			if !yield(d) {
				return
			}
		}
	}
}

func (t Timing) overlaps(w Window) bool {
	if t.AllDay {
		return t.StartDate < w.Until && t.EndDate > w.From
	}
	return w.Start < w.End && *t.StartAt < w.End && *t.EndAt > w.Start
}

func (t Timing) onDate(day time.Time, span int, loc *time.Location) (Timing, error) {
	if key := day.Format(time.DateOnly); key != t.StartDate {
		t.StartDate = key
		t.EndDate = day.AddDate(0, 0, span).Format(time.DateOnly)
		if !t.AllDay {
			// 只保留首项指定的回拨选择，后续每项按自身当地钟面重新计算。
			t.StartOffset, t.EndOffset = nil, nil
			if err := t.resolve(loc); err != nil {
				return Timing{}, err
			}
		}
	}
	return t, nil
}

// Occurrences 在已校验的原生日程上展开，返回原始区间供跨日切段，禁止静默截断。
func (t Timing) Occurrences(ctx context.Context, w Window, limit int) ([]Occurrence, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !t.AllDay && (t.StartAt == nil || t.EndAt == nil) {
		return nil, errors.New("缺少精确日程起止时间")
	}
	if t.Rule.Frequency == "none" || t.Rule.Frequency == "" {
		if !t.overlaps(w) {
			return nil, nil
		}
		if limit < 1 {
			return nil, ErrLimit
		}
		return []Occurrence{{Timing: t, Key: "single"}}, nil
	}
	var out []Occurrence
	err := t.walk(ctx, &w, func(value Timing, _ int) bool {
		if value.overlaps(w) {
			out = append(out, Occurrence{Timing: value, Key: value.StartDate})
		}
		return len(out) <= limit
	})
	if err != nil {
		return nil, err
	}
	if len(out) > limit {
		return nil, ErrLimit
	}
	return out, nil
}

// walk 在窗口查询、实例定位和例外迁移间共享有效实例判定。
// w 为空时从锚点计序，取消和改期不影响原始序号，遇到目标即可停止。
func (t Timing) walk(ctx context.Context, w *Window, visit func(Timing, int) bool) error {
	anchor, err := civilDay(t.StartDate, false)
	if err != nil {
		return err
	}
	end, err := civilDay(t.EndDate, true)
	if err != nil {
		return err
	}
	if err = t.Rule.normalize(anchor); err != nil {
		return err
	}
	if t.Rule.Frequency == "none" {
		return ErrInvalid
	}
	span := civilDays(anchor, end)
	from := anchor
	until, _ := civilDay(lastBoundary, true)
	budget := 65536
	var loc *time.Location
	if !t.AllDay {
		loc, err = Zone(t.Timezone)
		if err != nil {
			return err
		}
	}
	if w != nil {
		budget = 8192
		from, _ = civilDay(w.From, false)
		until, _ = civilDay(w.Until, true)
	}
	if w != nil && !t.AllDay {
		// 用事件时区定位候选，额外各取一天覆盖日期线跳变，最终按实际秒数裁剪。
		from, _ = time.Parse(time.DateOnly, time.Unix(w.Start, 0).In(loc).Format(time.DateOnly))
		until, _ = time.Parse(time.DateOnly, time.Unix(w.End, 0).In(loc).Format(time.DateOnly))
		from = from.AddDate(0, 0, -1)
		until = until.AddDate(0, 0, 2)
	}
	from = from.AddDate(0, 0, -span)
	if t.Rule.Until != "" {
		last, _ := civilDay(t.Rule.Until, false)
		if last.Before(until) {
			until = last.AddDate(0, 0, 1)
		}
	}
	if !from.Before(until) {
		return nil
	}
	if t.Rule.Count > 0 || from.Before(anchor) {
		from = anchor
	}
	lastEnd, _ := civilDay(lastBoundary, true)
	if !t.AllDay && t.EndTime != "00:00" {
		lastEnd = lastEnd.AddDate(0, 0, -1)
	}
	lastStart := lastEnd.AddDate(0, 0, -span)
	checked, valid := 0, 0
	for day := range t.Rule.candidates(anchor, from, until) {
		if err := ctx.Err(); err != nil {
			return err
		}
		checked++
		if checked > budget {
			return ErrLimit
		}
		if day.Year() > 9998 || day.After(lastStart) {
			break
		}
		value, err := t.onDate(day, span, loc)
		if errors.Is(err, errGap) {
			continue
		}
		if err != nil {
			return err
		}
		valid++
		if !visit(value, valid) || valid == t.Rule.Count {
			break
		}
	}
	return nil
}
