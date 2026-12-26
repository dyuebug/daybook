package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func integrityRequest(t *testing.T, db *sql.DB, dir string) integrityReport {
	t.Helper()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeKnowledge(db, dir, true, w, r) })
	res := testutil.Request(t, h, "/api/knowledge/integrity?checksum=1", "", 200)
	var p integrityReport
	if err := json.Unmarshal(res.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Body.String(), "秘密") || strings.Contains(res.Body.String(), dir) {
		t.Fatal("报告泄露敏感内容")
	}
	return p
}

func integrityExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrityReadOnly(t *testing.T) {
	db := testutil.Open(t)
	dir := t.TempDir()
	h := portableHandler(db, dir)
	testutil.Request(t, h, "/api/knowledge/integrity", "", 403)
	a := portableUpload(t, h, "秘密.txt", "abc")
	b := mustRun(t, db, saveBook, bookInput{Name: "秘密"})
	parent := mustRun(t, db, createFolder, createInput{b.ID, "", "目录"})
	doc := mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{b.ID, parent.ID, "资料"}, Body: "[" + a.Name + "](" + a.Path + ")"})
	source := mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{b.ID, "", "文档"}, Body: "[[资料]]\n[[id:" + doc.ID + "|参考]]\n" + a.Path + "\n" + a.Path})
	changed := "秘密\n" + doc.Body
	doc = mustRun(t, db, saveDocument, saveDocumentInput{renameInput: renameInput{change{doc.ID, doc.Revision}, "改名"}, Body: &changed})
	assertClean := func() {
		p := integrityRequest(t, db, dir)
		if p.Errors != 0 || p.Warnings != 0 || p.Documents != 2 || p.Nodes != 3 || p.Files != 1 || !p.Checksum || !p.FTSAvailable {
			t.Fatalf("正常库误报 %+v", p)
		}
	}
	assertClean()
	sourceDeleted := mustRun(t, db, deleteNode, change{source.ID, source.Revision})
	first := mustRun(t, db, deleteNode, change{doc.ID, doc.Revision})
	last := mustRun(t, db, deleteNode, change{parent.ID, parent.Revision})
	assertClean()
	mustRun(t, db, restoreNode, change{parent.ID, last.Revision})
	assertClean()
	mustRun(t, db, restoreNode, change{doc.ID, first.Revision})
	mustRun(t, db, restoreNode, change{source.ID, sourceDeleted.Revision})
	assertClean()
}

func TestIntegrityDamaged(t *testing.T) {
	db := testutil.Open(t)
	dir := t.TempDir()
	h := portableHandler(db, dir)
	a := portableUpload(t, h, "秘密.txt", "abc")
	missing := portableUpload(t, h, "标记.txt", "xxx")
	b := mustRun(t, db, saveBook, bookInput{Name: "秘密"})
	f := mustRun(t, db, createFolder, createInput{b.ID, "", "循环"})
	child := mustRun(t, db, createFolder, createInput{b.ID, f.ID, "子级"})
	doc := mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{b.ID, "", "文档"}, Body: "秘密"})
	body := "[[id:missing|秘密]]\n" + a.Path
	mustRun(t, db, saveDocument, saveDocumentInput{renameInput: renameInput{change{doc.ID, doc.Revision}, "文档"}, Body: &body})
	trash := mustRun(t, db, createFolder, createInput{b.ID, "", "回收站"})
	mustRun(t, db, deleteNode, change{trash.ID, trash.Revision})
	// 故障仅注入测试库，检查前开启 query_only，断言挂起队列未被消费。
	integrityExec(t, db, "UPDATE kb_nodes SET parent_id=? WHERE id=?", child.ID, f.ID)
	integrityExec(t, db, `PRAGMA foreign_keys=OFF;
 INSERT INTO kb_document_tags SELECT node_id,'missing',1 FROM kb_documents;
 DELETE FROM kb_versions;
 DELETE FROM kb_recycle_paths;
 DELETE FROM kb_document_attachments;
 UPDATE kb_document_links SET byte_offset=2;
 DELETE FROM kb_document_fts;
 UPDATE kb_nodes SET parent_id='no-parent' WHERE kind='document';
 INSERT INTO kb_nodes(id,book_id,kind,title,sort_order,revision,created_at,updated_at)
 SELECT 'no-body',id,'document','正文缺失',1,1,1,1 FROM kb_books;
 INSERT INTO kb_documents VALUES('orphan','');
 PRAGMA foreign_keys=ON;PRAGMA query_only=ON;`)
	if err := os.WriteFile(filepath.Join(dir, filepath.Base(a.Path)), []byte("xyz"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, filepath.Base(missing.Path))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "秘密.txt"), []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	p := integrityRequest(t, db, dir)
	found := map[string]bool{}
	for _, i := range p.Items {
		found[i.Code] = true
	}
	for _, code := range strings.Fields("cycle invalid_parent document_mismatch invalid_tag foreign_key history_missing recycle_mismatch attachment_mismatch link_mismatch broken_link fts_mismatch pending_search checksum missing_file orphan_file") {
		if !found[code] {
			t.Errorf("缺少故障 %s %+v", code, p)
		}
	}
	var dirty int
	if err := db.QueryRow("SELECT count(*) FROM kb_search_rows WHERE dirty=1").Scan(&dirty); err != nil || dirty != 1 {
		t.Fatal(err, dirty)
	}
	if _, err := os.Stat(filepath.Join(dir, "秘密.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrityWAL(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(filepath.Join(t.TempDir(), "资料 # 100%.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ro, err := integrityReader(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if _, err = ro.Exec("UPDATE kb_scope SET instance_id='bad'"); err == nil {
		t.Fatal("只读连接接受了写入")
	}
	tx, err := ro.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	count := func() int {
		var n int
		if err := tx.QueryRow("SELECT count(*) FROM kb_books").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count() != 0 {
		t.Fatal("测试初始状态异常")
	}
	mustRun(t, db, saveBook, bookInput{Name: "并发写入"})
	if count() != 0 {
		t.Fatal("检查没有稳定快照")
	}
	var ok bool
	if err = tx.QueryRow("SELECT instance_id<>'bad' FROM kb_scope WHERE id=1").Scan(&ok); err != nil || !ok {
		t.Fatal(err, ok)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = checkIntegrity(cancelled, db, t.TempDir(), false); err == nil {
		t.Fatal("请求取消后仍执行完整检查")
	}
}

func TestIntegrityLimitAndPending(t *testing.T) {
	db := testutil.Open(t)
	dir := t.TempDir()
	b := mustRun(t, db, saveBook, bookInput{Name: "标题"})
	d := mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{b.ID, "", "重复"}, Body: "[[未绑定]]"})
	integrityExec(t, db, "INSERT INTO kb_link_pending VALUES(?)", d.ID)
	integrityExec(t, db, "DROP TABLE kb_document_fts")
	integrityExec(t, db, `PRAGMA foreign_keys=OFF;
 WITH RECURSIVE series(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM series WHERE i<130)
 INSERT INTO kb_document_tags SELECT 'missing'||i,'missing',1 FROM series;
 PRAGMA foreign_keys=ON;`)
	p := integrityRequest(t, db, dir)
	if !p.Truncated || len(p.Items) != integrityLimit || p.Errors != 130 || p.PendingLinks != 1 || p.FTSAvailable || p.Warnings != 2 {
		t.Fatalf("报告截断或待同步状态错误 %d %d %d", len(p.Items), p.Errors, p.Warnings)
	}
}

func TestIntegrityScale(t *testing.T) {
	if !*runQueryScale {
		t.Skip("显式传入 -args -kb-query-scale 执行规模回归")
	}
	for _, size := range []int{100, 1000, 5000, 10000} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			db := testutil.Open(t)
			seedQueryScale(t, db, size)
			dir := t.TempDir()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			p, err := checkIntegrity(t.Context(), db, dir, false)
			elapsed := time.Since(start)
			runtime.ReadMemStats(&after)
			t.Logf("检查耗时 %v, Go 累计分配 %.2f MiB", elapsed, float64(after.TotalAlloc-before.TotalAlloc)/(1<<20))
			if err != nil || p.Errors != 0 || p.Warnings != 0 || p.Documents != size || p.Nodes != size+size/100 {
				t.Fatalf("检查异常 %v, %d 错误, %d 警告, %v", err, p.Errors, p.Warnings, p.Items[:min(2, len(p.Items))])
			}
		})
	}
}

func TestIntegrityReferenceOwners(t *testing.T) {
	db := testutil.Open(t)
	dir := t.TempDir()
	a := portableUpload(t, portableHandler(db, dir), "资料.txt", "abc")
	body := "第一行\n[资料](" + a.Path + ")\n" + a.Path
	b := mustRun(t, db, saveBook, bookInput{Name: "资料"})
	doc := linkDoc(t, db, b.ID, "", "资料", body)
	editDocument(t, db, doc, "更新", false)
	mustRun(t, db, saveNote, noteInput{Body: body})
	mustRun(t, db, saveTemplate, templateInput{Name: "资料", Category: "知识", Body: &body})
	if p := integrityRequest(t, db, dir); p.Errors != 0 || p.Warnings != 0 {
		t.Fatalf("多类附件引用误报 %+v", p)
	}
	integrityExec(t, db, `UPDATE kb_note_attachments SET lines='[1]';
 DELETE FROM kb_template_attachments;
 DELETE FROM kb_version_attachments;`)
	p := integrityRequest(t, db, dir)
	owners := map[string]bool{}
	for _, issue := range p.Items {
		if issue.Code == "attachment_mismatch" {
			owners[issue.Kind] = true
		}
	}
	if p.Errors != 3 || !owners["version"] || !owners["note"] || !owners["template"] {
		t.Fatalf("没有识别异常引用的来源 %+v", p)
	}
}

func TestIntegrityLongCycle(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "父链"})
	integrityExec(t, db, `WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<1000)
 INSERT INTO kb_nodes(id,book_id,parent_id,kind,title,sort_order,revision,created_at,updated_at)
 SELECT 'n'||i,?,'n'||(i%1000+1),'folder','目录'||i,i,1,1,1 FROM seq`, b.ID)
	if p := integrityRequest(t, db, t.TempDir()); p.Errors != 1 || p.Items[0].Code != "cycle" {
		t.Fatalf("环被重复报告或误报为超深目录 %+v", p)
	}
}
