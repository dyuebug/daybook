package records_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
	"daybook/backend/internal/webapi"
)

func TestNoteDetailAccessAndVersion(t *testing.T) {
	db := testutil.Open(t)
	handler := func(local bool) http.Handler {
		return webapi.Guard(db, local, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			records.ServeWithAccess(db, local, w, r)
		}))
	}
	local, paired := handler(true), handler(false)
	instance := storage.Pref(db, "tasks.instance")
	auth := []string{"Authorization", "Bearer " + storage.Pref(db, "pair")}
	const path = "/api/notes/detail?"
	var folder struct{ ID int64 }
	response := testutil.Request(t, local, "/api/note-folders/save", `{"name":"工作"}`, 200)
	if err := json.Unmarshal(response.Body.Bytes(), &folder); err != nil || folder.ID <= 0 {
		t.Fatal("创建文件夹失败", err)
	}
	pin := true
	note := testutil.Save(t, db, records.Record{Kind: "note", RequestID: "create-note", Title: "会议纪要", Date: "2024-02-29",
		Time: "10:15", Body: strings.Repeat("  原文\r\n", 4000), Tag: "标签", Remind: true, Pinned: &pin, FolderID: &folder.ID})
	other := testutil.Save(t, db, records.Record{Kind: "task", Title: "另一业务", Date: note.Date})
	testutil.Save(t, db, records.Record{Kind: "note", Title: "同日其他笔记", Date: note.Date, Body: "不应返回"})
	query := fmt.Sprintf("%sid=%d&instance=%s", path, note.ID, instance)
	changes := func() int64 {
		t.Helper()
		var n int64
		if err := db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := changes()
	testutil.Request(t, paired, query, "", 401)
	testutil.Request(t, local, query, "", 403, "X-Daybook", "")
	testutil.Request(t, local, query, "{}", 404)
	for _, bad := range []string{"", "id=1", "instance=" + instance, "id=1&instance=", "id=0&instance=x", "id=-1&instance=x", "id=1.5&instance=x", "id=1&id=2&instance=x", "id=1&instance=x&instance=y", "id=1&instance=x&kind=task"} {
		testutil.Request(t, local, path+bad, "", 400)
	}
	testutil.Request(t, paired, fmt.Sprintf("%sid=%d&instance=old", path, note.ID), "", 409, auth...)
	testutil.Request(t, local, fmt.Sprintf("%sid=%d&instance=%s", path, other.ID, instance), "", 404)
	read := func(h http.Handler, headers ...string) records.Record {
		t.Helper()
		w := testutil.Request(t, h, query, "", 200, headers...)
		if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "不应返回") {
			t.Fatal("详情响应不应缓存或包含其他记录")
		}
		var out struct {
			Instance string
			Note     records.Record
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Instance != instance || out.Note.Version <= 0 {
			t.Fatal("详情实例或版本无效", err)
		}
		return out.Note
	}
	got := read(paired, auth...)
	if !reflect.DeepEqual(got, note) || !reflect.DeepEqual(read(local), note) || before != changes() {
		t.Fatal("读取原件丢失信息或产生写入")
	}
	// 按写作会话的原件更新，重发同一快照只确认一次。旧版本不能覆盖或删除新内容。
	save := func(v records.Record, status int) {
		t.Helper()
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		testutil.Request(t, paired, "/api/save", string(data), status, auth...)
	}
	got.Title = "修改标题"
	save(got, 200)
	save(got, 200)
	save(note, 409)
	updated := read(local)
	if updated.Version != note.Version+1 || updated.Title != got.Title || updated.Body != note.Body {
		t.Fatal("原件重放、版本保护或正文保留失败")
	}
	for _, tc := range []struct {
		version int64
		status  int
	}{{note.Version, 409}, {updated.Version, 200}} {
		testutil.Request(t, paired, "/api/delete", fmt.Sprintf(`{"id":%d,"version":%d}`, note.ID, tc.version), tc.status, auth...)
	}
	testutil.Request(t, local, query, "", 404)
}
