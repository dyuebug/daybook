package backend

import (
	"encoding/json"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestCalendarReminderPermissions(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	if _, err := a.db.Exec(`INSERT INTO channels VALUES ('wecom','{"secret":"private"}')`); err != nil {
		t.Fatal(err)
	}
	id := local.create("events/create", calendarDay("ev", "1"))
	path := "reminders?id=" + id + "&occurrenceId=single"
	local.request("reminders?id="+id, nil, 400)
	local.request("reminders?id="+id+"&occurrenceId=wrong", nil, 404)
	p := calendarJSON{"requestId": "rules", "id": id, "version": 1, "occurrenceId": "single"}
	local.request("reminders", p, 400)
	r := calendarJSON{"value": 1, "unit": "hour", "channel": "wecom"}
	for _, rules := range []any{
		[]any{r, calendarJSON{"value": 60, "unit": "minute", "channel": "wecom"}},
		[]any{calendarJSON{"value": 31, "unit": "day", "channel": "wecom"}},
		[]any{calendarJSON{"value": 0, "unit": "minute", "clock": "24:00", "channel": "wecom"}},
		[]any{calendarJSON{"value": 0, "unit": "minute", "channel": "email"}},
	} {
		p["rules"] = rules
		local.request("reminders", p, 400)
	}
	p["rules"] = []any{r, calendarJSON{"value": 1, "unit": "day", "clock": "08:45", "channel": "wecom"}}
	paired.request("reminders", p, 403)
	checkCalendarFields(t, local.request("reminders", p, 200), calendarJSON{"version": 2.0, "replayed": false})
	checkCalendarFields(t, local.request("reminders", p, 200), calendarJSON{"version": 2.0, "replayed": true})
	paired.request("reminders", p, 403)
	p["requestId"] = "new"
	local.request("reminders", p, 409)
	info := paired.request(path, nil, 200)
	checkCalendarFields(t, info, calendarJSON{"hasReminders": true, "version": 2.0})
	if len(info) != 3 {
		t.Fatalf("paired exposure: %v", info)
	}
	info = local.request(path, nil, 200)
	checkCalendarFields(t, calendarRows(t, info, "rules", 2)[1], calendarJSON{"clock": "08:45"})
	if channels := info["channels"].([]any); len(channels) != 1 || channels[0] != "wecom" {
		t.Fatal(info)
	}
	edit := calendarDay("paired", "1")
	edit["id"], edit["version"] = id, 2
	items := calendarRows(t, paired.request("range?from=2028-02-28&until=2028-03-01", nil, 200), "items", 1)
	checkCalendarFields(t, items[0]["capabilities"].(calendarJSON), calendarJSON{"edit": false, "delete": false, "resize": false, "move": false, "view": true})
	edit["instance"] = local.instance
	edit["startDate"] = "2028-02-29"
	data, _ := json.Marshal(calendarJSON{"operation": "events/update", "command": edit})
	testutil.Request(t, paired.handler, "/api/calendar/preview", string(data), 403, paired.headers...)
	resp := testutil.Request(t, local.handler, "/api/calendar/preview", string(data), 200)
	var preview struct{ ReminderTimes []string }
	if err := json.Unmarshal(resp.Body.Bytes(), &preview); err != nil || len(preview.ReminderTimes) != 2 || !strings.HasPrefix(preview.ReminderTimes[0], "2028-02-29 08:00") || !strings.HasPrefix(preview.ReminderTimes[1], "2028-02-28 08:45") {
		t.Fatal(resp.Body.String())
	}
	paired.request("events/update", edit, 403)
	paired.request("events/delete", calendarJSON{"requestId": "del", "id": id, "version": 2}, 403)
	p["version"], p["rules"] = 2, []any{}
	checkCalendarFields(t, local.request("reminders", p, 200), calendarJSON{"version": 3.0})
	checkCalendarFields(t, paired.request(path, nil, 200), calendarJSON{"hasReminders": false})
	edit["version"] = 3
	paired.request("events/update", edit, 200)
}
