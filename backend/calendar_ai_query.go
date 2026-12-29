package backend

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"daybook/backend/internal/assistant"
	"daybook/backend/internal/calendar"
	"daybook/backend/internal/tasks"
)

type aiInterval struct{ start, end int64 }

func (p *aiPreview) window(now time.Time) (calendar.Window, error) {
	i := &p.Intent
	today := now.Format(time.DateOnly)
	switch i.Kind {
	case "today", "tomorrow":
		i.Date = today
		if i.Kind == "tomorrow" {
			i.Date = aiDate(today, 1)
		}
		i.Until = i.Date
	case "review":
		if i.Date == "" {
			i.Date = today
			p.note("未指定周，默认本周。")
		}
		i.Date = aiDate(i.Date, 1-aiWeekday(i.Date))
		i.Until = aiDate(i.Date, 6)
	default:
		if i.Date == "" {
			i.Date = today
			p.note("默认从今天开始。")
			if i.Until == "" && (i.Kind == "free" || i.Kind == "schedule") {
				i.Until = aiDate(today, 6)
				p.note("默认查看含今天在内的 7 个自然日。")
			}
		}
		if i.Until == "" {
			i.Until = i.Date
		}
	}
	w, err := calendar.NewWindow(i.Date, aiDate(i.Until, 1), p.Zone)
	if err != nil {
		return w, fmt.Errorf("%w：请指定 1 至 42 个自然日", calendar.ErrInvalid)
	}
	p.note("%s 至 %s（含首尾日）", i.Date, i.Until)
	return w, nil
}
func aiDayRange(i assistant.CalendarIntent, d calendar.Window) (aiInterval, error) {
	r := aiInterval{d.Start, d.End}
	for _, v := range []struct {
		clock  string
		target *int64
	}{{i.After, &r.start}, {i.Before, &r.end}} {
		if v.clock == "" {
			continue
		}
		t, err := tasks.TimePoint(d.From, v.clock, d.Location)
		if err != nil {
			return r, fmt.Errorf("%w：指定的钟面时间不存在", calendar.ErrInvalid)
		}
		*v.target = t.Unix()
	}
	if (i.Kind == "agenda" || i.Kind == "conflicts") && i.Duration > 0 {
		if i.After == "" || i.Before != "" {
			return r, calendar.ErrInvalid
		}
		r.end = r.start + int64(i.Duration)*60
		if r.end > d.End {
			return r, fmt.Errorf("%w：请分日查询跨午夜时段", calendar.ErrInvalid)
		}
	}
	return r, nil
}
func (p *aiPreview) inspect(ctx context.Context, tx *sql.Tx, now time.Time) error {
	w, err := p.window(now)
	if err != nil {
		return err
	}
	i := p.Intent
	names := []string{"event", "task"}
	if i.Kind == "review" {
		names = append(names, "focus", "habit")
	}
	items, err := aiItems(ctx, tx, w, names...)
	if err != nil {
		return err
	}
	report := analysisReport{ByCalendar: map[string]int64{}}
	var slots []aiInterval
	seen := make(map[string]bool)
	for _, d := range w.Days() {
		if err := ctx.Err(); err != nil {
			return err
		}
		r, err := aiDayRange(i, d)
		if err != nil {
			return err
		}
		if err = report.analyzeDay(d, p.prefs, items); err != nil {
			return err
		}
		day := report.Days[len(report.Days)-1]
		switch i.Kind {
		case "review":
			continue
		case "conflicts":
			if i.After == "" && i.Before == "" {
				for _, v := range day.Conflicts {
					p.line("重叠 · %s", aiSlotLabel(v, w.Location))
				}
				continue
			}
		case "free", "schedule", "today", "tomorrow":
			for _, v := range day.FreeSlots {
				a, b := aiSlotTimes(v)
				a = max(a, r.start, (now.Unix()+59)/60*60)
				b = min(b, r.end)
				if a >= b {
					continue
				}
				if i.Kind == "free" {
					if b-a >= int64(i.Duration)*60 {
						p.line("%s · %d 分钟", aiSpan(a, b, w.Location), (b-a)/60)
					}
				} else {
					slots = append(slots, aiInterval{a, b})
				}
			}
			if i.Kind == "free" || i.Kind == "schedule" {
				continue
			}
			for _, overlap := range day.Conflicts {
				a, b := aiSlotTimes(overlap)
				if a < r.end && b > r.start {
					p.note("建议先处理 %s 的重叠计划。", aiSpan(a, b, w.Location))
					break
				}
			}
		}
		for _, x := range items {
			if x.TimeKind != "planned" || seen[x.Key] || i.Kind == "conflicts" && x.Source == "event" && x.Status != "busy" {
				continue
			}
			a, b := aiBounds(x, d)
			if a >= b || a >= r.end || b <= r.start {
				continue
			}
			seen[x.Key] = true
			label := "日程"
			if x.Source == "task" {
				label = "执行块"
			} else if x.Status == "free" {
				label = "不占用日程"
			}
			when := aiSpan(a, b, w.Location)
			if x.AllDay {
				when = x.StartDate + " 至 " + aiDate(x.EndDate, -1) + " 全天"
			}
			p.line("%s · %s · %s", when, label, x.Title)
		}
	}
	switch i.Kind {
	case "review":
		report.progress(items)
		p.review(report)
	case "schedule", "today", "tomorrow":
		return p.recommend(ctx, tx, w, slots, now)
	case "free":
		p.note("仅列工作时间 %s–%s 内未来的连续空档，按所有未归档日历和任务执行块去重。", p.prefs.WorkStart, p.prefs.WorkEnd)
		if len(p.Lines) == 0 {
			p.line("没有符合条件的空档。")
		}
	case "conflicts":
		if i.After != "" || i.Before != "" {
			p.note("列出与指定时段冲突的忙碌日程和任务执行块。")
		} else {
			p.note("列出至少两个计划重叠的时段，全天忙碌按工作窗口计算。")
		}
		if len(p.Lines) == 0 {
			p.line("未发现时间冲突。")
		}
	case "agenda":
		if len(p.Lines) == 0 {
			p.line("此时段没有日程或任务执行块。")
		}
	}
	return nil
}
func aiSlotTimes(s timeSlot) (int64, int64) {
	a, _ := time.Parse(time.RFC3339, s.Start)
	b, _ := time.Parse(time.RFC3339, s.End)
	return a.Unix(), b.Unix()
}
func aiSlotLabel(s timeSlot, loc *time.Location) string {
	a, b := aiSlotTimes(s)
	return aiSpan(a, b, loc)
}
func (p *aiPreview) review(r analysisReport) {
	t := r.Totals
	p.line("计划 %d 分钟（日程 %d，任务执行块 %d） · 实际专注 %d 分钟", t.Planned/60, (t.Planned-r.Tasks)/60, r.Tasks/60, t.Focus/60)
	p.line("忙碌去重 %d 分钟 · 重叠 %d 分钟 · 工作空档 %d 分钟", t.Busy/60, t.Conflict/60, t.Free/60)
	p.line("周内涉及任务当前完成 %d/%d · 截至个人今天的习惯目标完成 %d/%d", r.DoneCount, r.TaskCount, r.HabitDone, r.Habits)
	var peak analysisDay
	for _, day := range r.Days {
		p.line("%s · 计划 %d 分钟 · 实际专注 %d 分钟 · 重叠 %d 分钟", day.Date, day.Planned/60, day.Focus/60, day.Conflict/60)
		if day.Conflict > peak.Conflict {
			peak = day
		}
	}
	if peak.Conflict > 0 {
		p.line("建议先检查 %s 的重叠安排，优先挪动没有硬截止的执行块。", peak.Date)
	} else if t.Planned > 0 && t.Focus == 0 {
		p.line("本周有计划但尚无实际专注记录。可从日历条目开始关联专注。")
	}
	p.note("周一至周日。计划按定时条目累加，实际专注按专注记录切片，不代表计划完成率。")
}
