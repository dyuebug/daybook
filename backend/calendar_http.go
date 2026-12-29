package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/knowledge"
	"daybook/backend/internal/records"
	"daybook/backend/internal/webapi"
)

func (a *App) calendarHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	path := strings.TrimPrefix(r.URL.Path, "/api/calendar/")
	if strings.HasPrefix(path, "ai/") {
		a.serveCalendarAI(w, r, path)
		return
	}
	if strings.HasPrefix(path, "ics/") {
		a.calendarICS(w, r, path)
		return
	}
	if path == "search" {
		a.calendarSearch(w, r)
		return
	}
	if r.Method == http.MethodPost {
		var raw json.RawMessage
		if r.URL.RawQuery != "" || webapi.Decode(w, r, &raw) != nil {
			webapi.Fail(w, 400, "提交格式或内容长度有误")
			return
		}
		if path == "preview" {
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			defer cancel()
			result, err := calendar.Preview(ctx, a.db, a.local, raw)
			calendarReply(w, result, err)
			return
		}
		write := func() {
			result, err := calendar.Write(r.Context(), a.db, a.local, path, raw)
			calendarReply(w, result, err)
		}
		if path == "relations/link" || path == "relations/unlink" {
			target, err := calendarKnowledgeTarget(raw)
			if err != nil {
				calendarReply(w, nil, err)
				return
			}
			if target != "" {
				knowledge.WithInstance(a.db, w, r, target, write)
				return
			}
		}
		write()
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	q, err := calendarParams(path, r.URL.RawQuery)
	if err != nil {
		calendarReply(w, nil, err)
		return
	}
	read := func() {
		result, err := a.calendarRead(ctx, path, q)
		calendarReply(w, result, err)
	}
	if q.Get("knowledge") == "1" || slices.Contains(strings.Split(q.Get("sources"), ","), "knowledge") {
		knowledge.WithInstance(a.db, w, r.WithContext(ctx), "", read)
		return
	}
	read()
}

func calendarReply(w http.ResponseWriter, result any, err error) {
	if err == nil {
		webapi.Reply(w, result)
		return
	}
	var status int
	var code string
	switch {
	case errors.Is(err, calendar.ErrInvalid):
		status, code = 400, "INVALID"
	case errors.Is(err, calendar.ErrLimit):
		status, code = 400, "RANGE_LIMIT"
	case errors.Is(err, calendar.ErrForbidden):
		status, code = 403, "LOCAL_ONLY"
	case errors.Is(err, calendar.ErrNotFound):
		status, code = 404, "NOT_FOUND"
	case errors.Is(err, calendar.ErrInstance):
		status, code = 409, "INSTANCE_CONFLICT"
	case errors.Is(err, calendar.ErrVersion):
		status, code = 409, "VERSION_CONFLICT"
	case errors.Is(err, calendar.ErrRequest):
		status, code = 409, "REQUEST_CONFLICT"
	case errors.Is(err, calendar.ErrDefault):
		status, code = 409, "DEFAULT_CALENDAR"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		webapi.Fail(w, 408, "请求已中断，写入请使用原请求号重试")
		return
	default:
		webapi.Fail(w, 500, "日历操作失败，请重新读取或使用原请求号重试")
		return
	}
	w.WriteHeader(status)
	webapi.Reply(w, map[string]string{"error": err.Error(), "code": code})
}

func calendarParams(path, raw string) (url.Values, error) {
	allowed, ok := map[string][]string{
		"calendars":     {"includeArchived"},
		"preferences":   {},
		"events/detail": {"id", "occurrenceId"},
		"reminders":     {"id", "occurrenceId"},
		"relations":     {"id", "occurrenceId", "knowledge"},
		"range":         {"from", "until", "zone", "sources", "calendarIds", "showAmounts"},
		"analysis":      {"from", "until", "zone", "sources", "calendarIds"},
		"density":       {"year", "zone", "sources", "calendarIds"},
		"day":           {"date", "sources"},
	}[path]
	if !ok {
		return nil, calendar.ErrNotFound
	}
	q, err := url.ParseQuery(raw)
	if err != nil {
		return nil, calendar.ErrInvalid
	}
	if q.Has("showAmounts") && q.Get("showAmounts") != "0" && q.Get("showAmounts") != "1" {
		return nil, calendar.ErrInvalid
	}
	if q.Has("knowledge") && q.Get("knowledge") != "1" {
		return nil, calendar.ErrInvalid
	}
	// day 是旧记录正文接口，知识库正文只能经知识库自身 API 访问。
	if path == "day" && slices.Contains(strings.Split(q.Get("sources"), ","), "knowledge") {
		return nil, calendar.ErrInvalid
	}
	for key, v := range q {
		if len(v) != 1 || key != "instance" && !slices.Contains(allowed, key) || v[0] == "" && key != "sources" && key != "calendarIds" {
			return nil, calendar.ErrInvalid
		}
	}
	return q, nil
}

func (a *App) calendarRead(ctx context.Context, path string, q url.Values) (any, error) {
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	instance, err := calendar.Instance(tx, q.Get("instance"))
	if err != nil {
		return nil, err
	}
	if path == "events/detail" {
		return calendarDetail(ctx, tx, q, instance)
	}
	if path == "reminders" {
		return calendarReminders(ctx, tx, q, instance, a.local)
	}
	if path == "relations" {
		return calendarRelations(ctx, tx, q, instance)
	}
	if path == "day" {
		date := q.Get("date")
		names, err := calendarSelection(q, "sources", nil, func(name string) bool { return calendarSources[name] != nil })
		if err != nil || !records.ValidDate(date) {
			return nil, calendar.ErrInvalid
		}
		rows, err := records.CalendarDay(tx, date, names)
		if err != nil {
			return nil, err
		}
		return map[string]any{"instance": instance, "rows": rows}, tx.Commit()
	}
	prefs, err := calendar.GetPreferences(tx)
	if err != nil {
		return nil, err
	}
	switch path {
	case "preferences":
		return struct {
			calendar.Preferences
			Instance  string `json:"instance"`
			CanManage bool   `json:"canManage"`
		}{prefs, instance, a.local}, nil
	case "calendars":
		flag := q.Get("includeArchived")
		if flag != "" && flag != "1" && flag != "0" {
			return nil, calendar.ErrInvalid
		}
		list, err := calendar.List(tx, a.local, flag == "1")
		if err != nil {
			return nil, err
		}
		return map[string]any{"calendars": list, "instance": instance, "defaultCalendarId": prefs.DefaultCalendarID, "canManage": a.local}, nil
	default:
		zone := q.Get("zone")
		if zone == "" {
			zone = prefs.Timezone
		}
		var window calendar.Window
		if path == "density" {
			window, err = calendar.NewYearWindow(q.Get("year"), zone)
		} else {
			window, err = calendar.NewWindow(q.Get("from"), q.Get("until"), zone)
		}
		if err != nil {
			return nil, fmt.Errorf("%w：%s", calendar.ErrInvalid, err)
		}
		if path == "analysis" {
			return a.calendarAnalysis(ctx, tx, window, q, instance, prefs)
		}
		page, err := calendarRange(ctx, tx, window, q, instance, a.local, calendarSources)
		if path == "density" {
			return struct {
				calendarMeta
				Days map[string]int `json:"days"`
			}{page.calendarMeta, page.days}, err
		}
		return page, err
	}
}

func calendarDetail(ctx context.Context, tx *sql.Tx, q url.Values, instance string) (any, error) {
	event, err := calendar.Detail(tx, q.Get("id"))
	if err != nil {
		return nil, err
	}
	hasReminders, err := calendar.HasReminders(tx, event.ID)
	if err != nil {
		return nil, err
	}
	result := struct {
		calendar.Event
		HasReminders bool                  `json:"hasReminders,omitempty"`
		Instance     string                `json:"instance"`
		Occurrence   *calendar.EventFields `json:"occurrence,omitempty"`
		Ordinal      int                   `json:"ordinal,omitempty"`
	}{Event: event, Instance: instance, HasReminders: hasReminders}
	if key := q.Get("occurrenceId"); key != "" {
		fields, ordinal, err := calendar.Selected(ctx, tx, event, key)
		if err != nil {
			return nil, err
		}
		result.Occurrence, result.Ordinal = &fields, ordinal
	}
	return result, tx.Commit()
}
