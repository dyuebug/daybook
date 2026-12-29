package backend

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/testutil"
)

func (c calendarClient) task(path string, body calendarJSON, status int) calendarJSON {
	c.t.Helper()
	raw := ""
	if body != nil {
		body["instance"] = c.instance
		data, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		raw = string(data)
	}
	w := testutil.Request(c.t, c.handler, "/api/tasks"+path, raw, status, c.headers...)
	var got calendarJSON
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		c.t.Fatal(err)
	}
	return got
}

func TestCalendarTaskProjection(t *testing.T) {
	a := testApp(t)
	local, shared := calendarClients(t, a)
	task := local.task("", calendarJSON{"requestId": "create-plan", "title": "交付", "body": "正文不得出现在投影", "priority": 3,
		"startDate": "2028-02-28", "startTime": "13:00", "dueDate": "2028-03-04", "dueTime": "17:00", "allDay": false}, 200)
	id := fmt.Sprintf("%.0f", task["id"])
	path := "/" + id + "/time-block"
	at := time.Date(2028, 2, 29, 15, 45, 0, 0, time.UTC).Unix()
	cmd := calendarJSON{"action": "set", "requestId": "place-plan", "version": task["version"],
		"timeBlock": calendarJSON{"startAt": at, "endAt": at + 1800, "timezone": "UTC"}}
	testutil.Request(t, shared.handler, "/api/tasks"+path, "{}", 401)
	testutil.Request(t, shared.handler, "/api/tasks/unscheduled?instance="+local.instance, "", 401)
	testutil.Request(t, shared.handler, "/api/tasks/"+id+"/children?instance="+local.instance, "", 401)
	saved := shared.task(path, cmd, 200)
	checkCalendarFields(t, local.task(path, cmd, 200), calendarJSON{"version": saved["version"], "dueTime": "17:00"})
	changes := func() int {
		var n int
		if err := a.db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := changes()
	const zone = "&zone=Asia%2FShanghai&sources=event,task"
	const window = "range?from=2028-02-28&until=2028-03-05"
	rows := calendarRows(t, shared.request(window+zone, nil, 200), "items", 3)
	for i, role := range []string{"target", "block", "deadline"} {
		r := rows[i]
		checkCalendarFields(t, r, calendarJSON{"source": "task", "sourceId": id, "key": "task:" + id + ":" + role, "priority": 3.0, "status": "pending", "version": saved["version"]})
		checkCalendarFields(t, r["capabilities"].(calendarJSON), calendarJSON{"move": i == 1, "resize": i == 1, "focus": true, "complete": true, "delete": false})
		if strings.Contains(fmt.Sprint(r), "正文") {
			t.Fatal("body in projection")
		}
	}
	checkCalendarFields(t, rows[0], calendarJSON{"clock": "13:00", "startDate": "2028-02-28", "allDay": true})
	checkCalendarFields(t, rows[1], calendarJSON{"timeKind": "planned", "start": "2028-02-29T23:45:00+08:00", "end": "2028-03-01T00:15:00+08:00", "timezone": "UTC", "allDay": false})
	checkCalendarFields(t, rows[2], calendarJSON{"clock": "17:00", "startDate": "2028-03-04", "allDay": true})
	const continuation = "range?from=2028-03-01&until=2028-03-02"
	calendarRows(t, shared.request(continuation+zone, nil, 200), "items", 1)
	calendarRows(t, local.request(continuation+"&zone=UTC&sources=task", nil, 200), "items", 0)
	days := local.request("density?year=2028"+zone, nil, 200)["days"].(calendarJSON)
	checkCalendarFields(t, days, calendarJSON{"2028-02-28": 1.0, "2028-02-29": 1.0, "2028-03-01": 1.0, "2028-03-04": 1.0})
	if len(days) != 4 || changes() != before {
		t.Fatal("unexpected days or read side effects", days)
	}
	shared.task("/"+id, calendarJSON{"requestId": "finish-plan", "version": saved["version"], "status": "done"}, 200)
	block := calendarRows(t, local.request(continuation+zone, nil, 200), "items", 1)[0]
	checkCalendarFields(t, block, calendarJSON{"status": "done"})
	checkCalendarFields(t, block["capabilities"].(calendarJSON), calendarJSON{"move": false, "resize": false, "focus": false})
}

func TestCalendarTaskNoDeadlineAndRepeat(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	single := local.task("", calendarJSON{"requestId": "create-none", "title": "无截止"}, 200)
	at := time.Date(2028, 2, 28, 23, 0, 0, 0, time.UTC).Unix()
	local.task(fmt.Sprintf("/%.0f/time-block", single["id"]), calendarJSON{"requestId": "place-none", "version": single["version"], "action": "set",
		"timeBlock": calendarJSON{"startAt": at, "endAt": at + 3600, "timezone": "UTC"}}, 200)
	r := local.task("", calendarJSON{"requestId": "create-repeat", "title": "每日", "dueDate": "2028-02-29"}, 200)
	local.task(fmt.Sprintf("/%.0f/repeat", r["id"]), calendarJSON{"requestId": "make-repeat", "version": r["version"], "action": "set",
		"rule": calendarJSON{"unit": "day", "mode": "plan", "count": 3, "interval": 1}}, 200)
	const query = "&zone=UTC&sources=task"
	rows := calendarRows(t, paired.request("range?from=2028-02-28&until=2028-03-03"+query, nil, 200), "items", 4)
	checkCalendarFields(t, rows[0], calendarJSON{"title": "无截止", "occurrenceId": "block"})
	checkCalendarFields(t, rows[1], calendarJSON{"occurrenceId": "deadline", "recurring": true})
	for i, item := range rows[2:] {
		checkCalendarFields(t, item, calendarJSON{"timeKind": "preview", "ordinal": float64(i + 2), "sourceId": rows[1]["sourceId"]})
		checkCalendarFields(t, item["capabilities"].(calendarJSON), calendarJSON{"move": false, "resize": false, "edit": false, "complete": false, "focus": false})
	}
	days := paired.request("density?year=2028"+query, nil, 200)["days"].(calendarJSON)
	checkCalendarFields(t, days, calendarJSON{"2028-02-28": 1.0, "2028-02-29": 1.0, "2028-03-01": 1.0, "2028-03-02": 1.0})
	var n int
	if err := a.db.QueryRow("SELECT count(*) FROM task_meta").Scan(&n); err != nil || n != 2 {
		t.Fatalf("unexpected task creation %d: %v", n, err)
	}
}
