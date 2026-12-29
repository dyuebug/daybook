package backend

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestCalendarICSRequiresCompleteSelection(t *testing.T) {
	c, _ := calendarClients(t, testApp(t))
	other := c.create("calendars/create", calendarJSON{"requestId": "ics-extra", "name": "额外", "color": "#123456"})
	event := calendarDay("ics-parent", "1")
	event["rule"] = calendarJSON{"frequency": "daily", "count": 2}
	id := c.create("events/create", event)
	change := calendarDay("ics-move", other)
	change["id"], change["version"], change["scope"], change["occurrenceId"], change["title"] = id, 1, "one", "2028-02-29", "改到其他日历"
	c.request("events/update", change, 200)
	for _, only := range []string{"1", other} {
		result := c.request("ics/export", calendarJSON{"calendarIds": []string{only}}, 400)
		if strings.Contains(result["error"].(string), "改到其他日历") {
			t.Fatal("leaked title")
		}
	}
	body, err := json.Marshal(calendarJSON{"instance": c.instance, "calendarIds": []string{"1", other}})
	if err != nil {
		t.Fatal(err)
	}
	w := testutil.Request(t, c.handler, "/api/calendar/ics/export", string(body), 200)
	if !strings.Contains(w.Body.String(), "改到其他日历") {
		t.Fatal(w.Body)
	}
}

const importFixture = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n" +
	"BEGIN:VEVENT\r\nUID:series-1\r\nSUMMARY:周会\r\nDESCRIPTION:保密描述\r\nLOCATION:保密地点\r\nDTSTART:20270104T040000Z\r\nDTEND:20270104T050000Z\r\nRRULE:FREQ=WEEKLY;COUNT=3;BYDAY=MO\r\nEXDATE:20270111T040000Z\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:series-1\r\nRECURRENCE-ID:20270118T040000Z\r\nSUMMARY:改期\r\nDTSTART:20270119T040000Z\r\nDTEND:20270119T050000Z\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:day-2\r\nSUMMARY:周年\r\nDTSTART;VALUE=DATE:20270101\r\nEND:VEVENT\r\n" +
	"BEGIN:VEVENT\r\nUID:bad-3\r\nSUMMARY:无效例外\r\nDTSTART;VALUE=DATE:20270101\r\nRRULE:FREQ=DAILY;COUNT=2\r\nEXDATE;VALUE=DATE:20270103\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

func TestCalendarICSImportAndExport(t *testing.T) {
	a := testApp(t)
	c, paired := calendarClients(t, a)
	input := calendarJSON{"calendarId": "1", "version": 1, "content": importFixture}
	for _, op := range []string{"preview", "confirm", "export"} {
		paired.request("ics/"+op, input, 403)
	}
	c.request("ics/preview", calendarJSON{"calendarId": "1", "version": 2, "content": importFixture}, 409)
	c.request("ics/preview", calendarJSON{"calendarId": "1", "version": 1, "instance": "foreign", "content": importFixture}, 409)
	state := func(e, x, q int) {
		t.Helper()
		var ne, nx, nq int
		err := a.db.QueryRow("SELECT (SELECT count(*) FROM calendar_events),(SELECT count(*) FROM calendar_event_exceptions),(SELECT count(*) FROM calendar_requests)").Scan(&ne, &nx, &nq)
		if err != nil || ne != e || nx != x || nq != q {
			t.Fatalf("unexpected state %v %d %d %d", err, ne, nx, nq)
		}
	}
	preview := c.request("ics/preview", input, 200)
	rows := calendarRows(t, preview, "rows", 3)
	checkCalendarFields(t, rows[0], calendarJSON{"status": "new", "uid": "series-1"})
	checkCalendarFields(t, rows[2], calendarJSON{"status": "unsupported"})
	state(0, 0, 0)
	cmd := maps.Clone(input)
	cmd["digest"], cmd["requestId"], cmd["selected"] = preview["digest"], "ics-1", []string{"series-1", "bad-3"}
	c.request("ics/confirm", cmd, 400)
	cmd["selected"] = []string{"series-1", "day-2"}
	cmd["content"] = importFixture + "\n"
	c.request("ics/confirm", cmd, 400)
	cmd["content"] = strings.ReplaceAll(importFixture, "周会", "篡改")
	c.request("ics/confirm", cmd, 400)
	cmd["content"] = importFixture
	state(0, 0, 0)
	if _, err := a.db.Exec("CREATE TEMP TRIGGER fail_import BEFORE INSERT ON calendar_requests BEGIN SELECT RAISE(ABORT,'test'); END"); err != nil {
		t.Fatal(err)
	}
	c.request("ics/confirm", cmd, 500)
	state(0, 0, 0)
	if _, err := a.db.Exec("DROP TRIGGER fail_import"); err != nil {
		t.Fatal(err)
	}
	checkCalendarFields(t, c.request("ics/confirm", cmd, 200), calendarJSON{"imported": 2.0})
	checkCalendarFields(t, c.request("ics/confirm", cmd, 200), calendarJSON{"imported": 2.0, "replayed": true})
	cmd["selected"] = []string{"day-2"}
	checkCalendarFields(t, c.request("ics/confirm", cmd, 409), calendarJSON{"code": "REQUEST_CONFLICT"})
	cmd["requestId"] = "ics-2"
	c.request("ics/confirm", cmd, 409)
	state(2, 2, 1)
	rows = calendarRows(t, c.request("ics/preview", input, 200), "rows", 3)
	checkCalendarFields(t, rows[0], calendarJSON{"status": "duplicate"})
	checkCalendarFields(t, rows[1], calendarJSON{"status": "duplicate"})
	input["content"] = strings.ReplaceAll(importFixture, "周会", "不同会议")
	rows = calendarRows(t, c.request("ics/preview", input, 200), "rows", 3)
	checkCalendarFields(t, rows[0], calendarJSON{"status": "conflict"})
	for _, include := range []bool{false, true} {
		body := fmt.Sprintf("{\"instance\":%q,\"calendarIds\":[\"1\"],\"location\":%t,\"description\":%t}", c.instance, include, include)
		w := testutil.Request(t, c.handler, "/api/calendar/ics/export", body, 200)
		text := w.Body.String()
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/calendar") || strings.Contains(text, "保密地点") != include || strings.Contains(text, "保密描述") != include || !strings.Contains(text, "EXDATE:20270111T040000Z") || !strings.Contains(text, "RECURRENCE-ID:20270118T040000Z") || !strings.Contains(text, "DTEND;VALUE=DATE:20270102") || strings.Contains(text, "bad-3") {
			t.Fatal(text)
		}
	}
	state(2, 2, 1)
}
