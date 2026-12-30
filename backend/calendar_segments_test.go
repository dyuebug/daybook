package backend

import (
	"daybook/backend/internal/testutil"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestMultiBlockCalendar(t *testing.T) {
	a := testApp(t)
	local, shared := calendarClients(t, a)
	task := local.task("", calendarJSON{"requestId": "multi", "title": "分段"}, 200)
	id := fmt.Sprintf("%.0f", task["id"])
	for i, stamp := range []int64{0, 1800, 5400} {
		local.task("/"+id+"/time-block", calendarJSON{"action": "add", "requestId": fmt.Sprint("part", i), "version": i + 1,
			"timeBlock": calendarJSON{"startAt": stamp, "endAt": stamp + 3600, "timezone": "UTC"}}, 200)
	}
	rows := calendarRows(t, shared.request("range?from=1970-01-01&until=1970-01-02&zone=UTC&sources=task", nil, 200), "items", 3)
	keys := map[any]bool{}
	for _, r := range rows {
		if keys[r["key"]] || r["sourceId"] != id || r["blockId"] == nil || r["timeKind"] != "planned" {
			t.Fatal(rows)
		}
		keys[r["key"]] = true
	}
	days := local.request("density?year=1970&zone=UTC&sources=task", nil, 200)["days"].(calendarJSON)
	checkCalendarFields(t, days, calendarJSON{"1970-01-01": 3.0})
}

func TestTaskDocumentScopeAndReplay(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	item := local.task("", calendarJSON{"requestId": "item", "title": "文档关联"}, 200)
	path := fmt.Sprintf("/%.0f/documents", item["id"])
	read := path + "?instance=" + local.instance
	local.task(read, nil, 409)
	testutil.Request(t, paired.handler, "/api/tasks"+read, "", 401)
	var scope calendarJSON
	if err := json.Unmarshal(testutil.Request(t, local.handler, "/api/knowledge/scope", "", 200).Body.Bytes(), &scope); err != nil {
		t.Fatal(err)
	}
	kb := scope["instanceId"].(string)
	book := kbCall(t, local.handler, "books/save", kbPayload{"name": "工作"})
	doc := kbCall(t, local.handler, "documents/create", kbPayload{"bookId": book.ID, "title": "任务附件", "body": "正文禁止投影"})
	local.headers = []string{"X-KB-Instance", kb}
	cmd := calendarJSON{"requestId": "link", "version": 1, "action": "link", "targetId": doc.ID, "targetInstance": "old", "revision": doc.Revision}
	local.task(path, cmd, 409)
	cmd["targetInstance"] = kb
	for range 2 {
		local.task(path, cmd, 200)
	}
	result := local.task(read, nil, 200)
	links := calendarRows(t, result, "links", 1)
	if links[0]["title"] != "任务附件" || strings.Contains(fmt.Sprint(result), "正文禁止投影") {
		t.Fatal(result)
	}
	local.task(path, calendarJSON{"requestId": "unlink", "version": 2, "action": "unlink", "linkId": links[0]["linkId"], "targetInstance": kb}, 200)
	calendarRows(t, local.task(read, nil, 200), "links", 0)
}

func TestSegmentsFreeUnionAndStaleSchedule(t *testing.T) {
	f := newAIFixture(t)
	f.now = time.Date(2025, 1, 6, 8, 0, 0, 0, time.UTC)
	settings := f.task("/ai", calendarJSON{"action": "info"}, 200)["settings"].(calendarJSON)
	pref := settings["plan"].(calendarJSON)
	pref["focusLimit"], pref["maxMinutes"], pref["buffer"] = 2, 180, 0
	f.task("/ai", calendarJSON{"action": "settings", "settings": settings}, 200)
	a := f.task("", calendarJSON{"title": "准备", "priority": 3, "requestId": "prepare"}, 200)
	b := f.task("", calendarJSON{"title": "检查", "priority": 3, "requestId": "verify", "estimateMinutes": 30}, 200)
	start := f.now.Unix() + 3600
	add := func(v int, offset, duration int64) {
		f.task(fmt.Sprintf("/%.0f/time-block", a["id"]), calendarJSON{"action": "add", "version": v, "requestId": fmt.Sprint("add", v),
			"timeBlock": calendarJSON{"startAt": start + offset, "endAt": start + offset + duration, "timezone": "UTC"}}, 200)
	}
	add(1, 0, 3600)
	add(2, 1800, 3600)
	add(3, 5400, 1800)
	if _, err := f.db.Exec(`INSERT INTO focus_sessions(id,task_id,title,mode,planned,elapsed,started_at,ended_at,state)
 VALUES(100,?1,'准备','countup',0,600,?2,?2+600,'finished')`, a["id"], start); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec("INSERT INTO focus_segments(session_id,started_at,ended_at) VALUES(100,?1,?1+600)", start); err != nil {
		t.Fatal(err)
	}
	report := f.request("analysis?from=2025-01-06&until=2025-01-07&sources=task,focus", nil, 200)
	checkCalendarFields(t, report, calendarJSON{"taskCount": 1.0, "taskSeconds": 9000.0})
	checkCalendarFields(t, report["totals"].(calendarJSON), calendarJSON{"plannedSeconds": 9000.0, "busySeconds": 7200.0, "conflictSeconds": 1800.0, "focusSeconds": 600.0, "freeSeconds": 25200.0})
	free := f.parse("空闲", `{"kind":"free","date":"2025-01-06","before":"12:00"}`, 200)
	if !strings.Contains(fmt.Sprint(free["lines"]), "11:00 – 12:00") {
		t.Fatal(free)
	}
	p := f.parse("安排", `{"kind":"schedule","date":"2025-01-06","after":"09:00","before":"12:00"}`, 200)
	row := calendarRows(t, p, "rows", 1)[0]
	if row["title"] != "检查" || !strings.Contains(fmt.Sprint(row["detail"]), "11:00 – 11:30") {
		t.Fatal(row)
	}
	add(4, 7200, 1800)
	f.request("ai/confirm", confirmAI(p, "1"), 409)
	if f.task("/"+fmt.Sprint(b["id"]), nil, 200)["timeBlock"] != nil {
		t.Fatal("过期方案不能覆盖新占用")
	}
}
