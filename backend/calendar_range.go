package backend

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"daybook/backend/internal/calendar"
)

type calendarCapabilities struct {
	View       bool `json:"view"`
	Edit       bool `json:"edit"`
	Delete     bool `json:"delete"`
	Move       bool `json:"move"`
	Resize     bool `json:"resize"`
	Complete   bool `json:"complete"`
	CheckIn    bool `json:"checkIn"`
	Focus      bool `json:"focus"`
	OpenSource bool `json:"openSource"`
}
type calendarNavigation struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type calendarItem struct {
	BlockID      int64                `json:"blockId,omitempty"`
	Knowledge    *calendarKnowledge   `json:"knowledge,omitempty"`
	Finance      *calendarFinance     `json:"finance,omitempty"`
	Countdown    *countdownDisplay    `json:"countdown,omitempty"`
	Health       *calendarHealth      `json:"health,omitempty"`
	Focus        *calendarFocus       `json:"focus,omitempty"`
	Habit        *calendarHabit       `json:"habit,omitempty"`
	Priority     *int                 `json:"priority,omitempty"`
	Ordinal      int                  `json:"ordinal,omitempty"`
	Key          string               `json:"key"`
	Source       string               `json:"source"`
	SourceID     string               `json:"sourceId"`
	OccurrenceID string               `json:"occurrenceId"`
	CalendarID   string               `json:"calendarId,omitempty"`
	Title        string               `json:"title"`
	Start        string               `json:"start,omitempty"`
	End          string               `json:"end,omitempty"`
	StartDate    string               `json:"startDate,omitempty"`
	EndDate      string               `json:"endDate,omitempty"`
	Clock        string               `json:"clock,omitempty"`
	Timezone     string               `json:"timezone,omitempty"`
	AllDay       bool                 `json:"allDay"`
	Recurring    bool                 `json:"recurring"`
	Color        string               `json:"color"`
	Icon         string               `json:"icon"`
	TimeKind     string               `json:"timeKind"`
	Status       string               `json:"status"`
	Version      int64                `json:"version"`
	Capabilities calendarCapabilities `json:"capabilities"`
	Navigation   calendarNavigation   `json:"navigation"`
	day          string
	unix         int64
}
type calendarMeta struct {
	Instance string            `json:"instance"`
	Zone     string            `json:"zone"`
	ZoneName string            `json:"zoneName"`
	Now      string            `json:"now"`
	Complete bool              `json:"complete"`
	Layers   map[string]string `json:"layers"`
}
type calendarPage struct {
	calendarMeta
	Items []calendarItem `json:"items"`
	days  map[string]int
}

type calendarFilter struct {
	showAmounts bool
	window      calendar.Window
	local       bool
	ids         []string
	density     map[string]int
}

// 各来源只在查询阶段持有同一读事务，返回的投影函数只使用已读取的值。
type calendarProjection func(context.Context, int) ([]calendarItem, error)
type calendarSource func(context.Context, *sql.Tx, calendarFilter) (calendarProjection, error)

var calendarSources = map[string]calendarSource{
	"knowledge": readCalendarKnowledge,
	"focus":     readCalendarFocus, "event": readNativeCalendar, "count": readCalendarCountdowns,
	"task": readCalendarTasks, "habit": readCalendarHabits, "note": readCalendarPoints("note"),
	"financeSummary": readCalendarFinance, "health": readCalendarHealth, "finance": readCalendarPoints("finance"),
}

var errLayerUnavailable = errors.New("日历图层尚未就绪")

func calendarSelection(q url.Values, key string, defaults []string, valid func(string) bool) ([]string, error) {
	if !q.Has(key) {
		return defaults, nil
	}
	if q.Get(key) == "" {
		return []string{}, nil
	}
	values := strings.Split(q.Get(key), ",")
	if len(values) > 256 {
		return nil, calendar.ErrInvalid
	}
	seen := map[string]bool{}
	for _, v := range values {
		if !valid(v) || seen[v] {
			return nil, calendar.ErrInvalid
		}
		seen[v] = true
	}
	return values, nil
}

func calendarRange(ctx context.Context, tx *sql.Tx, w calendar.Window, q url.Values, instance string, local bool, sources map[string]calendarSource) (calendarPage, error) {
	zoneName := w.Location.String()
	if _, err := calendar.Zone(zoneName); zoneName == "Local" || err != nil {
		// Local 可能是服务器的系统时区，不能假定浏览器和它相同。
		zoneName = ""
	}
	meta := calendarMeta{Instance: instance, Zone: w.Zone, ZoneName: zoneName, Now: time.Now().In(w.Location).Format(time.RFC3339), Complete: true, Layers: map[string]string{}}
	page := calendarPage{calendarMeta: meta, Items: []calendarItem{}}
	if q.Has("year") {
		page.days = map[string]int{}
	}
	names, err := calendarSelection(q, "sources", []string{"event"}, func(name string) bool { return sources[name] != nil })
	if err != nil {
		return page, err
	}
	if slices.Contains(names, "finance") && slices.Contains(names, "financeSummary") {
		return page, calendar.ErrInvalid
	}
	ids, err := calendarSelection(q, "calendarIds", nil, calendar.ValidID)
	if err != nil {
		return page, err
	}
	projections := make([]calendarProjection, len(names))
	for i, name := range names {
		project, err := sources[name](ctx, tx, calendarFilter{window: w, local: local, ids: ids, density: page.days, showAmounts: local && page.days == nil && q.Get("showAmounts") == "1"})
		if errors.Is(err, errLayerUnavailable) {
			page.Layers[name], page.Complete = "unavailable", false
			continue
		}
		if err != nil {
			return page, err
		}
		projections[i] = project
	}
	if err = tx.Commit(); err != nil {
		return page, err
	}
	const limit = 10000
	seen := map[string]bool{}
	for i, project := range projections {
		if project == nil {
			continue
		}
		items, err := project(ctx, limit-len(page.Items))
		if err != nil {
			return page, err
		}
		for _, item := range items {
			if item.Source != names[i] || !strings.HasPrefix(item.Key, item.Source+":") {
				return page, errors.New("日历条目来源不一致")
			}
			if !seen[item.Key] {
				if len(page.Items) >= limit {
					return page, calendar.ErrLimit
				}
				seen[item.Key] = true
				page.Items = append(page.Items, item)
			}
		}
		page.Layers[names[i]] = "ok"
	}
	if err = ctx.Err(); err != nil {
		return page, err
	}
	slices.SortFunc(page.Items, compareCalendarItems)
	return page, nil
}

func compareCalendarItems(a, b calendarItem) int {
	if a.day != b.day {
		return strings.Compare(a.day, b.day)
	}
	if a.AllDay != b.AllDay {
		if a.AllDay {
			return -1
		}
		return 1
	}
	if a.unix < b.unix {
		return -1
	}
	if a.unix > b.unix {
		return 1
	}
	return strings.Compare(a.Key, b.Key)
}

func readNativeCalendar(ctx context.Context, tx *sql.Tx, f calendarFilter) (calendarProjection, error) {
	events, err := calendar.Candidates(ctx, tx, f.window, f.ids)
	if err != nil {
		return nil, err
	}
	var restricted map[string]bool
	if !f.local && f.density == nil && len(events) > 0 {
		restricted, err = calendar.RestrictedEvents(ctx, tx, events)
		if err != nil {
			return nil, err
		}
	}
	return func(ctx context.Context, limit int) ([]calendarItem, error) {
		var items []calendarItem
		var days []calendar.Window
		if f.density != nil {
			days = f.window.Days()
			limit = 100000
		}
		for _, e := range events {
			matches, err := e.Occurrences(ctx, f.window, limit)
			if err != nil {
				return nil, err
			}
			limit -= len(matches)
			for _, o := range matches {
				if f.density != nil {
					countCalendarSpan(f.density, days, o)
					continue
				}
				item := nativeCalendarItem(e, o, f.window)
				if restricted[e.ID] {
					item.Capabilities.Edit, item.Capabilities.Delete = false, false
					item.Capabilities.Move, item.Capabilities.Resize = false, false
				}
				items = append(items, item)
			}
		}
		return items, nil
	}, nil
}

// 全天区间按日期判断，定时区间按真实秒数判断，精确到午夜结束不占下一天。
func countCalendarSpan(counts map[string]int, days []calendar.Window, o calendar.Occurrence) {
	first := sort.Search(len(days), func(i int) bool {
		if o.AllDay {
			return days[i].Until > o.StartDate
		}
		return days[i].End > *o.StartAt
	})
	for _, d := range days[first:] {
		if o.AllDay {
			if d.From >= o.EndDate {
				break
			}
		} else {
			if d.Start >= *o.EndAt {
				break
			}
			if d.Start == d.End {
				continue
			}
		}
		counts[d.From]++
	}
}

func nativeCalendarItem(e calendar.Candidate, o calendar.Occurrence, w calendar.Window) calendarItem {
	recurring := o.Key != "single"
	if fields := o.Override; fields != nil {
		e.Title, e.CalendarID, e.Color, e.Busy = fields.Title, fields.CalendarID, fields.Color, fields.Busy
	}
	item := calendarItem{
		Key: "event:" + e.ID + ":" + o.Key, Source: "event", SourceID: e.ID, OccurrenceID: o.Key, CalendarID: e.CalendarID,
		Title: e.Title, AllDay: o.AllDay, Recurring: recurring, Color: e.Color, Icon: "calendar", TimeKind: "planned", Status: "free", Version: e.Version,
		Capabilities: calendarCapabilities{View: true, Edit: true, Delete: true, Move: true, Resize: true, Focus: true, OpenSource: true},
		Navigation:   calendarNavigation{"event", e.ID},
	}
	if e.Busy {
		item.Status = "busy"
	}
	if o.AllDay {
		item.StartDate, item.EndDate = o.StartDate, o.EndDate
		item.day = max(w.From, o.StartDate)
	} else {
		start := time.Unix(*o.StartAt, 0).In(w.Location)
		item.Start, item.End = start.Format(time.RFC3339), time.Unix(*o.EndAt, 0).In(w.Location).Format(time.RFC3339)
		item.Timezone = o.Timezone
		item.day, item.unix = max(w.From, start.Format(time.DateOnly)), *o.StartAt
	}
	return item
}
