package backend

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"daybook/backend/internal/calendar"
)

func discoverDates(p discoverInput, zone string) (time.Time, time.Time, error) {
	if p.SourceID != "" {
		p.From, p.To = p.Date, p.Date
	}
	if p.From == "" && p.To == "" {
		loc, err := calendar.Zone(zone)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		p.From = time.Now().In(loc).AddDate(0, 0, -30).Format(time.DateOnly)
	}
	start, _ := time.Parse(time.DateOnly, p.From)
	end, _ := time.Parse(time.DateOnly, p.To)
	if p.From == "" {
		start = end.AddDate(0, 0, -365)
	}
	if p.To == "" {
		end = start.AddDate(0, 0, 365)
	}
	if start.Year() < 1900 {
		start = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if end.Year() > 9998 {
		end = time.Date(9998, 12, 31, 0, 0, 0, 0, time.UTC)
	}
	if end.After(start.AddDate(0, 0, 365)) {
		return start, end, calendar.ErrInvalid
	}
	return start, end.AddDate(0, 0, 1), nil
}

// 沿用日历现有 42 日窗口、例外替换和可见日历规则。跨窗口的条目只计一次。
func discoverEvents(ctx context.Context, tx *sql.Tx, p discoverInput) ([]discoverItem, error) {
	prefs, err := calendar.GetPreferences(tx)
	if err != nil {
		return nil, err
	}
	start, end, err := discoverDates(p, prefs.Timezone)
	if err != nil {
		return nil, err
	}
	visible, err := calendar.List(tx, false, false)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, c := range visible {
		if !slices.Contains(p.HiddenCalendarIDs, c.ID) {
			ids = append(ids, c.ID)
		}
	}
	var projections []calendarProjection
	q := strings.ToLower(p.Q)
	seen := map[string]bool{}
	for start.Before(end) {
		until := start.AddDate(0, 0, 42)
		if until.After(end) {
			until = end
		}
		w, err := calendar.NewWindow(start.Format(time.DateOnly), until.Format(time.DateOnly), prefs.Timezone)
		if err != nil {
			return nil, calendar.ErrInvalid
		}
		// 只使用显示标题和查看能力，不加载详情、编辑权限、提醒或订阅信息。
		project, err := readNativeCalendar(ctx, tx, calendarFilter{window: w, ids: ids, local: p.local})
		if err != nil {
			return nil, err
		}
		projections = append(projections, project)
		start = until
	}
	// 释放单连接后展开重复规则，避免影响并发写入。
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	var out []discoverItem
	for _, project := range projections {
		items, err := project(ctx, 10000)
		if err != nil {
			return nil, err
		}
		slices.SortFunc(items, compareCalendarItems)
		for _, item := range items {
			if seen[item.Key] || !item.Capabilities.View || !strings.Contains(strings.ToLower(item.Title), q) {
				continue
			}
			if p.SourceID != "" && (p.SourceID != item.SourceID || p.OccurrenceID != item.OccurrenceID) {
				continue
			}
			seen[item.Key] = true
			if len(seen) <= p.Offset {
				continue
			}
			summary := discoverEventSpan(item)
			if item.Recurring {
				summary += " · 重复日程"
			}
			route := "#calendar/day/" + item.day + "/event/" + p.Instance + "/" + item.SourceID + "/" + item.OccurrenceID
			out = append(out, discoverItem{SourceID: item.SourceID, OccurrenceID: item.OccurrenceID, CalendarID: item.CalendarID, Title: item.Title, Summary: summary, Date: item.day, Route: route})
			if len(out) > p.Limit {
				return out, nil
			}
		}
	}
	return out, nil
}

// item.day 是筛选范围内的定位日，跨日事件另示实际区间。全天结束日不计入。
func discoverEventSpan(item calendarItem) string {
	if item.AllDay {
		end, err := time.Parse(time.DateOnly, item.EndDate)
		if err == nil {
			last := end.AddDate(0, 0, -1).Format(time.DateOnly)
			if last != item.StartDate {
				return "全天 · " + item.StartDate + " 至 " + last
			}
		}
		return "全天"
	}
	if item.Start[:10] != item.End[:10] {
		return item.Start[:10] + " " + item.Start[11:16] + " 至 " + item.End[:10] + " " + item.End[11:16]
	}
	return item.Start[11:16] + " – " + item.End[11:16]
}
