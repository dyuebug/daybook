package backend

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/testutil"
)

func TestCalendarFocusProjection(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	task := local.task("", calendarJSON{"requestId": "focus-task", "title": "交接文档", "body": "私密正文"}, 200)
	event := local.create("events/create", calendarDay("focus-event", "1"))
	at := time.Date(2023, 12, 31, 16, 0, 0, 0, time.UTC).Unix()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := a.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO focus_sessions(id,task_id,mode,planned,started_at,elapsed,ended_at,state,note)
 VALUES(1,?1,'countup',0,?2-60,120,?2+60,'finished','私密备注')`, task["id"], at)
	exec(`INSERT INTO focus_segments(session_id,started_at,ended_at) VALUES(1,?1-60,?1+60)`, at)
	exec(`INSERT INTO focus_sessions(id,mode,planned,started_at,resumed_at,target_at,state)
 VALUES(2,'pomodoro',60,?1,?1,?1+60,'running')`, at+300)
	exec("INSERT INTO focus_event_links(session_id,event_id,original_key) VALUES(2,?,'single')", event)
	const zone = "&zone=Asia%2FShanghai&sources=focus"
	const path = "range?from=2023-12-31&until=2024-01-02" + zone
	testutil.Request(t, paired.handler, "/api/calendar/"+path, "", 401)
	paired.request(path+"&instance=wrong", nil, 409)
	changes := func() int {
		t.Helper()
		var n int
		if err := a.db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := changes()
	report := paired.request("analysis?from=2023-12-31&until=2024-01-02"+zone+",event", nil, 200)
	checkCalendarFields(t, report["totals"].(calendarJSON), calendarJSON{"focusSeconds": 180.0, "plannedSeconds": 0.0, "busySeconds": 0.0})
	slices := calendarRows(t, report, "days", 2)
	checkCalendarFields(t, slices[0], calendarJSON{"focusSeconds": 60.0})
	checkCalendarFields(t, slices[1], calendarJSON{"focusSeconds": 120.0})
	rows := calendarRows(t, paired.request(path, nil, 200), "items", 3)
	for _, row := range rows {
		checkCalendarFields(t, row, calendarJSON{"timeKind": "actual", "allDay": false, "source": "focus"})
		checkCalendarFields(t, row["capabilities"].(calendarJSON), calendarJSON{"move": false, "resize": false, "edit": false, "delete": false})
		if strings.Contains(fmt.Sprint(row), "私密") {
			t.Fatal(row)
		}
	}
	checkCalendarFields(t, rows[0], calendarJSON{"title": "实际专注 · 交接文档", "start": "2023-12-31T23:59:00+08:00", "end": "2024-01-01T00:00:00+08:00"})
	checkCalendarFields(t, rows[1], calendarJSON{"key": fmt.Sprintf("focus:1:%d", at), "start": "2024-01-01T00:00:00+08:00", "end": "2024-01-01T00:01:00+08:00"})
	checkCalendarFields(t, rows[1]["focus"].(calendarJSON), calendarJSON{"mode": "countup", "state": "finished", "taskId": task["id"], "taskTitle": "交接文档", "seconds": 60.0})
	checkCalendarFields(t, rows[2]["focus"].(calendarJSON), calendarJSON{"mode": "pomodoro", "state": "running", "eventId": event, "occurrenceId": "single", "seconds": 60.0})
	one := calendarRows(t, local.request("range?from=2024-01-01&until=2024-01-02"+zone, nil, 200), "items", 2)
	checkCalendarFields(t, one[0], calendarJSON{"key": rows[1]["key"]})
	days := paired.request("density?year=2024"+zone, nil, 200)["days"].(calendarJSON)
	if len(days) != 1 || days["2024-01-01"] != 2.0 || before != changes() {
		t.Fatal("bad density or read side effects", days)
	}
	exec("UPDATE task_meta SET archived_at=1 WHERE record_id=?", task["id"])
	exec("UPDATE calendar_events SET deleted_at=1 WHERE id=?", event)
	rows = calendarRows(t, paired.request(path, nil, 200), "items", 3)
	checkCalendarFields(t, rows[0]["focus"].(calendarJSON), calendarJSON{"taskId": 0.0, "taskTitle": ""})
	checkCalendarFields(t, rows[2]["focus"].(calendarJSON), calendarJSON{"eventId": "", "occurrenceId": ""})
	exec("UPDATE focus_sessions SET deleted_at=1 WHERE id=1")
	calendarRows(t, local.request(path, nil, 200), "items", 1)
}
