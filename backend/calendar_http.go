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
	"daybook/backend/internal/webapi"
)

func (a *App) calendarHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/calendar/")
	if r.Method == http.MethodPost {
		var raw json.RawMessage
		if r.URL.RawQuery != "" || webapi.Decode(w, r, &raw) != nil {
			webapi.Fail(w, 400, "提交格式或内容长度有误")
			return
		}
		result, err := calendar.Write(r.Context(), a.db, a.local, path, raw)
		calendarReply(w, result, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	result, err := a.calendarRead(ctx, path, r.URL.RawQuery)
	calendarReply(w, result, err)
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

func (a *App) calendarRead(ctx context.Context, path, raw string) (any, error) {
	allowed, ok := map[string][]string{
		"calendars":     {"includeArchived"},
		"preferences":   {},
		"events/detail": {"id", "occurrenceId"},
		"range":         {"from", "until", "zone", "sources", "calendarIds"},
	}[path]
	if !ok {
		return nil, calendar.ErrNotFound
	}
	q, err := url.ParseQuery(raw)
	if err != nil {
		return nil, calendar.ErrInvalid
	}
	for key, v := range q {
		if len(v) != 1 || key != "instance" && !slices.Contains(allowed, key) || v[0] == "" && key != "sources" && key != "calendarIds" {
			return nil, calendar.ErrInvalid
		}
	}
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
		window, err := calendar.NewWindow(q.Get("from"), q.Get("until"), zone)
		if err != nil {
			return nil, fmt.Errorf("%w：%s", calendar.ErrInvalid, err)
		}
		return calendarRange(ctx, tx, window, q, instance, a.local, calendarSources)
	}
}

func calendarDetail(ctx context.Context, tx *sql.Tx, q url.Values, instance string) (any, error) {
	event, err := calendar.Detail(tx, q.Get("id"))
	if err != nil {
		return nil, err
	}
	// 详情已读入内存，展开系列时不再占用唯一连接。
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	result := struct {
		calendar.Event
		Instance   string           `json:"instance"`
		Occurrence *calendar.Timing `json:"occurrence,omitempty"`
	}{Event: event, Instance: instance}
	key := q.Get("occurrenceId")
	if key == "" {
		return result, nil
	}
	if event.Rule.Frequency == "none" {
		if key != "single" {
			return nil, calendar.ErrNotFound
		}
		result.Occurrence = &event.Timing
		return result, nil
	}
	// 原实例键为事件所在时区的开始日期，不以客户端显示日期定位。
	day, err := time.Parse(time.DateOnly, key)
	if err != nil {
		return nil, calendar.ErrInvalid
	}
	zone := event.Timezone
	if event.AllDay {
		zone = "UTC"
	}
	window, err := calendar.NewWindow(key, day.AddDate(0, 0, 1).Format(time.DateOnly), zone)
	if err != nil {
		return nil, calendar.ErrInvalid
	}
	instances, err := event.Occurrences(ctx, window, 10000)
	if err != nil {
		return nil, err
	}
	for _, occ := range instances {
		if occ.Key == key {
			result.Occurrence = &occ.Timing
			return result, nil
		}
	}
	return nil, calendar.ErrNotFound
}
