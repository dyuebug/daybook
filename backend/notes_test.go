package backend

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

const noteListURL = "/api/list?day=2026-12-25&kind=note"

func noteResults(t *testing.T, h http.Handler, path string) []Record {
	t.Helper()
	w := testutil.Request(t, h, path, "", 200)
	var items []Record
	if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil || items == nil {
		t.Fatalf("读取列表失败 %v", err)
	}
	return items
}

func postNote(t *testing.T, h http.Handler, body string) Record {
	t.Helper()
	w := testutil.Request(t, h, "/api/save", body, 200)
	var r Record
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || r.ID <= 0 || r.Pinned == nil || r.FolderID == nil || r.Version < 1 {
		t.Fatalf("保存结果无效 %+v %v", r, err)
	}
	return r
}

func TestLegacyNoteUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	const body = "  # 保留缩进\r\n第二行\n"
	_, err = legacy.Exec(`CREATE TABLE records(
		id INTEGER PRIMARY KEY AUTOINCREMENT, kind TEXT NOT NULL, title TEXT NOT NULL, date TEXT NOT NULL, time TEXT NOT NULL,
		body TEXT NOT NULL, tag TEXT NOT NULL, amount REAL NOT NULL, distance REAL NOT NULL, kcal REAL NOT NULL,
		done INTEGER NOT NULL, remind INTEGER NOT NULL, updated INTEGER NOT NULL);
		INSERT INTO records VALUES(17,'note','原笔记','2026-12-25','09:10',?,'助手文档',0,0,0,0,0,1660000000)`, body)
	if err != nil {
		t.Fatal(err)
	}
	if err = legacy.Close(); err != nil {
		t.Fatal(err)
	}
	for pass := range 2 {
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		h := newApp(db, true).routes()
		for _, path := range []string{noteListURL, "/api/list?day=2026-12-25", "/api/list?day=2026-12-25&kind=all&q=助手文档"} {
			rows := noteResults(t, h, path)
			if len(rows) != 1 || rows[0].ID != 17 || rows[0].Created != 1660000000 || rows[0].Tag != "助手文档" ||
				rows[0].Pinned == nil || rows[0].FolderID == nil || *rows[0].Pinned != (pass == 1) || *rows[0].FolderID != int64(pass) {
				t.Fatalf("升级后记录有误 %+v", rows)
			}
			if pass == 0 && (rows[0].Body != body || rows[0].Version != 1 || rows[0].Time != "09:10") ||
				pass == 1 && (rows[0].Body != "旧客户端编辑" || rows[0].Version != 3) {
				t.Fatalf("旧记录读取或更新异常 %+v", rows[0])
			}
		}
		if pass == 0 {
			testutil.Request(t, h, "/api/note-folders/save", `{"name":"归档"}`, 200)
			postNote(t, h, `{"id":17,"kind":"note","date":"2026-12-25","body":"第一次编辑","pinned":true,"folderId":1,"version":1}`)
			postNote(t, h, `{"id":17,"kind":"note","title":"第二版","date":"2026-12-25","body":"旧客户端编辑"}`)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNoteLifecycle(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	const folder = "/api/note-folders"
	testutil.Request(t, h, folder+"/save", `{"id":0,"name":" 读书 "}`, 200)
	testutil.Request(t, h, folder+"/save", `{"id":1,"name":"旅行"}`, 200)
	if got := testutil.Request(t, h, folder, "", 200).Body.String(); !strings.Contains(got, `{"id":1,"name":"旅行"}`) {
		t.Fatal(got)
	}
	const create = `{"kind":"note","date":"2026-12-25","body":"  第一行\n  第二行  ","folderId":1,"pinned":true,"requestId":"create-1"}`
	first := postNote(t, h, create)
	if first.Title != "" || first.Created != first.Updated || first.Created <= 0 || first.Body != "  第一行\n  第二行  " || postNote(t, h, create).ID != first.ID {
		t.Fatalf("创建或重试异常 %+v", first)
	}
	testutil.Request(t, h, "/api/save", strings.Replace(create, "第一", "不同", 1), 409)
	second := postNote(t, h, `{"kind":"note","date":"2026-12-24","title":"Trip List"}`)
	third := postNote(t, h, `{"kind":"note","date":"2026-01-01","body":"山海"}`)
	// 隔离真实时钟，确保按修改时间而非记录日期排序。
	if _, err := a.db.Exec("UPDATE records SET updated=id WHERE kind='note'"); err != nil {
		t.Fatal(err)
	}
	check := func(query string, ids ...int64) {
		t.Helper()
		rows := noteResults(t, h, noteListURL+query)
		if len(rows) != len(ids) {
			t.Fatalf("%s 记录数 %d，预期 %d", query, len(rows), len(ids))
		}
		for i, r := range rows {
			if r.ID != ids[i] {
				t.Fatalf("%s 第 %d 条 %d，预期 %d", query, i, r.ID, ids[i])
			}
		}
	}
	check("", first.ID, third.ID, second.ID)
	check("&q=trip", second.ID)
	check("&folderId=1&q=第二行", first.ID)
	check("&folderId=0", third.ID, second.ID)
	check("&q=%27%20OR%201=1")
	update := fmt.Sprintf(`{"id":%d,"kind":"note","version":1,"date":"2026-12-24","title":"车票"}`, second.ID)
	if postNote(t, h, update).Version != 2 || postNote(t, h, update).Version != 2 {
		t.Fatal("重复编辑导致版本错误")
	}
	testutil.Request(t, h, "/api/save", strings.Replace(update, "车票", "过期内容", 1), 409)
	testutil.Request(t, h, "/api/delete", fmt.Sprintf(`{"id":%d,"version":1}`, second.ID), 409)
	check("", first.ID, second.ID, third.ID)
	testutil.Request(t, h, folder+"/delete", `{"id":1}`, 200)
	check("&folderId=1")
	check("&folderId=0", first.ID, second.ID, third.ID)
	got := noteResults(t, h, noteListURL)[0]
	if got.Body != first.Body || got.Version != 2 || *got.FolderID != 0 || !*got.Pinned {
		t.Fatalf("删除文件夹影响笔记 %+v", got)
	}
	got = postNote(t, h, fmt.Sprintf(`{"id":%d,"kind":"note","date":"2026-12-25","pinned":false,"version":2,"body":"已取消置顶"}`, first.ID))
	if *got.Pinned {
		t.Fatal("取消置顶失败")
	}
	testutil.Request(t, h, "/api/delete", fmt.Sprintf(`{"id":%d,"version":3}`, first.ID), 200)
	testutil.Request(t, h, "/api/delete", fmt.Sprintf(`{"id":%d}`, second.ID), 200)
	check("", third.ID)
	var n int
	if err := a.db.QueryRow("SELECT count(*) FROM note_meta").Scan(&n); err != nil || n != 1 {
		t.Fatalf("删除后元数据异常 %d %v", n, err)
	}
}

func TestNoteGuardAndInvalidRequests(t *testing.T) {
	a := testApp(t)
	remote := newApp(a.db, false).routes()
	const path = "/api/note-folders/save"
	const body = `{"name":"资料"}`
	auth := "Bearer " + storage.Pref(a.db, "pair")
	testutil.Request(t, remote, path, body, 401)
	testutil.Request(t, remote, path, body, 403, "Authorization", auth, "Origin", "https://other.invalid")
	testutil.Request(t, remote, path, body, 403, "Authorization", auth, "X-Daybook", "")
	testutil.Request(t, remote, path, body, 200, "Authorization", auth)
	h := a.routes()
	for _, bad := range []string{body, `{"name":"  "}`, `{"name":"A\nB"}`, `{"name":"` + strings.Repeat("记", 61) + `"}`, `{"name":"不存在","id":2}`} {
		testutil.Request(t, h, path, bad, 400)
	}
	for _, query := range []string{"&folderId=-1", "&folderId=abc", "&folderId=0&folderId=1", "&offset=no"} {
		testutil.Request(t, h, noteListURL+query, "", 400)
	}
	testutil.Request(t, h, "/api/save", `{"kind":"note","date":"2026-12-25","folderId":2}`, 400)
	testutil.Request(t, h, "/api/save", `{"kind":"task","date":"2026-12-25","title":"其他","pinned":true}`, 400)
	if rows := noteResults(t, h, noteListURL); len(rows) != 0 {
		t.Fatal("无效请求不应写入")
	}
}

func TestNoteRollback(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	r := postNote(t, h, `{"kind":"note","date":"2026-12-25","body":"原始正文"}`)
	_, err := a.db.Exec(`CREATE TRIGGER fail_meta BEFORE UPDATE ON note_meta
		BEGIN SELECT RAISE(ABORT,'internal-db-error'); END`)
	if err != nil {
		t.Fatal(err)
	}
	r.Body = "不能部分写入"
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	w := testutil.Request(t, h, "/api/save", string(data), 500)
	if strings.Contains(w.Body.String(), "internal-db-error") {
		t.Fatal("向客户端泄露数据库错误")
	}
	rows := noteResults(t, h, noteListURL)
	if len(rows) != 1 || rows[0].Body != "原始正文" || rows[0].Version != 1 {
		t.Fatalf("正文或版本未回滚 %+v", rows)
	}
}
