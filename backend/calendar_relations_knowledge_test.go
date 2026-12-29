package backend

import (
	"encoding/json"
	"maps"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestCalendarKnowledgeRelations(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	kb := func(path string, input calendarJSON) calendarJSON {
		t.Helper()
		var body string
		if input != nil {
			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			body = string(raw)
		}
		w := testutil.Request(t, local.handler, "/api/knowledge/"+path, body, 200, local.headers...)
		var result calendarJSON
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	scope := kb("scope", nil)
	instance := scope["instanceId"].(string)
	noHeader := local
	local.headers = []string{"X-KB-Instance", instance}
	paired.headers = append(paired.headers, "X-KB-Instance", instance)
	book := kb("books/save", calendarJSON{"name": "会议记录"})
	doc := kb("documents/create", calendarJSON{"bookId": book["id"], "title": "单次会议", "body": "仅原业务可读", "instanceId": instance, "userId": scope["userId"]})
	folder := kb("folders/create", calendarJSON{"bookId": book["id"], "title": "目录"})
	event := calendarDay("event", "1")
	event["rule"] = calendarJSON{"frequency": "daily", "count": 3}
	id := local.create("events/create", event)
	query := "relations?instance=" + local.instance + "&id=" + id + "&occurrenceId=2028-02-29"
	path := query + "&knowledge=1"
	link := calendarJSON{"kind": "knowledge", "id": id, "occurrenceId": "2028-02-29", "requestId": "link-doc", "version": 1,
		"targetInstance": instance, "targetId": doc["id"], "targetVersion": doc["revision"]}
	testutil.Request(t, paired.handler, "/api/calendar/"+path, "", 401, "X-KB-Instance", instance)
	noHeader.request(path, nil, 409)
	search := calendarJSON{"from": "2028-02-28", "until": "2028-03-01", "sources": "knowledge,event", "keyword": "仅原业务可读"}
	noHeader.request("search", search, 409)
	staleClient := noHeader
	staleClient.headers = []string{"X-KB-Instance", "stale"}
	staleClient.request("search", search, 409)
	calendarRows(t, paired.request("search", search, 200), "results", 0)
	noHeader.request("relations/link", link, 409)
	for _, tc := range []struct {
		key    string
		value  any
		status int
	}{
		{"targetInstance", "stale", 409}, {"targetInstance", "", 400}, {"targetVersion", 0, 400},
		{"targetVersion", 2, 409}, {"targetId", folder["id"], 404}, {"targetId", "", 400},
	} {
		body := maps.Clone(link)
		body[tc.key] = tc.value
		paired.request("relations/link", body, tc.status)
	}
	checkCalendarFields(t, paired.request("relations/link", link, 200), calendarJSON{"version": 2.0, "replayed": false})
	checkCalendarFields(t, local.request("relations/link", link, 200), calendarJSON{"version": 2.0, "replayed": true})
	calendarRows(t, noHeader.request(query, nil, 200), "relations", 0)
	calendarRows(t, paired.request("relations?instance="+local.instance+"&id="+id+"&occurrenceId=2028-02-28&knowledge=1", nil, 200), "relations", 0)
	changes := func() int {
		var n int
		if err := a.db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	read := func() calendarJSON {
		t.Helper()
		before := changes()
		response := paired.request(path, nil, 200)
		if response["instance"] != local.instance || changes() != before {
			t.Fatal("读取关联产生写入或实例不符")
		}
		return calendarRows(t, response, "relations", 1)[0]
	}
	visible := func() {
		t.Helper()
		row := read()
		if len(row) != 6 {
			t.Fatalf("可见项返回非必要信息 %v", row)
		}
		checkCalendarFields(t, row, calendarJSON{"kind": "knowledge", "targetInstance": instance, "targetId": doc["id"], "bookId": book["id"], "version": doc["revision"], "title": doc["title"]})
	}
	hidden := func(current string) string {
		t.Helper()
		row := read()
		checkCalendarFields(t, row, calendarJSON{"kind": "knowledge", "targetInstance": current, "unavailable": true})
		ref, ok := row["relationRef"].(string)
		if len(row) != 4 || !ok || ref == "" {
			t.Fatalf("失效引用泄露信息或缺少解除凭据 %v", row)
		}
		return ref
	}
	visible()
	doc = kb("documents/save", calendarJSON{"id": doc["id"], "title": "更新标题", "body": "原件已修改", "revision": doc["revision"], "instanceId": instance, "userId": scope["userId"]})
	visible()
	unlink := maps.Clone(link)
	unlink["requestId"], unlink["version"] = "unlink-doc", 2
	local.request("relations/unlink", unlink, 409)
	unlink["targetVersion"] = doc["revision"]
	local.request("relations/unlink", unlink, 200)
	calendarRows(t, local.request(path, nil, 200), "relations", 0)
	link["requestId"], link["version"], link["targetVersion"] = "link-again", 3, doc["revision"]
	local.request("relations/link", link, 200)
	deleted := kb("nodes/delete", calendarJSON{"id": doc["id"], "revision": doc["revision"]})
	ref := hidden(instance)
	remove := calendarJSON{"kind": "knowledge", "id": id, "occurrenceId": "2028-02-29", "requestId": "remove-hidden", "version": 4,
		"targetInstance": instance, "relationRef": ref}
	local.request("relations/link", remove, 400)
	wrong := maps.Clone(remove)
	wrong["occurrenceId"] = "2028-02-28"
	paired.request("relations/unlink", wrong, 409)
	wrong = maps.Clone(remove)
	wrong["targetId"] = doc["id"]
	paired.request("relations/unlink", wrong, 400)
	unlink["requestId"], unlink["version"] = "missing", 4
	local.request("relations/unlink", unlink, 404)
	doc = kb("nodes/restore", calendarJSON{"id": doc["id"], "revision": deleted["revision"]})
	local.request("relations/unlink", remove, 409)
	visible()

	// 模拟仅恢复知识库后同号文档仍可见，旧日程关联必须保持不可用。
	const restored = "restored-isolated-test"
	if _, err := a.db.Exec("UPDATE kb_scope SET instance_id=? WHERE id=1", restored); err != nil {
		t.Fatal(err)
	}
	paired.request(path, nil, 409)
	paired.request("relations/link", link, 409)
	local.headers[1] = restored
	paired.headers[len(paired.headers)-1] = restored
	remove["targetInstance"] = restored
	local.request("relations/unlink", remove, 409)
	remove["relationRef"] = hidden(restored)
	// 失效项跟随拆分起点迁移。原日程的凭据不能用于新日程，即使两者指向同一原文。
	event["requestId"], event["id"], event["version"] = "split-hidden", id, 4
	event["scope"], event["occurrenceId"] = "following", "2028-02-29"
	event["startDate"], event["endDate"] = "2028-12-31", "2029-01-01"
	event["rule"] = calendarJSON{"frequency": "daily", "count": 2}
	tail := local.create("events/update", event)
	local.request(path, nil, 404)
	path = "relations?instance=" + local.instance + "&id=" + tail + "&occurrenceId=2028-12-31&knowledge=1"
	remove["id"], remove["occurrenceId"], remove["version"] = tail, "2028-12-31", 1
	local.request("relations/unlink", remove, 409)
	remove["relationRef"] = hidden(restored)
	checkCalendarFields(t, paired.request("relations/unlink", remove, 200), calendarJSON{"version": 2.0, "replayed": false})
	checkCalendarFields(t, local.request("relations/unlink", remove, 200), calendarJSON{"version": 2.0, "replayed": true})
	calendarRows(t, local.request(path, nil, 200), "relations", 0)
	checkCalendarFields(t, kb("document?id="+doc["id"].(string), nil), calendarJSON{"revision": doc["revision"], "body": "原件已修改"})
}
