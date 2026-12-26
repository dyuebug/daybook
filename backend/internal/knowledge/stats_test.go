package knowledge

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func statsHandler(t *testing.T, db *sql.DB) http.Handler {
	t.Helper()
	dir := t.TempDir()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeHTTP(db, dir, w, r) })
}

func readStats[T any](t *testing.T, handler http.Handler, part string) T {
	t.Helper()
	w := testutil.Request(t, handler, "/api/knowledge/stats?part="+part, "", 200)
	var result T
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || strings.Contains(w.Body.String(), "隐私正文") {
		t.Fatal("统计响应格式或隐私问题", part, err)
	}
	return result
}

func TestStatsOverviewAndOrganization(t *testing.T) {
	db := testutil.Open(t)
	handler := statsHandler(t, db)
	overview := func() knowledgeTotals { return readStats[knowledgeTotals](t, handler, "overview") }
	page := func(part string) statsPage { return readStats[statsPage](t, handler, part) }
	if total := overview(); total != (knowledgeTotals{}) {
		t.Fatal(total)
	}
	a := mustRun(t, db, saveBook, bookInput{Name: "甲"})
	b := mustRun(t, db, saveBook, bookInput{Name: "乙"})
	folder := mustRun(t, db, createFolder, createInput{a.ID, "", "目录"})
	target := linkDoc(t, db, b.ID, "", "同名", "隐私正文 🎯\t")
	twin := linkDoc(t, db, a.ID, folder.ID, "同名", target.Body)
	empty := linkDoc(t, db, a.ID, "", "空白", " \n\ufeff\u3000")
	source := linkDoc(t, db, a.ID, "", "来源", "")
	body := "隐私正文 [[id:" + target.ID + "|一]] [[id:" + target.ID + "|二]] [[id:" + source.ID + "|自身]]\n[[不存在]]"
	source = editDocument(t, db, source, body, false)
	tag := mustRun(t, db, saveTag, tagInput{Name: "标签"})
	enabled := true
	mustRun(t, db, setTag, tagLink{target.ID, tag.ID, &enabled})
	mustRun(t, db, saveNote, noteInput{Body: "隐私正文"})
	if _, err := db.Exec(`INSERT INTO kb_attachments(id,name,ext,mime,size,sha256,width,height,created_at,updated_at)
 VALUES('abc','中文.txt','txt','text/plain',123,'x',0,0,1,1)`); err != nil {
		t.Fatal(err)
	}
	want := knowledgeTotals{Books: 2, Documents: 4, Folders: 1, Characters: int64(10 + countCharacters(body)), Tags: 1, Attachments: 1, Bytes: 123, Links: 2, Notes: 1, Isolated: 2, Untagged: 3}
	if got := overview(); got != want {
		t.Fatalf("概览=%+v，预期=%+v", got, want)
	}
	for part, n := range map[string]int{"untagged": 3, "unreferenced": 3, "isolated": 2, "blank": 1, "sameTitle": 2, "sameBody": 2, "broken": 1, "cited": 1, "tags": 1, "books": 2, "recent": 4, "archived": 0, "attachments": 1, "stale": 0} {
		result := page(part)
		if result.More || result.Pending != 0 || len(result.Items) != n {
			t.Fatalf("%s: %+v", part, result)
		}
	}
	if got := page("cited").Items[0]; got.ID != target.ID || got.Count != 2 {
		t.Fatal(got)
	}
	if got := page("broken").Items[0]; got.ID != source.ID || got.Line != 2 || got.Raw != "[[不存在]]" || got.Offset != strings.Index(body, got.Raw) {
		t.Fatal(got)
	}
	if got := page("tags").Items[0]; got.ID != tag.ID || got.Count != 1 {
		t.Fatal(got)
	}
	if got := page("attachments").Items[0]; got.Size != 123 || got.MIME != "text/plain" {
		t.Fatal(got)
	}
	if got := page("blank").Items[0]; got.ID != empty.ID {
		t.Fatal(got)
	}
	first, second := page("sameBody&limit=1"), page("sameBody&limit=1&offset=1")
	if !first.More || second.More || first.Items[0].ID == second.Items[0].ID || second.Items[0].Count != 2 {
		t.Fatal(first, second)
	}
	if first.Items[0].Group == "" || first.Items[0].Group != second.Items[0].Group {
		t.Fatal("重复组标识跨页不一致", first, second)
	}
	hidden := mustRun(t, db, bookVisibility(false), change{b.ID, b.Revision})
	if got := overview(); got.Books != 1 || got.Documents != 3 || got.Links != 0 || got.Isolated != 3 || len(page("broken").Items) != 3 || len(page("tags").Items) != 0 || len(page("sameTitle").Items) != 0 {
		t.Fatal(got)
	}
	mustRun(t, db, bookVisibility(true), change{b.ID, hidden.Revision})
	if got := overview(); got != want {
		t.Fatal(got)
	}
	editDocument(t, db, twin, "改", true)
	if got := overview(); got.Characters != want.Characters-4 || len(page("sameBody").Items) != 0 {
		t.Fatal("修改后指标失效", got)
	}
	if _, err := db.Exec("UPDATE kb_document_edits SET edited_at=1 WHERE node_id=?", empty.ID); err != nil {
		t.Fatal(err)
	}
	if got := page("stale").Items; len(got) != 1 || got[0].ID != empty.ID {
		t.Fatal(got)
	}
	if got := page("recent").Items; got[len(got)-1].ID != empty.ID {
		t.Fatal(got)
	}
}

func TestStatsArchiveAndValidation(t *testing.T) {
	db := testutil.Open(t)
	h := statsHandler(t, db)
	d := makeDocument(t, db)
	for _, q := range []string{"trend&days=367", "trend&zone=Not-a-zone", "calendar&month=2024-13", "unrecognized", "recent&offset=-1", "books&limit=101", "tags&limit=bad", "stale&days=0"} {
		testutil.Request(t, h, "/api/knowledge/stats?part="+q, "", 400)
	}
	post := func(payload string, status int) {
		testutil.Request(t, h, "/api/knowledge/books/archive", fmt.Sprintf(`{"id":%q,%s}`, d.BookID, payload), status)
	}
	post(`"revision":1`, 400)
	post(`"revision":1,"archived":true`, 200)
	post(`"revision":1,"archived":false`, 409)
	post(`"revision":2,"archived":true`, 200)
	got := readStats[statsPage](t, h, "archived")
	if len(got.Items) != 1 || !got.Items[0].Archived || got.Items[0].Revision != 2 || got.Items[0].Count != 1 {
		t.Fatal(got)
	}
	if after := mustRun(t, db, document, d.ID); after != d {
		t.Fatal("归档修改了文档")
	}
	post(`"revision":2,"archived":false`, 200)
	if len(readStats[statsPage](t, h, "archived").Items) != 0 {
		t.Fatal("取消归档失败")
	}
}

func TestStatsTrendAndCalendar(t *testing.T) {
	db := testutil.Open(t)
	h := statsHandler(t, db)
	d := makeDocument(t, db)
	d = editDocument(t, db, d, "首次", true)
	d = editDocument(t, db, d, "再次", true)
	d = editDocument(t, db, d, d.Body, false)
	d = mustRun(t, db, restoreVersion, restoreVersionInput{change{d.ID, d.Revision}, d.scope, 1})
	folder := mustRun(t, db, createFolder, createInput{d.BookID, "", "目录"})
	moved := mustRun(t, db, move, moveInput{change: change{d.ID, d.Revision}, BookID: d.BookID, ParentID: folder.ID})
	d = mustRun(t, db, document, moved.ID)
	now := time.Date(2026, 4, 30, 16, 0, 0, 0, time.UTC)
	for _, stmt := range []struct {
		sql string
		arg any
	}{
		{"UPDATE kb_nodes SET created_at=? WHERE kind='document'", now.UnixMilli() - 1},
		{"UPDATE kb_edit_coverage SET since=?", now.UnixMilli()},
		{"UPDATE kb_edit_events SET edited_at=?", now.UnixMilli()},
		{"UPDATE kb_daily_settings SET timezone=?", "Asia/Shanghai"},
		{"INSERT INTO kb_daily_notes VALUES('2026-05-01',?)", d.ID},
	} {
		if _, err := db.Exec(stmt.sql, stmt.arg); err != nil {
			t.Fatal(err)
		}
	}
	readTrend := func() knowledgeTrend {
		v, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) {
			return statsTrend(t.Context(), tx, statsOptions{days: 2, zone: "UTC"}, now)
		})
		if err != nil {
			t.Fatal(err)
		}
		return v.(knowledgeTrend)
	}
	got := readTrend()
	if got.Days[0].Created != 1 || got.Days[0].Edited != nil || got.Days[1].Date != "2026-05-01" || got.Days[1].Created != 0 || got.Days[1].Edited == nil || *got.Days[1].Edited != 3 || got.Incomplete {
		t.Fatal(got)
	}
	calendar := func(month string) []calendarDay { return readStats[[]calendarDay](t, h, "calendar&month="+month) }
	if days := calendar("2026-05"); len(days) != 1 || days[0].ID != d.ID || len(calendar("2026-04")) != 0 {
		t.Fatal(days)
	}
	if _, err := db.Exec(`CREATE TEMP TRIGGER fail_event BEFORE INSERT ON kb_edit_events BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	d = editDocument(t, db, d, "保存不应被阻断", false)
	if !readStats[knowledgeTrend](t, h, "trend&days=1").Incomplete || mustRun(t, db, document, d.ID).Body != d.Body {
		t.Fatal("事件写入失败未标记缺口或误阻断正文")
	}
	mustRun(t, db, deleteNode, change{d.ID, d.Revision})
	got = readTrend()
	if got.Days[0].Created != 0 || *got.Days[1].Edited != 0 || len(calendar("2026-05")) != 0 {
		t.Fatal("已删除文档仍在统计中", got)
	}
}

func TestStatsMigrationAndBackup(t *testing.T) {
	old, err := storage.OpenKnowledgeStage(filepath.Join(t.TempDir(), "v12.db"), 12)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if _, err = old.Exec(`INSERT INTO kb_books VALUES('a','原库','','book-open','#123456',1,1,1,1,1,NULL);
 INSERT INTO kb_nodes(id,book_id,kind,title,sort_order,revision,created_at,updated_at) VALUES('b','a','document','原文',1,7,1,10);
 INSERT INTO kb_documents VALUES('b','原文');`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = storage.UpgradeKnowledgeStage(old); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err = old.QueryRow("SELECT count(*) FROM kb_edit_events").Scan(&n); err != nil || n != 0 {
		t.Fatal("不可从旧文档推算编辑次数", err, n)
	}
	if got := mustRun(t, old, books, false); len(got) != 1 || got[0].Archived {
		t.Fatal(got)
	}
	db, assets, doc, _, _ := backupFixture(t)
	enabled := true
	book := mustRun(t, db, archiveBook, archiveInput{change{doc.BookID, 1}, &enabled})
	h := statsHandler(t, db)
	before := readStats[knowledgeTotals](t, h, "overview")
	if len(readStats[statsPage](t, h, "attachments").Items) != 0 {
		t.Fatal("有引用的附件被误报")
	}
	m, err := createBackup(t.Context(), db, assets, "manual", "统计归档")
	if err != nil {
		t.Fatal(err)
	}
	stage, err := prepareBackup(filepath.Join(backupDir(assets), m.ID), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stage.close()
	enabled = false
	mustRun(t, db, archiveBook, archiveInput{change{book.ID, book.Revision}, &enabled})
	editDocument(t, db, doc, "覆盖", false)
	for range 2 {
		_, err = execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return nil, applySnapshot(tx, stage.db, stage.schema) })
		if err != nil {
			t.Fatal(err)
		}
		var ok bool
		if err = db.QueryRow(`SELECT (SELECT count(*) FROM kb_edit_events)=1 AND (SELECT count(*) FROM kb_book_archives)=1 AND NOT EXISTS(SELECT 1 FROM kb_body_metrics)`).Scan(&ok); err != nil || !ok {
			t.Fatal("历史事件、归档或缓存恢复不符", err)
		}
		if after := readStats[knowledgeTotals](t, h, "overview"); after != before {
			t.Fatal(before, after)
		}
	}
}
