package backend

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

func TestCalendarHabitReadAndReplay(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	const zone = "Pacific/Kiritimati"
	if err := tasks.SetTimezone(a.db, zone); err != nil {
		t.Fatal(err)
	}
	loc, err := tasks.Location(a.db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(loc)
	date, until := now.Format(time.DateOnly), now.AddDate(0, 0, 1).Format(time.DateOnly)
	call := func(req calendarJSON, status int) calendarJSON {
		t.Helper()
		req["instance"] = local.instance
		body, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		w := testutil.Request(t, paired.handler, "/api/tasks/habits", string(body), status, paired.headers...)
		var out calendarJSON
		if err = json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	created := call(calendarJSON{"action": "create", "requestId": "calendar-test-create", "habit": calendarJSON{
		"name": "阅读", "description": "私密说明", "startDate": date, "goal": calendarJSON{"kind": "daily", "target": 1},
	}}, 200)
	id := fmt.Sprint(created["id"])
	path := "range?from=" + date + "&until=" + until + "&zone=Pacific%2FHonolulu&sources=habit"
	testutil.Request(t, paired.handler, "/api/calendar/"+path, "", 401)
	paired.request(path+"&instance=stale", nil, 409)
	read := func(status string, allow bool) calendarJSON {
		t.Helper()
		row := calendarRows(t, paired.request(path, nil, 200), "items", 1)[0]
		checkCalendarFields(t, row, calendarJSON{"key": "habit:" + id + ":" + date, "startDate": date, "timezone": zone, "status": status, "allDay": true})
		checkCalendarFields(t, row["capabilities"].(calendarJSON), calendarJSON{"checkIn": allow, "move": false, "edit": false})
		meta := row["habit"].(calendarJSON)
		checkCalendarFields(t, meta, calendarJSON{"today": date})
		checkCalendarFields(t, meta["day"].(calendarJSON), calendarJSON{"date": date, "planned": true, "done": status == "done"})
		raw, _ := json.Marshal(row)
		if strings.Contains(string(raw), "私密") {
			t.Fatal(string(raw))
		}
		return row
	}
	row := read("pending", true)
	check := calendarJSON{"action": "check", "id": created["id"], "date": date, "version": row["version"], "requestId": "calendar-test-hit", "amount": 1, "note": "私密备注"}
	call(check, 200)
	call(check, 200)
	check["requestId"] = "stale"
	call(check, 409)
	done := read("done", false)
	w := testutil.Request(t, local.handler, "/api/tasks/habits?view=day&date="+date+"&id="+id, "", 200)
	var detail calendarJSON
	if err = json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	calendarRows(t, detail, "events", 1)
	call(calendarJSON{"action": "delete", "id": created["id"], "version": done["version"], "requestId": "calendar-test-delete"}, 200)
	calendarRows(t, paired.request(path, nil, 200), "items", 0)
	call(calendarJSON{"action": "create", "requestId": "calendar-test-water", "habit": calendarJSON{
		"name": "饮水", "startDate": date, "goal": calendarJSON{"kind": "quantity", "target": 2000, "unit": "ml"}, "step": 200,
	}}, 200)
	water := calendarRows(t, paired.request(path, nil, 200), "items", 1)[0]
	habits := calendarRows(t, call(calendarJSON{"action": "create", "requestId": "calendar-test-rest", "habit": calendarJSON{
		"name": "休息", "startDate": date, "goal": calendarJSON{"kind": "daily", "target": 1},
	}}, 200), "items", 2)
	for _, h := range habits {
		change := calendarJSON{"id": h["id"], "version": h["version"]}
		if h["name"] == "饮水" {
			change["action"], change["requestId"] = "link", "calendar-test-link"
			change["metric"], change["mode"], change["validFrom"] = "water", "sum", date
		} else {
			change["action"], change["requestId"], change["date"] = "skip", "calendar-test-skip", date
		}
		call(change, 200)
	}
	changes := func() int64 {
		t.Helper()
		var n int64
		if err := a.db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := changes()
	linked := calendarRows(t, paired.request(path, nil, 200), "items", 1)[0]
	checkCalendarFields(t, linked, calendarJSON{"key": water["key"]})
	checkCalendarFields(t, linked["habit"].(calendarJSON)["link"].(calendarJSON), calendarJSON{"metric": "water", "mode": "sum"})
	checkCalendarFields(t, linked["capabilities"].(calendarJSON), calendarJSON{"checkIn": true})
	counts := paired.request("density?year="+date[:4]+"&sources=habit", nil, 200)["days"].(calendarJSON)
	if counts[date] != 1.0 || before != changes() {
		t.Fatal("习惯去重或只读校验失败", counts[date])
	}
}
