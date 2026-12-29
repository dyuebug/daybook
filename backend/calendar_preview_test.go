package backend

import (
	"encoding/json"
	"strconv"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestCalendarConflictPreview(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	const day = "2028-12-31"
	event := func(key, from, to string) calendarJSON {
		return calendarJSON{"instance": local.instance, "requestId": key, "calendarId": "1", "title": key, "busy": true,
			"startDate": day, "endDate": day, "timezone": "Asia/Shanghai", "startTime": from, "endTime": to}
	}
	preview := func(op string, command calendarJSON, status int) calendarJSON {
		t.Helper()
		data, _ := json.Marshal(calendarJSON{"operation": "events/" + op, "command": command})
		w := testutil.Request(t, paired.handler, "/api/calendar/preview", string(data), status, paired.headers...)
		var result calendarJSON
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	id := local.create("events/create", event("morning", "09:00", "10:00"))
	free := event("free", "10:00", "11:30")
	free["busy"] = false
	local.create("events/create", free)
	request := event("new", "10:00", "11:00")
	calendarRows(t, preview("create", request, 200), "conflicts", 0)
	request["timezone"], request["startTime"], request["endTime"] = "UTC", "01:59", "02:30"
	for range 2 {
		got := preview("create", request, 200)
		checkCalendarFields(t, got, calendarJSON{"instance": local.instance, "limited": false})
		checkCalendarFields(t, calendarRows(t, got, "conflicts", 1)[0], calendarJSON{"id": id, "occurrenceId": "single", "title": "morning"})
	}
	var count int
	if err := a.db.QueryRow("SELECT count(*) FROM calendar_requests").Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	request["id"], request["version"], request["scope"] = id, 1, "one"
	calendarRows(t, preview("update", request, 200), "conflicts", 0)
	request["version"] = 2
	checkCalendarFields(t, preview("update", request, 409), calendarJSON{"code": "VERSION_CONFLICT"})
	request["version"], request["instance"] = 1, "stale"
	checkCalendarFields(t, preview("update", request, 409), calendarJSON{"code": "INSTANCE_CONFLICT"})
	preview("delete", request, 400)
	series := calendarDay("busy-days", "1")
	series["instance"], series["rule"] = local.instance, calendarJSON{"frequency": "daily", "interval": 1, "count": 3}
	calendarRows(t, preview("create", series, 200), "conflicts", 2)
	series["endDate"] = "2028-02-29"
	series["rule"] = calendarJSON{"frequency": "daily", "interval": 1}
	checkCalendarFields(t, preview("create", series, 200), calendarJSON{"limited": true, "checkedUntil": "2028-04-09"})

	for i := range 20 {
		local.create("events/create", event("overlap-"+strconv.Itoa(i), "09:00", "10:00"))
	}
	busy := event("preview-many", "09:00", "09:15")
	got := preview("create", busy, 200)
	calendarRows(t, got, "conflicts", 20)
	checkCalendarFields(t, got, calendarJSON{"limited": true})
	busy["busy"] = false
	calendarRows(t, preview("create", busy, 200), "conflicts", 0)
}

func TestCalendarPreviewPreservesCancellation(t *testing.T) {
	a := testApp(t)
	local, _ := calendarClients(t, a)
	series := calendarDay("initial", "1")
	series["endDate"] = "2028-02-29"
	rule := calendarJSON{"frequency": "daily", "interval": 1, "count": 4}
	series["rule"] = rule
	id := local.create("events/create", series)
	local.request("events/delete", calendarJSON{"requestId": "cancel", "id": id,
		"version": 1, "scope": "one", "occurrenceId": "2028-03-01"}, 200)
	other := calendarDay("on-cancelled-day", "1")
	other["startDate"], other["endDate"] = "2028-03-01", "2028-03-02"
	local.create("events/create", other)
	series["instance"], series["id"], series["version"] = local.instance, id, 2
	series["requestId"], series["scope"] = "preserve", "series"
	preview := func(status int) calendarJSON {
		t.Helper()
		data, _ := json.Marshal(calendarJSON{"operation": "events/update", "command": series})
		w := testutil.Request(t, local.handler, "/api/calendar/preview", string(data), status)
		var result calendarJSON
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	got := preview(200)
	calendarRows(t, got, "conflicts", 0)
	checkCalendarFields(t, got, calendarJSON{"split": false, "preservedExceptions": 1.0})
	series["scope"], series["occurrenceId"] = "following", "2028-02-29"
	series["startDate"], series["endDate"] = "2028-02-29", "2028-03-01"
	preview(400)
	rule["count"] = 3
	got = preview(200)
	calendarRows(t, got, "conflicts", 0)
	checkCalendarFields(t, got, calendarJSON{"split": true, "preservedExceptions": 1.0})
	checkCalendarFields(t, local.request("events/detail?id="+id, nil, 200), calendarJSON{"version": 2.0})
	newID := local.create("events/update", series)
	if newID == id {
		t.Fatal("expected a split series")
	}
	local.request("events/detail?id="+newID+"&occurrenceId=2028-03-01", nil, 404)
}

func TestCalendarExceptionProjectionAndPreview(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	other := local.create("calendars/create", calendarJSON{"requestId": "other", "name": "出行", "color": "#123456"})
	series := calendarDay("series", "1")
	series["endDate"] = "2028-02-29"
	series["rule"] = calendarJSON{"frequency": "daily", "interval": 1, "count": 4}
	id := local.create("events/create", series)
	move := calendarDay("override", other)
	move["id"], move["version"], move["scope"], move["occurrenceId"] = id, 1, "one", "2028-02-29"
	move["startDate"], move["endDate"], move["title"] = "2029-01-01", "2029-01-03", "新年出行"
	paired.request("events/update", move, 200)
	detail := local.request("events/detail?id="+id+"&occurrenceId=2028-02-29", nil, 200)
	checkCalendarFields(t, detail, calendarJSON{"ordinal": 2.0, "version": 2.0})
	checkCalendarFields(t, detail["occurrence"].(calendarJSON), calendarJSON{"title": "新年出行", "calendarId": other})
	calendarRows(t, local.request("range?from=2028-02-29&until=2028-03-01", nil, 200), "items", 0)
	query := "range?from=2028-12-31&until=2029-01-02&calendarIds="
	item := calendarRows(t, paired.request(query+other, nil, 200), "items", 1)[0]
	checkCalendarFields(t, item, calendarJSON{"title": "新年出行", "color": "#123456", "calendarId": other, "occurrenceId": "2028-02-29"})
	calendarRows(t, local.request(query+"1", nil, 200), "items", 0)
	days := paired.request("density?year=2029&calendarIds="+other, nil, 200)["days"].(calendarJSON)
	checkCalendarFields(t, days, calendarJSON{"2029-01-01": 1.0, "2029-01-02": 1.0})
	move["instance"], move["version"], move["requestId"] = local.instance, 2, "preview"
	move["startDate"], move["endDate"] = "2028-03-01", "2028-03-02"
	data, _ := json.Marshal(calendarJSON{"operation": "events/update", "command": move})
	w := testutil.Request(t, local.handler, "/api/calendar/preview", string(data), 200)
	var result calendarJSON
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	checkCalendarFields(t, calendarRows(t, result, "conflicts", 1)[0], calendarJSON{"id": id, "occurrenceId": "2028-03-01"})

	// 例外已移入 other。即使母项可见，也不能在预览中返回隐藏日历的标题。
	candidate := calendarDay("hidden", "1")
	candidate["instance"], candidate["startDate"], candidate["endDate"] = local.instance, "2029-01-01", "2029-01-02"
	data, _ = json.Marshal(calendarJSON{"operation": "events/create", "command": candidate, "visibleCalendarIds": []string{"1"}})
	w = testutil.Request(t, local.handler, "/api/calendar/preview", string(data), 200)
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	checkCalendarFields(t, calendarRows(t, result, "conflicts", 1)[0], calendarJSON{"title": "隐藏日历中的忙碌时段"})
}
