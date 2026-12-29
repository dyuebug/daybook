package backend

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

// 走完整的 Protect、Guard 与路由，使用 testApp 在 t.TempDir 创建的库。
type calendarClient struct {
	t        *testing.T
	handler  http.Handler
	headers  []string
	instance string
}

type calendarJSON = map[string]any

func calendarClients(t *testing.T, a *App) (calendarClient, calendarClient) {
	t.Helper()
	local := calendarClient{t: t, handler: a.routes(), instance: storage.Pref(a.db, "tasks.instance")}
	paired := calendarClient{t: t, handler: newApp(a.db, false).routes(), instance: local.instance,
		headers: []string{"Authorization", "Bearer " + storage.Pref(a.db, "pair")}}
	return local, paired
}

func (c calendarClient) request(path string, payload calendarJSON, status int) calendarJSON {
	c.t.Helper()
	body := ""
	if payload != nil {
		payload = maps.Clone(payload)
		if _, ok := payload["instance"]; !ok {
			payload["instance"] = c.instance
		}
		data, err := json.Marshal(payload)
		if err != nil {
			c.t.Fatal(err)
		}
		body = string(data)
	}
	w := testutil.Request(c.t, c.handler, "/api/calendar/"+path, body, status, c.headers...)
	var response calendarJSON
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response == nil {
		c.t.Fatalf("%s: expected JSON object, got %s", path, w.Body)
	}
	if status >= 400 && (response["error"] == nil || response["error"] == "") {
		c.t.Fatalf("%s: missing error", path)
	}
	return response
}

func checkCalendarFields(t *testing.T, got, fields calendarJSON) {
	t.Helper()
	for k, v := range fields {
		if actual, ok := got[k]; !ok || actual != v {
			t.Errorf("%s: got %v, want %v", k, actual, v)
		}
	}
}

func calendarRows(t *testing.T, result calendarJSON, field string, count int) []calendarJSON {
	t.Helper()
	values, ok := result[field].([]any)
	if !ok || len(values) != count {
		t.Fatalf("%s: expected %d rows, got %v", field, count, result[field])
	}
	rows := make([]calendarJSON, 0, count)
	for _, value := range values {
		row, ok := value.(calendarJSON)
		if !ok {
			t.Fatalf("%s: expected JSON object", field)
		}
		rows = append(rows, row)
	}
	return rows
}

func (c calendarClient) create(path string, payload calendarJSON) string {
	c.t.Helper()
	receipt := c.request(path, payload, 200)
	checkCalendarFields(c.t, receipt, calendarJSON{"instance": c.instance, "replayed": false, "version": 1.0})
	id, ok := receipt["id"].(string)
	if !ok || id == "" {
		c.t.Fatalf("%s: missing string id", path)
	}
	return id
}

func calendarDay(requestID, calendarID string) calendarJSON {
	return calendarJSON{"requestId": requestID, "calendarId": calendarID, "title": "中文日程 <测试>", "busy": true,
		"allDay": true, "startDate": "2028-02-28", "endDate": "2028-03-01"}
}

func TestNativeCalendarAccess(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	testutil.Request(t, paired.handler, "/api/calendar/calendars", "", 401)
	testutil.Request(t, local.handler, "/api/calendar/calendars", "", 403, "X-Daybook", "")
	testutil.Request(t, local.handler, "/api/calendar/calendars", "", 403, "Origin", "https://other.invalid")
	for _, path := range []string{"calendars/create", "calendars/update", "calendars/archive", "calendars/restore", "preferences"} {
		paired.request(path, calendarJSON{"requestId": "unauthorized-attempt"}, 403)
	}
	paired.request("calendars?includeArchived=1", nil, 403)
	if local.request("calendars", nil, 200)["canManage"] != true || paired.request("calendars", nil, 200)["canManage"] != false {
		t.Fatal("wrong management permissions")
	}
	paired.request("preferences", nil, 200)
}

func TestNativeCalendarManagement(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	initial := local.request("calendars", nil, 200)
	defaultID := initial["defaultCalendarId"].(string)
	checkCalendarFields(t, calendarRows(t, initial, "calendars", 1)[0], calendarJSON{"id": defaultID, "version": 1.0, "eventCount": 0.0})
	local.request("calendars/archive", calendarJSON{"requestId": "blocked-default-archive", "id": defaultID, "version": 1, "eventCount": 0}, 409)
	add := calendarJSON{"requestId": "create-work-calendar", "name": "会议", "color": "#237689", "description": "测试说明", "sortOrder": 5}
	workID := local.create("calendars/create", add)
	paired.request("calendars/create", add, 403) // 本机回执不能绕过管理权限。
	update := calendarJSON{"requestId": "rename-calendar-work", "id": workID, "version": 1, "name": "工作", "color": "#235689", "description": "新说明", "sortOrder": 7}
	checkCalendarFields(t, local.request("calendars/update", update, 200), calendarJSON{"id": workID, "version": 2.0})
	update["requestId"] = "stale-calendar-work"
	local.request("calendars/update", update, 409)
	eventID := paired.create("events/create", calendarDay("work-calendar-event", workID))
	archive := calendarJSON{"requestId": "work-calendar-archive", "id": workID, "version": 2}
	local.request("calendars/archive", archive, 400)
	archive["eventCount"] = 0
	local.request("calendars/archive", archive, 409)
	archive["eventCount"] = 1
	checkCalendarFields(t, local.request("calendars/archive", archive, 200), calendarJSON{"version": 3.0})
	checkCalendarFields(t, calendarRows(t, paired.request("calendars", nil, 200), "calendars", 1)[0], calendarJSON{"id": defaultID})
	archived := calendarRows(t, local.request("calendars?includeArchived=1", nil, 200), "calendars", 2)
	checkCalendarFields(t, archived[1], calendarJSON{"id": workID, "name": "工作", "color": "#235689", "description": "新说明", "sortOrder": 7.0, "archived": true, "eventCount": 1.0})
	detail := "events/detail?id=" + eventID
	paired.request(detail, nil, 404)
	paired.request("events/create", calendarDay("blocked-archived-event", workID), 404)
	move := calendarDay("move-from-archived", defaultID)
	move["id"], move["version"] = eventID, 1
	local.request("events/update", move, 404)
	calendarRows(t, local.request("range?from=2028-02-29&until=2028-03-01&zone=UTC", nil, 200), "items", 0)
	pref := calendarJSON{"requestId": "set-default-calendar", "version": 1, "defaultCalendarId": workID,
		"timezone": "Asia/Shanghai", "workWeek": 31, "workStart": "09:00", "workEnd": "17:00", "defaultMinutes": 45}
	local.request("preferences", pref, 404)
	local.request("calendars/restore", calendarJSON{"requestId": "restore-calendar-work", "id": workID, "version": 3}, 200)
	checkCalendarFields(t, paired.request(detail, nil, 200), calendarJSON{"version": 1.0, "calendarId": workID})
	checkCalendarFields(t, local.request("preferences", pref, 200), calendarJSON{"version": 2.0})
	checkCalendarFields(t, local.request("preferences", pref, 200), calendarJSON{"version": 2.0, "replayed": true})
	pref["requestId"], pref["defaultCalendarId"] = "stale-preference-change", defaultID
	local.request("preferences", pref, 409)
	checkCalendarFields(t, paired.request("preferences", nil, 200), calendarJSON{"version": 2.0, "defaultCalendarId": workID,
		"timezone": "Asia/Shanghai", "workWeek": 31.0, "workStart": "09:00", "workEnd": "17:00", "defaultMinutes": 45.0})
	checkCalendarFields(t, local.request("calendars", nil, 200), calendarJSON{"defaultCalendarId": workID})
	archive["version"], archive["requestId"] = 4, "changed-default-archive"
	local.request("calendars/archive", archive, 409)
}

func TestNativeCalendarSeries(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	input := calendarDay("monthly-calendar-series", local.request("calendars", nil, 200)["defaultCalendarId"].(string))
	input["startDate"], input["endDate"] = "2028-01-31", "2028-02-01"
	input["rule"] = calendarJSON{"frequency": "monthly", "interval": 1, "count": 2}
	id := local.create("events/create", input)
	detail := paired.request("events/detail?id="+id, nil, 200)
	checkCalendarFields(t, detail["rule"].(calendarJSON), calendarJSON{"frequency": "monthly", "interval": 1.0, "count": 2.0})
	const q = "range?from=2028-02-28&until=2028-04-01&zone=UTC"
	row := calendarRows(t, paired.request(q, nil, 200), "items", 1)[0]
	checkCalendarFields(t, row, calendarJSON{"sourceId": id, "startDate": "2028-03-31", "endDate": "2028-04-01"})
	input["id"], input["version"], input["requestId"], input["title"] = id, 1, "series-edit-event", "修改整组"
	paired.request("events/update", input, 400)
	del := calendarJSON{"id": id, "version": 1, "scope": "one", "requestId": "series-delete-event"}
	local.request("events/delete", del, 400)
	input["scope"] = "series"
	paired.request("events/update", input, 200)
	current := calendarRows(t, local.request(q, nil, 200), "items", 1)[0]
	checkCalendarFields(t, current, calendarJSON{"key": row["key"], "version": 2.0, "title": "修改整组"})
	del["version"], del["scope"] = 2, "series"
	local.request("events/delete", del, 200)
	calendarRows(t, paired.request(q, nil, 200), "items", 0)
}

func TestNativeCalendarEventReplay(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	calendarID := local.request("calendars", nil, 200)["defaultCalendarId"].(string)
	create := calendarDay("paired-create-event", calendarID)
	eventID := paired.create("events/create", create)
	checkCalendarFields(t, paired.request("events/create", create, 200), calendarJSON{"id": eventID, "version": 1.0, "replayed": true})
	changed := maps.Clone(create)
	changed["title"] = "修改后的标题"
	paired.request("events/create", changed, 409)
	detail := "events/detail?id=" + eventID
	uid := local.request(detail, nil, 200)["uid"].(string)
	copyEvent := maps.Clone(create)
	copyEvent["requestId"] = "new-event-calendar-copy"
	copyID := local.create("events/create", copyEvent)
	copyUID := paired.request("events/detail?id="+copyID, nil, 200)["uid"].(string)
	if copyID == eventID || copyUID == uid || uid == "" || copyUID == "" {
		t.Fatal("copy requires a new id and uid")
	}
	changed["requestId"], changed["id"], changed["version"] = "local-update-event", eventID, 1
	checkCalendarFields(t, local.request("events/update", changed, 200), calendarJSON{"id": eventID, "version": 2.0})
	stale := maps.Clone(changed)
	stale["requestId"], stale["title"] = "paired-stale-update", "旧客户端"
	paired.request("events/update", stale, 409)
	checkCalendarFields(t, paired.request("events/create", create, 200), calendarJSON{"id": eventID, "version": 1.0, "replayed": true, "refreshRequired": true})
	checkCalendarFields(t, paired.request(detail, nil, 200), calendarJSON{"id": eventID, "uid": uid, "version": 2.0, "title": "修改后的标题"})
	del := calendarJSON{"id": eventID, "requestId": "paired-delete-event", "version": 1}
	paired.request("events/delete", del, 409)
	del["version"] = 2
	checkCalendarFields(t, paired.request("events/delete", del, 200), calendarJSON{"id": eventID, "version": 3.0})
	checkCalendarFields(t, paired.request("events/delete", del, 200), calendarJSON{"id": eventID, "version": 3.0, "replayed": true})
	local.request(detail, nil, 404)
	checkCalendarFields(t, local.request("events/detail?id="+copyID, nil, 200), calendarJSON{"version": 1.0, "title": create["title"]})
	var events, deleted, receipts int
	err := a.db.QueryRow(`SELECT count(*),sum(deleted_at IS NOT NULL),(SELECT count(*) FROM calendar_requests) FROM calendar_events`).Scan(&events, &deleted, &receipts)
	if err != nil || events != 2 || deleted != 1 || receipts != 4 {
		t.Fatalf("events=%d deleted=%d receipts=%d err=%v", events, deleted, receipts, err)
	}
}

func TestNativeCalendarInvalidRequest(t *testing.T) {
	a := testApp(t)
	local, _ := calendarClients(t, a)
	create := calendarDay("invalid-calendar-event", local.request("calendars", nil, 200)["defaultCalendarId"].(string))
	oversize := maps.Clone(create)
	oversize["description"] = strings.Repeat("x", 129<<10)
	local.request("events/create", oversize, 400)
	invalid := calendarJSON{"title": "  ", "color": "red", "startDate": "2027-02-29", "endDate": "2028-02-28", "unexpected": 1, "requestId": ""}
	for field, bad := range invalid {
		input := maps.Clone(create)
		input[field] = bad
		local.request("events/create", input, 400)
	}
	other := strings.Repeat("z", 32)
	create["instance"] = other
	local.request("events/create", create, 409)
	query := "range?from=2028-02-29&until=2028-03-01&zone=UTC"
	local.request(query+"&instance="+other, nil, 409)
	for _, bad := range []string{"&sources=bogus", "&calendarIds=-1", "&from=2028-02-28", "&extra=1"} {
		local.request(query+bad, nil, 400)
	}
	local.request("range?from=2028-01-01&until=2028-02-13&zone=UTC", nil, 400)
	calendarRows(t, local.request(query, nil, 200), "items", 0)
}

func TestNativeCalendarMoveAndConvert(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	const nextDay = "range?from=2028-02-29&until=2028-03-01"
	checkCalendarFields(t, local.request(nextDay, nil, 200), calendarJSON{"zone": "Local"})
	source := local.request("calendars", nil, 200)["defaultCalendarId"].(string)
	target := local.create("calendars/create", calendarJSON{"name": "假期", "color": "#238254", "requestId": "holiday"})
	id := local.create("events/create", calendarJSON{"calendarId": source, "title": "夜间", "requestId": "night",
		"startDate": "2028-02-28", "startTime": "23:30", "endDate": "2028-02-29", "endTime": "00:00", "timezone": "UTC"})
	conflict := paired.request("events/delete", calendarJSON{"requestId": "night", "id": id, "version": 1}, 409)
	checkCalendarFields(t, conflict, calendarJSON{"code": "REQUEST_CONFLICT"})
	calendarRows(t, paired.request(nextDay+"&zone=UTC", nil, 200), "items", 0)
	const priorDay = "range?from=2028-02-28&until=2028-02-29&zone=UTC&calendarIds="
	calendarRows(t, local.request(priorDay+source, nil, 200), "items", 1)
	detail := "events/detail?id=" + id + "&occurrenceId=single"
	before := local.request(detail, nil, 200)
	move := calendarDay("move-to-holiday", target)
	move["id"], move["version"] = id, 1
	paired.request("events/update", move, 200)
	after := local.request(detail, nil, 200)
	checkCalendarFields(t, after, calendarJSON{"version": 2.0, "uid": before["uid"], "allDay": true, "calendarId": target})
	for _, key := range []string{"timezone", "startOffset", "endOffset", "startTime", "endTime"} {
		if _, ok := after[key]; ok {
			t.Errorf("全天日程残留定时字段 %s", key)
		}
	}
	calendarRows(t, local.request(priorDay+source, nil, 200), "items", 0)
	calendarRows(t, local.request(priorDay+target, nil, 200), "items", 1)
	calendarRows(t, local.request(nextDay+"&calendarIds=", nil, 200), "items", 0)
	item := calendarRows(t, paired.request(nextDay+"&calendarIds="+target, nil, 200), "items", 1)[0]
	checkCalendarFields(t, item, calendarJSON{"sourceId": id, "color": "#238254", "allDay": true})
	var cleared bool
	err := a.db.QueryRow("SELECT start_at IS NULL AND end_at IS NULL AND start_offset IS NULL AND end_offset IS NULL FROM calendar_events WHERE id=?", id).Scan(&cleared)
	if err != nil || !cleared {
		t.Fatal("旧时刻或偏移未清空", err)
	}
}

func TestNativeCalendarRangeIsolation(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	task := testutil.Save(t, a.db, Record{Kind: "task", Title: "原任务", Date: "2028-02-29"})
	defaultID := local.request("calendars", nil, 200)["defaultCalendarId"].(string)
	dayID := local.create("events/create", calendarDay("leap-day-all-day", defaultID))
	if dayID != fmt.Sprint(task.ID) {
		t.Fatal("fixture requires a task and an event with the same id")
	}
	workID := local.create("calendars/create", calendarJSON{"requestId": "range-calendar-create", "name": "工作", "color": "#236589", "sortOrder": 3})
	timed := calendarJSON{"requestId": "overnight-event-create", "calendarId": workID, "title": "夜间评审", "busy": true,
		"description": "仅详情可见", "location": "内部场地", "allDay": false, "timezone": "Asia/Shanghai",
		"startDate": "2028-02-28", "startTime": "23:00", "endDate": "2028-02-29", "endTime": "01:00"}
	timedID := local.create("events/create", timed)
	changes := func() int {
		var n int
		if err := a.db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := changes()
	const q = "range?from=2028-02-29&until=2028-03-01"
	const sh = q + "&zone=Asia%2FShanghai"
	page := paired.request(sh+"&sources=event&instance="+local.instance, nil, 200)
	checkCalendarFields(t, page, calendarJSON{"instance": local.instance, "complete": true, "zone": "Asia/Shanghai"})
	checkCalendarFields(t, page["layers"].(calendarJSON), calendarJSON{"event": "ok"})
	rows := calendarRows(t, page, "items", 2)
	checkCalendarFields(t, rows[0], calendarJSON{"source": "event", "sourceId": dayID, "calendarId": defaultID, "key": "event:" + dayID + ":single",
		"allDay": true, "startDate": "2028-02-28", "endDate": "2028-03-01", "occurrenceId": "single", "timeKind": "planned"})
	checkCalendarFields(t, rows[1], calendarJSON{"source": "event", "sourceId": timedID, "calendarId": workID, "color": "#236589",
		"allDay": false, "start": "2028-02-28T23:00:00+08:00", "end": "2028-02-29T01:00:00+08:00", "status": "busy", "version": 1.0})
	checkCalendarFields(t, rows[1]["capabilities"].(calendarJSON), calendarJSON{"view": true, "edit": true, "delete": true})
	checkCalendarFields(t, rows[1]["navigation"].(calendarJSON), calendarJSON{"kind": "event", "id": timedID})
	for _, key := range []string{"description", "location"} {
		if _, ok := rows[1][key]; ok {
			t.Fatalf("range leaked detail field %s", key)
		}
	}
	checkCalendarFields(t, paired.request("events/detail?id="+timedID, nil, 200), calendarJSON{"description": timed["description"], "location": timed["location"]})
	checkCalendarFields(t, calendarRows(t, local.request(sh+"&calendarIds="+workID, nil, 200), "items", 1)[0], calendarJSON{"sourceId": timedID})
	checkCalendarFields(t, calendarRows(t, local.request(q+"&zone=UTC", nil, 200), "items", 1)[0], calendarJSON{"sourceId": dayID})
	for _, empty := range []string{sh + "&sources=", "range?from=2028-02-27&until=2028-02-28&zone=UTC", "range?from=2028-03-01&until=2028-03-02&zone=UTC"} {
		calendarRows(t, local.request(empty, nil, 200), "items", 0)
	}
	if after := changes(); after != before {
		t.Fatalf("calendar reads wrote %d rows", after-before)
	}

	// 新日程不回写 records、task_meta，也不加入旧订阅。
	for _, path := range []string{"/api/list?day=2028-02-29&kind=&offset=0&q=", "/api/tasks/calendar?from=2028-02-29&until=2028-03-01", "/calendar/" + storage.Pref(a.db, "feed") + ".ics"} {
		body := testutil.Request(t, local.handler, path, "", 200).Body.String()
		if !strings.Contains(body, "原任务") || strings.Contains(body, "中文日程") || strings.Contains(body, "夜间评审") {
			t.Fatal("legacy calendar contents changed")
		}
	}
	w := testutil.Request(t, local.handler, "/api/metrics?from=2028-02-29&to=2028-02-29", "", 200)
	var metrics []Metric
	if err := json.Unmarshal(w.Body.Bytes(), &metrics); err != nil || len(metrics) != 1 || metrics[0].Kind != "task" || metrics[0].N != 1 {
		t.Fatal(metrics, err)
	}
}
