package backend

import (
	"fmt"
	"testing"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/testutil"
)

func TestCalendarPlanningRead(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	id := local.request("calendars", nil, 200)["defaultCalendarId"].(string)
	local.request("preferences", calendarJSON{"requestId": "planning-test-prefs", "version": 1, "defaultCalendarId": id, "timezone": "UTC", "workWeek": 31, "workStart": "09:00", "workEnd": "12:00", "defaultMinutes": 30}, 200)
	for i, slot := range [][2]string{{"09:00", "10:00"}, {"09:30", "10:30"}, {"10:30", "11:00"}} {
		local.create("events/create", calendarJSON{"requestId": fmt.Sprintf("planning-event-%d", i), "calendarId": id, "title": "评审 Plan", "description": "私密文本", "busy": i != 2,
			"startDate": "2028-02-29", "endDate": "2028-02-29", "startTime": slot[0], "endTime": slot[1], "timezone": "UTC"})
	}
	task := local.task("", calendarJSON{"requestId": "planning-todo", "title": "交付", "priority": 3, "startDate": "2028-02-29", "dueDate": "2028-02-29", "allDay": true}, 200)
	start := time.Date(2028, 2, 29, 10, 30, 0, 0, time.UTC).Unix()
	local.task(fmt.Sprintf("/%.0f/time-block", task["id"]), calendarJSON{"action": "set", "requestId": "planning-time-block", "version": task["version"], "timeBlock": calendarJSON{"startAt": start, "endAt": start + 1800, "timezone": "UTC"}}, 200)
	changes := func() int {
		var n int
		if err := a.db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := changes()
	const path = "analysis?from=2028-02-29&until=2028-03-01"
	result := paired.request(path, nil, 200)
	checkCalendarFields(t, result, calendarJSON{"taskCount": 1.0, "doneCount": 0.0, "taskSeconds": 1800.0})
	checkCalendarFields(t, result["totals"].(calendarJSON), calendarJSON{"plannedSeconds": 10800.0, "busySeconds": 7200.0, "freeSeconds": 3600.0, "conflictSeconds": 1800.0, "workSeconds": 10800.0})
	day := calendarRows(t, result, "days", 1)[0]
	checkCalendarFields(t, calendarRows(t, day, "free", 1)[0], calendarJSON{"start": "2028-02-29T11:00:00Z", "end": "2028-02-29T12:00:00Z"})
	checkCalendarFields(t, calendarRows(t, day, "conflicts", 1)[0], calendarJSON{"start": "2028-02-29T09:30:00Z", "end": "2028-02-29T10:00:00Z"})
	local.request(path+"&sources=event,health", nil, 400)
	local.request(path+"&sources=event&calendarIds=", nil, 400)
	local.request(path+"&sources=focus", nil, 400)
	local.request(path+"&instance=stale", nil, 409)
	testutil.Request(t, paired.handler, "/api/calendar/"+path, "", 401)
	query := calendarJSON{"from": "2028-02-29", "until": "2028-03-01", "sources": "event", "keyword": "评审 plan", "limit": 1, "allDay": false, "status": "busy", "recurring": false}
	page := paired.request("search", query, 200)
	first := calendarRows(t, page, "results", 1)[0]
	if page["next"] != first["key"] || first["description"] != nil {
		t.Fatal(page)
	}
	query["after"] = page["next"]
	page = local.request("search", query, 200)
	if page["next"] != "" || calendarRows(t, page, "results", 1)[0]["key"] == first["key"] {
		t.Fatal(page)
	}
	query["after"] = "stale"
	local.request("search", query, 409)
	query["after"] = ""
	query["keyword"] = "私密文本"
	calendarRows(t, local.request("search", query, 200), "results", 0)
	query["keyword"] = ""
	query["calendarIds"] = ""
	calendarRows(t, local.request("search", query, 200), "results", 0)
	query["sources"] = "finance"
	local.request("search", query, 400)
	query["sources"] = "task"
	query["until"] = "2028-06-01"
	local.request("search", query, 400)
	if changes() != before {
		t.Fatal("查询发生写入")
	}
	local.create("events/create", calendarDay("planning-busy-day", id))
	all := local.request(path+"&sources=event", nil, 200)
	checkCalendarFields(t, all["totals"].(calendarJSON), calendarJSON{"plannedSeconds": 9000.0, "busySeconds": 10800.0, "conflictSeconds": 5400.0, "freeSeconds": 0.0})
}

func TestCalendarDayDSTAndFocus(t *testing.T) {
	for _, tc := range []struct {
		from, until string
		want        int64
	}{{"2026-03-08", "2026-03-09", 7200}, {"2026-11-01", "2026-11-02", 14400}} {
		w, err := calendar.NewWindow(tc.from, tc.until, "America/New_York")
		if err != nil {
			t.Fatal(err)
		}
		r := analysisReport{ByCalendar: map[string]int64{}}
		items := []calendarItem{{TimeKind: "planned", Source: "event", Status: "busy", day: w.From, unix: w.Start - 1, End: time.Unix(w.End+10, 0).UTC().Format(time.RFC3339)}, {Focus: &calendarFocus{Seconds: 1500}, day: w.From}}
		var p calendar.Preferences
		p.WorkWeek, p.WorkStart, p.WorkEnd = 64, "01:00", "04:00"
		if err = r.analyzeDay(w, p, items); err != nil {
			t.Fatal(err)
		}
		if r.Totals.Work != tc.want || r.Totals.Focus != 1500 || r.Totals.Planned != w.End-w.Start || r.Totals.Busy != w.End-w.Start || r.Totals.Free != 0 {
			t.Fatal(r.Totals)
		}
	}
}
