package backend

import (
	"maps"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestCalendarFocusStartOccurrence(t *testing.T) {
	a := testApp(t)
	local, shared := calendarClients(t, a)
	calendarID := local.request("calendars", nil, 200)["defaultCalendarId"].(string)
	recurring := calendarDay("focus-series", calendarID)
	recurring["rule"] = calendarJSON{"frequency": "daily", "interval": 1, "count": 3}
	id := local.create("events/create", recurring)
	const original = "2028-02-29"
	move := calendarDay("focus-move", calendarID)
	move["id"], move["version"], move["scope"], move["occurrenceId"] = id, 1, "one", original
	move["title"], move["startDate"], move["endDate"] = "改期后的日程", "2028-04-01", "2028-04-02"
	shared.request("events/update", move, 200)
	local.request("events/delete", calendarJSON{"id": id, "requestId": "focus-cancel", "version": 2, "scope": "one", "occurrenceId": "2028-03-01"}, 200)
	ref := func(key string, version int) calendarJSON {
		return calendarJSON{"id": id, "occurrenceId": key, "version": version}
	}
	start := calendarJSON{"action": "start", "mode": "countup", "version": 0, "requestId": "focus-start", "event": ref(original, 3)}
	testutil.Request(t, shared.handler, "/api/tasks/focus", "{}", 401)
	stale := shared
	stale.instance = "different"
	stale.task("/focus", maps.Clone(start), 409)
	for _, tc := range []struct {
		field  string
		value  any
		status int
	}{
		{"taskId", 1, 400}, {"mode", "short", 400}, {"action", "pause", 400},
		{"event", ref(original, 0), 400}, {"event", ref(original, 1), 409},
		{"event", ref("", 3), 400}, {"event", ref("2028-03-01", 3), 404},
		{"event", ref("2028-04-01", 3), 404}, {"version", 1, 409},
	} {
		cmd := maps.Clone(start)
		cmd[tc.field] = tc.value
		shared.task("/focus", cmd, tc.status)
	}
	active := shared.task("/focus", start, 200)["active"].(calendarJSON)
	checkCalendarFields(t, active, calendarJSON{"eventId": id, "occurrenceId": original, "title": move["title"], "taskId": 0.0})
	checkCalendarFields(t, local.task("/focus", start, 200)["active"].(calendarJSON), calendarJSON{"id": active["id"]})
	conflict := maps.Clone(start)
	conflict["event"] = ref("2028-02-28", 3)
	local.task("/focus", conflict, 409)
	shared.task("/focus", calendarJSON{"requestId": "focus-stop", "version": 1, "id": active["id"], "action": "finish"}, 200)
	local.request("events/delete", calendarJSON{"id": id, "requestId": "focus-delete", "version": 3, "scope": "series"}, 200)
	after := maps.Clone(start)
	after["requestId"], after["version"] = "focus-deleted", 2
	local.task("/focus", after, 404)
	// 日程删除不清除实绩，原请求重放不能把后续无关联会话绑到旧日程。
	later := shared.task("/focus", calendarJSON{"requestId": "later", "version": 2, "action": "start", "mode": "pomodoro"}, 200)
	replay := local.task("/focus", start, 200)
	current := replay["active"].(calendarJSON)
	if current["eventId"] != nil || current["id"] != later["active"].(calendarJSON)["id"] {
		t.Fatal(current)
	}
	history := local.task("/focus?history=1", nil, 200)
	checkCalendarFields(t, calendarRows(t, history, "records", 1)[0], calendarJSON{"id": active["id"], "eventId": id, "occurrenceId": original})
	var n int
	if err := a.db.QueryRow("SELECT count(*) FROM focus_event_links").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestCalendarFocusLinkAtomic(t *testing.T) {
	a := testApp(t)
	local, shared := calendarClients(t, a)
	calendarID := local.create("calendars/create", calendarJSON{"requestId": "focus-cal", "name": "专注", "color": "#237689"})
	id := local.create("events/create", calendarDay("single-focus", calendarID))
	start := calendarJSON{"requestId": "focus-link", "version": 0, "action": "start", "mode": "pomodoro",
		"event": calendarJSON{"id": id, "occurrenceId": "single", "version": 1}}
	local.request("calendars/archive", calendarJSON{"requestId": "focus-archive", "id": calendarID, "version": 1, "eventCount": 1}, 200)
	shared.task("/focus", start, 404)
	local.request("calendars/restore", calendarJSON{"requestId": "focus-restore", "id": calendarID, "version": 2}, 200)
	if _, err := a.db.Exec(`CREATE TEMP TRIGGER reject_link BEFORE INSERT ON focus_event_links BEGIN SELECT raise(ABORT,'fail'); END;`); err != nil {
		t.Fatal(err)
	}
	shared.task("/focus", start, 500)
	var n int
	if err := a.db.QueryRow(`SELECT (SELECT count(*) FROM focus_sessions)+(SELECT count(*) FROM task_requests WHERE request_id='focus-link')+
		(SELECT count(*) FROM focus_event_links)+(SELECT version FROM focus_settings)`).Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := a.db.Exec("DROP TRIGGER reject_link"); err != nil {
		t.Fatal(err)
	}
	initial := shared.task("/focus", start, 200)["active"].(calendarJSON)
	active := shared.task("/focus", calendarJSON{"requestId": "restart-link", "version": 1, "id": initial["id"], "action": "restart"}, 200)["active"].(calendarJSON)
	checkCalendarFields(t, active, calendarJSON{"eventId": id, "occurrenceId": "single", "title": "中文日程 <测试>"})
	if active["id"] == initial["id"] {
		t.Fatal(active)
	}
}
