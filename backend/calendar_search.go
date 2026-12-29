package backend

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/knowledge"
	"daybook/backend/internal/webapi"
)

type searchFilter struct {
	Instance, From, Until, Zone, Sources, Keyword, After, Status, Color string
	CalendarIDs                                                         *string `json:"calendarIds"`
	Priority                                                            *int
	AllDay, Recurring                                                   *bool
	Limit                                                               int
}

func (a *App) calendarSearch(w http.ResponseWriter, r *http.Request) {
	var f searchFilter
	if r.Method != http.MethodPost || r.URL.RawQuery != "" || webapi.Decode(w, r, &f) != nil ||
		f.Instance == "" || f.Sources == "" || slices.Contains(strings.Split(f.Sources, ","), "finance") || utf8.RuneCountInString(f.Keyword) > 200 || len(f.After) > 1024 ||
		f.Limit < 0 || f.Limit > 100 || f.Priority != nil && (*f.Priority < 0 || *f.Priority > 3) {
		calendarReply(w, nil, calendar.ErrInvalid)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	run := func() {
		result, err := a.searchPage(ctx, f)
		calendarReply(w, result, err)
	}
	if slices.Contains(strings.Split(f.Sources, ","), "knowledge") {
		knowledge.WithInstance(a.db, w, r.WithContext(ctx), "", run)
		return
	}
	run()
}

// 仅筛选已授权的显示字段，不查原文、交易对方或健康备注。
func (a *App) searchPage(ctx context.Context, f searchFilter) (any, error) {
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	instance, err := calendar.Instance(tx, f.Instance)
	if err != nil {
		return nil, err
	}
	if f.Zone == "" {
		p, err := calendar.GetPreferences(tx)
		if err != nil {
			return nil, err
		}
		f.Zone = p.Timezone
	}
	window, err := calendar.NewWindow(f.From, f.Until, f.Zone)
	if err != nil {
		return nil, calendar.ErrInvalid
	}
	q := url.Values{"sources": {f.Sources}}
	if f.CalendarIDs != nil {
		q.Set("calendarIds", *f.CalendarIDs)
	}
	page, err := calendarRange(ctx, tx, window, q, instance, a.local, calendarSources)
	if err != nil {
		return nil, err
	}
	if f.Limit == 0 {
		f.Limit = 30
	}
	keyword := strings.ToLower(strings.TrimSpace(f.Keyword))
	results := make([]map[string]string, 0, f.Limit)
	found, next := f.After == "", ""
	for _, item := range page.Items {
		if !found {
			found = item.Key == f.After
			continue
		}
		if f.Priority != nil && (item.Priority == nil || *item.Priority != *f.Priority) ||
			f.Status != "" && item.Status != f.Status || f.Color != "" && !strings.EqualFold(item.Color, f.Color) ||
			f.AllDay != nil && item.AllDay != *f.AllDay || f.Recurring != nil && item.Recurring != *f.Recurring ||
			!strings.Contains(strings.ToLower(item.Title), keyword) {
			continue
		}
		if len(results) == f.Limit {
			next = results[len(results)-1]["key"]
			break
		}
		results = append(results, map[string]string{"key": item.Key, "day": item.day, "title": item.Title, "source": item.Source, "timeKind": item.TimeKind, "start": item.Start, "clock": item.Clock, "status": item.Status})
	}
	if !found {
		return nil, calendar.ErrVersion
	}
	return map[string]any{"instance": instance, "results": results, "next": next, "complete": page.Complete, "layers": page.Layers}, nil
}
