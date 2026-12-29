package backend

import (
	"encoding/json"
	"fmt"
	"maps"
	"testing"

	"daybook/backend/internal/testutil"
)

func calendarNoteLink(note Record, instance, id, key string) calendarJSON {
	return calendarJSON{"requestId": "link-" + key, "id": id, "occurrenceId": key, "version": 1,
		"kind": "note", "targetId": fmt.Sprint(note.ID), "targetInstance": instance, "targetVersion": note.Version}
}

func TestCalendarNoteRelations(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	note := testutil.Save(t, a.db, Record{Kind: "note", Title: "周会摘要", Date: "2028-02-29", Body: "不返回正文"})
	other := testutil.Save(t, a.db, Record{Kind: "task", Title: "另一业务", Date: note.Date})
	id := local.create("events/create", calendarDay("event", "1"))
	query := "relations?instance=" + local.instance + "&id=" + id + "&occurrenceId=single"
	link := calendarNoteLink(note, local.instance, id, "single")
	testutil.Request(t, paired.handler, "/api/calendar/"+query, "", 401)
	testutil.Request(t, paired.handler, "/api/calendar/relations/link", "{}", 401)
	testutil.Request(t, local.handler, "/api/calendar/relations/unlink", "{}", 403, "X-Daybook", "")
	for _, invalid := range []string{"relations?id=" + id + "&occurrenceId=single", "relations?instance=" + local.instance + "&id=" + id, query + "&id=3", query + "&kind=note"} {
		local.request(invalid, nil, 400)
	}
	paired.request("relations?instance=old&id="+id+"&occurrenceId=single", nil, 409)
	paired.request("relations?instance="+local.instance+"&id="+id+"&occurrenceId=2028-02-29", nil, 404)
	changes := func() int {
		t.Helper()
		var n int
		if err := a.db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, tc := range []struct {
		field  string
		value  any
		status int
	}{
		{"requestId", "", 400}, {"instance", "old", 409}, {"version", 2, 409}, {"version", 0, 400},
		{"occurrenceId", "", 400}, {"targetVersion", 0, 400}, {"targetVersion", 2, 409},
		{"targetInstance", "", 400}, {"targetInstance", "old", 409}, {"kind", "task", 400},
		{"targetId", fmt.Sprint(other.ID), 404}, {"targetId", note.ID, 400}, {"targetId", "01", 400},
	} {
		body := maps.Clone(link)
		body[tc.field] = tc.value
		paired.request("relations/link", body, tc.status)
	}
	if _, err := a.db.Exec(`CREATE TEMP TRIGGER stop_link BEFORE INSERT ON calendar_requests BEGIN SELECT RAISE(ABORT,'interrupted'); END`); err != nil {
		t.Fatal(err)
	}
	paired.request("relations/link", link, 500)
	if _, err := a.db.Exec("DROP TRIGGER stop_link"); err != nil {
		t.Fatal(err)
	}
	calendarRows(t, paired.request(query, nil, 200), "relations", 0)
	checkCalendarFields(t, local.request("events/detail?id="+id, nil, 200), calendarJSON{"version": 1.0})
	checkCalendarFields(t, paired.request("relations/link", link, 200), calendarJSON{"version": 2.0, "id": id, "replayed": false})
	checkCalendarFields(t, local.request("relations/link", link, 200), calendarJSON{"version": 2.0, "replayed": true, "refreshRequired": false})
	checkCalendarFields(t, local.request("relations/unlink", link, 409), calendarJSON{"code": "REQUEST_CONFLICT"})
	duplicate := maps.Clone(link)
	duplicate["requestId"], duplicate["version"] = "duplicate", 2
	local.request("relations/link", duplicate, 409)
	read := func(title string, version float64) {
		t.Helper()
		before := changes()
		out := paired.request(query, nil, 200)
		row := calendarRows(t, out, "relations", 1)[0]
		if out["instance"] != local.instance || len(row) != 5 || before != changes() {
			t.Fatal("读取关联产生写入、包含多余字段或实例错误")
		}
		checkCalendarFields(t, row, calendarJSON{"kind": "note", "targetId": fmt.Sprint(note.ID),
			"targetInstance": local.instance, "title": title, "version": version})
	}
	read(note.Title, 1)
	note.Title = "修改后的标题"
	note = testutil.Save(t, a.db, note)
	read(note.Title, 2)
	unlink := maps.Clone(link)
	unlink["requestId"], unlink["version"] = "unlink", 2
	paired.request("relations/unlink", unlink, 409)
	unlink["targetVersion"] = note.Version
	checkCalendarFields(t, paired.request("relations/unlink", unlink, 200), calendarJSON{"version": 3.0})
	checkCalendarFields(t, paired.request("relations/unlink", unlink, 200), calendarJSON{"version": 3.0, "replayed": true})
	calendarRows(t, local.request(query, nil, 200), "relations", 0)
	checkCalendarFields(t, local.request("relations/link", link, 200), calendarJSON{"version": 2.0, "replayed": true, "refreshRequired": true})
	link["requestId"], link["version"], link["targetVersion"] = "relink", 3, note.Version
	local.request("relations/link", link, 200)
	testutil.Request(t, paired.handler, "/api/delete", fmt.Sprintf(`{"id":%d,"version":%d}`, note.ID, note.Version), 200, paired.headers...)
	calendarRows(t, local.request(query, nil, 200), "relations", 0)
	link["requestId"], link["version"] = "gone", 4
	local.request("relations/link", link, 404)
	local.request("events/delete", calendarJSON{"id": id, "version": 4, "requestId": "remove-event"}, 200)
	paired.request(query, nil, 404)
}

func TestCalendarNoteOccurrence(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	note := testutil.Save(t, a.db, Record{Kind: "note", Title: "单次会议", Date: "2028-02-29"})
	event := calendarDay("create-series", "1")
	event["rule"] = calendarJSON{"frequency": "daily", "count": 4}
	id := local.create("events/create", event)
	query := "relations?instance=" + local.instance + "&id=" + id + "&occurrenceId="
	link := calendarNoteLink(note, local.instance, id, "2028-02-29")
	paired.request("relations/link", link, 200)
	calendarRows(t, local.request(query+"2028-02-28", nil, 200), "relations", 0)
	calendarRows(t, local.request(query+"2028-02-29", nil, 200), "relations", 1)
	local.request(query+"2028-03-03", nil, 404)
	override := calendarDay("move-one", "1")
	override["id"], override["version"], override["scope"], override["occurrenceId"] = id, 2, "one", "2028-02-29"
	override["startDate"], override["endDate"] = "2028-03-10", "2028-03-11"
	local.request("events/update", override, 200)
	calendarRows(t, paired.request(query+"2028-02-29", nil, 200), "relations", 1)
	local.request(query+"2028-03-10", nil, 404)
	local.request("events/delete", calendarJSON{"requestId": "remove-one", "version": 3, "id": id, "scope": "one", "occurrenceId": "2028-02-29"}, 200)
	paired.request(query+"2028-02-29", nil, 404)
	link["requestId"], link["version"] = "cancelled", 4
	paired.request("relations/link", link, 404)
	calendarRows(t, paired.request(query+"2028-03-01", nil, 200), "relations", 0)
}

func TestCalendarNoteRemap(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	note := testutil.Save(t, a.db, Record{Kind: "note", Title: "关联两次", Date: "2028-02-29"})
	id := local.create("events/create", calendarDay("event", "1"))
	check := func(eventID, key string, count int) {
		t.Helper()
		query := "relations?instance=" + local.instance + "&id=" + eventID + "&occurrenceId=" + key
		calendarRows(t, paired.request(query, nil, 200), "relations", count)
	}
	local.request("relations/link", calendarNoteLink(note, local.instance, id, "single"), 200)
	update := calendarDay("expand", "1")
	update["id"], update["version"] = id, 2
	update["rule"] = calendarJSON{"frequency": "daily", "count": 3}
	local.request("events/update", update, 200)
	check(id, "2028-02-28", 1)
	check(id, "2028-02-29", 0)
	link := calendarNoteLink(note, local.instance, id, "2028-02-29")
	link["version"] = 3
	local.request("relations/link", link, 200)
	update["requestId"], update["scope"], update["version"] = "move", "series", 4
	update["startDate"], update["endDate"] = "2028-02-29", "2028-03-01"
	preview := maps.Clone(update)
	preview["instance"] = local.instance
	data, err := json.Marshal(calendarJSON{"operation": "events/update", "command": preview})
	if err != nil {
		t.Fatal(err)
	}
	w := testutil.Request(t, local.handler, "/api/calendar/preview", string(data), 200)
	var result calendarJSON
	if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	checkCalendarFields(t, result, calendarJSON{"preservedExceptions": 0.0})
	local.request("events/update", update, 200)
	check(id, "2028-02-29", 1)
	check(id, "2028-03-01", 1)
	check(id, "2028-03-02", 0)
	update["requestId"], update["scope"], update["version"], update["occurrenceId"] = "split", "following", 5, "2028-03-01"
	update["startDate"], update["endDate"] = "2028-12-31", "2029-01-01"
	update["rule"] = calendarJSON{"frequency": "daily", "count": 2}
	tail := local.create("events/update", update)
	if tail == id {
		t.Fatal("后段未独立")
	}
	check(id, "2028-02-29", 1)
	check(tail, "2028-12-31", 1)
	check(tail, "2029-01-01", 0)
	update["requestId"], update["scope"], update["version"], update["id"] = "collapse", "series", 1, tail
	delete(update, "occurrenceId")
	delete(update, "rule")
	local.request("events/update", update, 200)
	check(tail, "single", 1)
	local.request("events/delete", calendarJSON{"requestId": "remove", "id": tail, "version": 2}, 200)
	check(id, "2028-02-29", 1)
}

func TestCalendarNoteDeletedTargetDoesNotBlockSeries(t *testing.T) {
	a := testApp(t)
	local, _ := calendarClients(t, a)
	note := testutil.Save(t, a.db, Record{Kind: "note", Title: "将删除", Date: "2028-02-29"})
	event := calendarDay("series", "1")
	event["rule"] = calendarJSON{"frequency": "daily", "count": 3}
	id := local.create("events/create", event)
	local.request("relations/link", calendarNoteLink(note, local.instance, id, "2028-02-29"), 200)
	other := testutil.Save(t, a.db, Record{Kind: "note", Title: "新库中相同编号的备忘录", Date: "2028-02-29"})
	if _, err := a.db.Exec(`INSERT INTO calendar_event_relations VALUES(?,'2028-02-29','note','other-instance',?)`, id, fmt.Sprint(other.ID)); err != nil {
		t.Fatal(err)
	}
	query := "relations?instance=" + local.instance + "&id=" + id + "&occurrenceId=2028-02-29"
	calendarRows(t, local.request(query, nil, 200), "relations", 1)
	event["requestId"], event["version"], event["id"], event["scope"] = "shorten", 2, id, "series"
	delete(event, "rule")
	local.request("events/update", event, 400)
	testutil.Request(t, local.handler, "/api/delete", fmt.Sprintf(`{"id":%d,"version":%d}`, note.ID, note.Version), 200)
	calendarRows(t, local.request(query, nil, 200), "relations", 0)
	checkCalendarFields(t, local.request("events/update", event, 200), calendarJSON{"version": 3.0})
	calendarRows(t, local.request("relations?instance="+local.instance+"&id="+id+"&occurrenceId=single", nil, 200), "relations", 0)
}
