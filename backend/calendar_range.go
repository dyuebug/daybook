package backend

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"slices"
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
type calendarPage struct {
	Instance string            `json:"instance"`
	Zone     string            `json:"zone"`
	Now      string            `json:"now"`
	Complete bool              `json:"complete"`
	Layers   map[string]string `json:"layers"`
	Items    []calendarItem    `json:"items"`
}

type calendarFilter struct {
	window calendar.Window
	local  bool
	ids    []string
}

// 各来源只在查询阶段持有同一读事务，返回的投影函数只使用已读取的值。
type calendarProjection func(context.Context, int) ([]calendarItem, error)
type calendarSource func(context.Context, *sql.Tx, calendarFilter) (calendarProjection, error)

var calendarSources = map[string]calendarSource{"event": readNativeCalendar}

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
	page := calendarPage{Instance: instance, Zone: w.Zone, Now: time.Now().In(w.Location).Format(time.RFC3339), Complete: true, Layers: map[string]string{}, Items: []calendarItem{}}
	names, err := calendarSelection(q, "sources", []string{"event"}, func(name string) bool { return sources[name] != nil })
	if err != nil {
		return page, err
	}
	ids, err := calendarSelection(q, "calendarIds", nil, calendar.ValidID)
	if err != nil {
		return page, err
	}
	var projections []calendarProjection
	for _, name := range names {
		project, err := sources[name](ctx, tx, calendarFilter{w, local, ids})
		if err != nil {
			return page, err
		}
		projections = append(projections, project)
	}
	if err = tx.Commit(); err != nil {
		return page, err
	}
	const limit = 10000
	seen := map[string]bool{}
	for i, project := range projections {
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
	return func(ctx context.Context, limit int) ([]calendarItem, error) {
		var items []calendarItem
		for _, e := range events {
			matches, err := e.Occurrences(ctx, f.window, limit-len(items))
			if err != nil {
				return nil, err
			}
			for _, o := range matches {
				items = append(items, nativeCalendarItem(e, o, f.window))
			}
		}
		return items, nil
	}, nil
}

func nativeCalendarItem(e calendar.Candidate, o calendar.Occurrence, w calendar.Window) calendarItem {
	recurring := o.Key != "single"
	item := calendarItem{
		Key: "event:" + e.ID + ":" + o.Key, Source: "event", SourceID: e.ID, OccurrenceID: o.Key, CalendarID: e.CalendarID,
		Title: e.Title, AllDay: o.AllDay, Recurring: recurring, Color: e.Color, Icon: "calendar", TimeKind: "planned", Status: "free", Version: e.Version,
		Capabilities: calendarCapabilities{View: true, Edit: true, Delete: true, Move: !recurring, Resize: !recurring, OpenSource: true},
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
