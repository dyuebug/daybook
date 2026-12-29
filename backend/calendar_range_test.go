package backend

import (
	"context"
	"database/sql"
	"net/url"
	"testing"

	"daybook/backend/internal/calendar"
)

// 第二个来源只在测试中注入，读取真实任务行以核对快照、跨来源同号和去重。
func TestCalendarAggregation(t *testing.T) {
	a := testApp(t)
	local, _ := calendarClients(t, a)
	local.create("events/create", calendarDay("aggregate", "1"))
	if _, err := a.db.Exec(`INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
 VALUES('task','真实任务','2028-02-29','','','',0,0,0,0,0,1)`); err != nil {
		t.Fatal(err)
	}
	w, err := calendar.NewWindow("2028-02-29", "2028-03-01", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	called := 0
	providers := map[string]calendarSource{"event": readNativeCalendar, "task": func(ctx context.Context, tx *sql.Tx, f calendarFilter) (calendarProjection, error) {
		called++
		var id, title string
		if err := tx.QueryRowContext(ctx, "SELECT id,title FROM records WHERE kind='task' AND date=?", f.window.From).Scan(&id, &title); err != nil {
			return nil, err
		}
		item := calendarItem{Source: "task", SourceID: id, Key: "task:" + id + ":deadline", Title: title, day: w.From}
		return func(context.Context, int) ([]calendarItem, error) {
			if a.db.Stats().InUse != 0 {
				t.Fatal("投影仍持有唯一连接")
			}
			return []calendarItem{item, item}, nil
		}, nil
	}}
	for _, tc := range []struct {
		query string
		want  int
	}{{"", 1}, {"sources=", 0}, {"calendarIds=", 0}, {"sources=task,event", 2}} {
		q, err := url.ParseQuery(tc.query)
		if err != nil {
			t.Fatal(err)
		}
		tx, err := a.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		page, err := calendarRange(t.Context(), tx, w, q, local.instance, true, providers)
		tx.Rollback()
		if err != nil || len(page.Items) != tc.want {
			t.Fatal(tc, page, err)
		}
		if tc.want == 2 && (page.Items[0].Key != "event:1:single" || page.Items[1].Key != "task:1:deadline" || page.Items[1].Title != "真实任务") {
			t.Fatal(page)
		}
	}
	if called != 1 {
		t.Fatal("未选择来源时不应读取", called)
	}
}

func TestCalendarTimedSeriesAcrossDST(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	event := calendarJSON{"requestId": "dst", "calendarId": "1", "title": "早会", "timezone": "America/New_York", "startDate": "2026-03-07", "endDate": "2026-03-07", "startTime": "02:30", "endTime": "03:30", "rule": calendarJSON{"frequency": "daily", "count": 2}}
	id := local.create("events/create", event)
	page := paired.request("range?zone=UTC&from=2026-03-08&until=2026-03-15", nil, 200)
	got := calendarRows(t, page, "items", 1)[0]
	checkCalendarFields(t, got, calendarJSON{"key": "event:" + id + ":2026-03-09", "start": "2026-03-09T06:30:00Z", "end": "2026-03-09T07:30:00Z", "recurring": true})
	path := "events/detail?id=" + id + "&occurrenceId="
	paired.request(path+"2026-03-08", nil, 404)
	occurrence := paired.request(path+"2026-03-09", nil, 200)["occurrence"].(calendarJSON)
	checkCalendarFields(t, occurrence, calendarJSON{"startDate": "2026-03-09", "startTime": "02:30", "startOffset": -14400.0})
	event["id"], event["version"], event["scope"], event["requestId"] = id, 1, "series", "reschedule"
	event["startTime"], event["endTime"] = "09:00", "10:00"
	paired.request("events/update", event, 200)
	page = local.request("range?zone=UTC&from=2026-03-08&until=2026-03-15", nil, 200)
	checkCalendarFields(t, calendarRows(t, page, "items", 1)[0], calendarJSON{"start": "2026-03-08T13:00:00Z", "end": "2026-03-08T14:00:00Z", "version": 2.0})
	var count int
	if err := a.db.QueryRow("SELECT count(*) FROM calendar_events").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
