package backend

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestCalendarKnowledgeDaily(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	book := kbCall(t, local.handler, "books/save", kbPayload{"name": "私密知识库"})
	const day = "2024-02-29"
	open := func(date string) kbResult {
		t.Helper()
		w := testutil.Request(t, local.handler, kbPrefix+"daily/open", kbJSON(t, kbPayload{"date": date}), 200)
		var doc kbResult
		if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil || doc.BookID != book.ID {
			t.Fatal("创建每日记录失败", err)
		}
		return kbCall(t, local.handler, "document?id="+doc.ID, nil)
	}
	open("2023-12-31")
	doc := open(day)
	open("2025-01-01")
	kbCall(t, local.handler, "documents/create", kbPayload{"bookId": book.ID, "title": day, "body": "私密普通文档"})
	doc = kbCall(t, local.handler, "documents/save", kbPayload{"id": doc.ID, "revision": doc.Revision,
		"title": "闰日纪要", "body": strings.Repeat("私密正文", 2000), "instanceId": doc.InstanceID, "userId": doc.UserID})

	const base = "range?from=2024-02-28&until=2024-03-01&zone=Pacific%2FHonolulu"
	const query = base + "&sources=event%2Cknowledge"
	const density = "density?year=2024&zone=Pacific%2FKiritimati&sources=knowledge"
	calendarRows(t, local.request(base, nil, 200), "items", 0)
	for _, path := range []string{query, density} {
		testutil.Request(t, paired.handler, "/api/calendar/"+path, "", 401, "X-KB-Instance", doc.InstanceID)
		for _, c := range []calendarClient{local, paired} {
			checkCalendarFields(t, c.request(path, nil, 409), calendarJSON{"code": "SCOPE_CONFLICT"})
			c.headers = append(c.headers, "X-KB-Instance", "old")
			checkCalendarFields(t, c.request(path, nil, 409), calendarJSON{"code": "SCOPE_CONFLICT"})
		}
	}
	local.headers = []string{"X-KB-Instance", doc.InstanceID}
	paired.headers = append(paired.headers, local.headers...)
	local.request("day?date="+day+"&sources=knowledge", nil, 400)
	local.request(query+"&instance=old", nil, 409)
	local.request(query+"&sources=note", nil, 400)
	changes := func() int64 {
		t.Helper()
		var n int64
		if err := a.db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	verify := func(count int) {
		t.Helper()
		before := changes()
		for _, c := range []calendarClient{local, paired} {
			page := c.request(query, nil, 200)
			checkCalendarFields(t, page["layers"].(calendarJSON), calendarJSON{"knowledge": "ok", "event": "ok"})
			year := c.request(density, nil, 200)
			days := year["days"].(calendarJSON)
			if len(days) != count || count == 1 && days[day] != 1.0 || year["items"] != nil {
				t.Fatal("年密度不准确", year)
			}
			raw, _ := json.Marshal([]calendarJSON{page, year})
			annual, _ := json.Marshal(year)
			if strings.Contains(string(raw), "私密") || strings.Contains(string(raw), `"body"`) ||
				strings.Contains(string(annual), doc.ID) || strings.Contains(string(annual), doc.Title) {
				t.Fatal("日历泄露正文或年密度泄露文档元数据")
			}
			for _, item := range calendarRows(t, page, "items", count) {
				checkCalendarFields(t, item, calendarJSON{"key": "knowledge:" + doc.ID + ":" + day, "sourceId": doc.ID, "source": "knowledge",
					"title": doc.Title, "allDay": true, "timeKind": "business", "version": float64(doc.Revision), "startDate": day, "occurrenceId": day})
				checkCalendarFields(t, item["knowledge"].(calendarJSON), calendarJSON{"bookId": book.ID, "instanceId": doc.InstanceID})
				checkCalendarFields(t, item["capabilities"].(calendarJSON), calendarJSON{"view": true, "openSource": true, "edit": false, "delete": false, "move": false})
			}
		}
		if before != changes() {
			t.Fatal("日历读取产生了写入")
		}
	}
	verify(1)
	deleted := kbCall(t, local.handler, "nodes/delete", doc.ref())
	verify(0)
	kbCall(t, local.handler, "nodes/restore", deleted.ref())
	doc = kbCall(t, local.handler, "document?id="+doc.ID, nil)
	verify(1)
	book = kbCall(t, local.handler, "book?id="+book.ID, nil)
	kbCall(t, local.handler, "books/delete", book.ref())
	verify(0)
}

func TestCalendarKnowledgeHTTPGuard(t *testing.T) {
	a := testApp(t)
	local, _ := calendarClients(t, a)
	scope := testutil.Request(t, local.handler, kbPrefix+"scope", "", 200).Header().Get("X-KB-Instance")
	if scope == "" {
		t.Fatal("缺少知识库实例")
	}
	id := local.create("events/create", calendarDay("guard-event", "1"))
	query := "relations?instance=" + local.instance + "&id=" + id + "&occurrenceId=single"
	local.request(query, nil, 200)
	for _, invalid := range []string{"", "0", "yes", "1&knowledge=1"} {
		local.request(query+"&knowledge="+invalid, nil, 400)
	}
	local.request(query+"&knowledge=1", nil, 409)
	guarded := local
	guarded.headers = []string{"X-KB-Instance", scope}
	guarded.request(query+"&knowledge=1", nil, 200)
	for _, op := range []string{"link", "unlink"} {
		path := "/api/calendar/relations/" + op
		target := fmt.Sprintf(`"TARGETINSTANCE":%q`, scope)
		testutil.Request(t, local.handler, path, `{"Kind":"knowledge",`+target+"}", 409)
		testutil.Request(t, local.handler, path, `{"kind":"knowledge","targetInstance":"stale"}`, 409, guarded.headers...)
		for _, bad := range []string{`"kind":"note","Kind":"knowledge",` + target, `"kind":"knowledge","kind":null,` + target,
			`"kind":"knowledge","targetInstance":"old",` + target, `"kind":"knowledge"`} {
			testutil.Request(t, local.handler, path, "{"+bad+"}", 400, guarded.headers...)
		}
	}
}
