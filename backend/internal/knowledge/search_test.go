package knowledge

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
	"daybook/backend/internal/webapi"
)

func TestKnowledgeSearchHTTP(t *testing.T) {
	db := testutil.Open(t)
	dir := t.TempDir()
	auth := "Bearer " + storage.Pref(db, "pair")
	handler := webapi.Guard(db, false, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ServeHTTP(db, dir, w, r)
	}))
	send := func(method, path, body, token string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/knowledge/"+path, strings.NewReader(body))
		r.Header.Set("X-Daybook", "1")
		r.Header.Set("Authorization", token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want || !json.Valid(w.Body.Bytes()) {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	for _, path := range []string{"home", "personal?id=d", "search?q=Go", "tags"} {
		send("GET", path, "", "", 401)
	}
	send("POST", "search/rebuild", "{}", "", 401)
	send("POST", "search/rebuild", "{}", auth, 200)
	for _, params := range []string{"scope=bad", "sort=bad", "offset=-1", "from=4&to=4", "q=%00", "q=" + strings.Repeat("a", 201)} {
		send("GET", "search?"+params, "", auth, 400)
	}
	send("POST", "tags/save", `{"name":"测试","color":"invalid"}`, auth, 400)
	send("POST", "tags/save", `{"name":"Go"}`, auth, 200)
	if !strings.Contains(send("POST", "tags/save", `{"name":" go "}`, auth, 409), "TAG_EXISTS") {
		t.Fatal("同名标签应返回明确错误码")
	}
	send("GET", "search?q=go", "", auth, 200)
}

func findPage(t *testing.T, db *sql.DB, q string, options ...string) searchPage {
	t.Helper()
	params := url.Values{"q": {q}}
	for i := 0; i < len(options); i += 2 {
		params.Set(options[i], options[i+1])
	}
	return mustRun(t, db, search, params)
}

func TestKnowledgeSearchTerms(t *testing.T) {
	db := testutil.Open(t)
	d := makeDocument(t, db)
	body := strings.Repeat("开头", 180) + "个人知识库 Go JS ReadMe.md foo_bar() Go语言 Mixed中文 v1.2 %_ x\"y C++ OR Linux <script> 末尾"
	d = editDocument(t, db, d, body, false)
	var ver string
	if err := db.QueryRow("SELECT sqlite_version()").Scan(&ver); err != nil {
		t.Fatal(err)
	}
	t.Log("SQLite", ver)
	for _, q := range []string{"个人知识库", "知识", "知", "Go", "js", "readme.md", "README.MD", "foo_bar()", "go语言", "mixed中文", "v1.2", "%_", "x\"y", "C++", "OR", "Linux", "<script>"} {
		p := findPage(t, db, q)
		expected := "trigram"
		if len([]rune(q)) < 3 {
			expected = "literal"
		}
		if p.Engine != expected || len(p.Items) != 1 || p.Items[0].ID != d.ID || !strings.Contains(strings.ToLower(p.Items[0].Summary), strings.ToLower(q)) || len([]rune(p.Items[0].Summary)) > 260 {
			t.Fatalf("q=%s %+v", q, p)
		}
		t.Logf("%s %s %d", q, p.Engine, len(p.Items))
	}
	for _, q := range []string{"x OR linux", "%知", "foo*", "' OR 1=1", "NEAR(body)", "foo bar"} {
		if len(findPage(t, db, q).Items) != 0 {
			t.Fatal("非字面匹配", q)
		}
	}
	if len(findPage(t, db, "Linux", "scope", "title").Items) != 0 || len(findPage(t, db, "初稿", "scope", "body").Items) != 0 {
		t.Fatal("搜索范围错误")
	}
	oldRev := d.Revision
	d = editDocument(t, db, d, "全新版本", true)
	if len(findPage(t, db, "Linux").Items) != 0 || len(findPage(t, db, "全新版本").Items) != 1 {
		t.Fatal("编辑未同步")
	}
	d = mustRun(t, db, restoreVersion, restoreVersionInput{change: change{d.ID, d.Revision}, Version: oldRev})
	if len(findPage(t, db, "Linux").Items) != 1 {
		t.Fatal("恢复历史失败")
	}
	n := mustRun(t, db, rename, renameInput{change{d.ID, d.Revision}, "新名称ABC"})
	if len(findPage(t, db, "新名称", "scope", "title").Items) != 1 {
		t.Fatal("标题未同步")
	}
	deleted := mustRun(t, db, deleteNode, change{n.ID, n.Revision})
	if len(findPage(t, db, "Linux").Items) != 0 {
		t.Fatal("已删除文档仍可见")
	}
	mustRun(t, db, restoreNode, change{n.ID, deleted.Revision})
	if len(findPage(t, db, "Linux").Items) != 1 {
		t.Fatal("恢复后不可见")
	}
}

func TestKnowledgeSearchRebuildAndFallback(t *testing.T) {
	db := testutil.Open(t)
	d := makeDocument(t, db)
	exec := func(stmt string, args ...any) {
		t.Helper()
		if _, err := db.Exec(stmt, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("DROP TABLE kb_document_fts")
	d = editDocument(t, db, d, "无索引也能保存", true)
	if p := findPage(t, db, "无索引"); p.Engine != "fallback" || len(p.Items) != 1 {
		t.Fatal(p)
	}
	if !mustRun(t, db, storage.SyncKnowledgeSearch, true) {
		t.Fatal("重建失败")
	}
	if p := findPage(t, db, "无索引"); p.Engine != "trigram" || len(p.Items) != 1 {
		t.Fatal(p)
	}
	exec("UPDATE kb_documents SET body=? WHERE node_id=?", "导入测试", d.ID)
	if p := findPage(t, db, "导入测试"); p.Engine != "trigram" || len(p.Items) != 1 {
		t.Fatal(p)
	}
	exec("DELETE FROM kb_document_fts")
	if len(findPage(t, db, "导入测试").Items) != 0 {
		t.Fatal("测试应先模拟索引缺项")
	}
	if !mustRun(t, db, storage.SyncKnowledgeSearch, true) || len(findPage(t, db, "导入测试").Items) != 1 {
		t.Fatal("修复失败")
	}
	exec("DROP TABLE kb_document_fts")
	exec("CREATE TABLE kb_document_fts(broken TEXT)")
	editDocument(t, db, d, "异常索引也能保存", false)
	if p := findPage(t, db, "异常索引"); p.Engine != "fallback" || len(p.Items) != 1 {
		t.Fatal(p)
	}
	if !mustRun(t, db, storage.SyncKnowledgeSearch, true) {
		t.Fatal("损坏表重建失败")
	}
}

func TestKnowledgeTagSearch(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "开发资料库"})
	folder := mustRun(t, db, createFolder, createInput{BookID: b.ID, Title: "研发"})
	child := mustRun(t, db, createFolder, createInput{BookID: b.ID, ParentID: folder.ID, Title: "服务"})
	d := mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{b.ID, child.ID, "正文A"}, Body: "一二三"})
	other := makeDocument(t, db)
	a := mustRun(t, db, saveTag, tagInput{Name: "  GoLang  ", Color: "#123456"})
	c := mustRun(t, db, saveTag, tagInput{Name: "编程语言"})
	if a.Name != "GoLang" || len(findPage(t, db, b.Name).Items) != 2 {
		t.Fatal("库名或标签名异常")
	}
	_, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return saveTag(tx, tagInput{Name: "golang"}) })
	if err != errTagExists {
		t.Fatal(err)
	}
	active := true
	for _, pair := range [][2]string{{d.ID, a.ID}, {d.ID, c.ID}, {other.ID, a.ID}} {
		mustRun(t, db, setTag, tagLink{pair[0], pair[1], &active})
	}
	if p := findPage(t, db, "", "tags", a.ID+","+c.ID); len(p.Items) != 1 || p.Items[0].Path != "研发 / 服务" || !strings.Contains(string(p.Items[0].Tags), "#123456") {
		t.Fatal(p)
	}
	if p := findPage(t, db, "golang", "bookId", b.ID); len(p.Items) != 1 || p.Items[0].ID != d.ID {
		t.Fatal(p)
	}
	if p := findPage(t, db, "编程语言"); len(p.Items) != 2 {
		t.Fatal(p)
	}
	if p := findPage(t, db, "一二三", "to", strconv.FormatInt(d.UpdatedAt, 10)); len(p.Items) != 0 {
		t.Fatal(p)
	}
	mustRun(t, db, saveTag, tagInput{ID: c.ID, Name: "标签重命名", Color: "#654321"})
	if len(findPage(t, db, "编程语言").Items) != 0 {
		t.Fatal("存在旧标签")
	}
	mustRun(t, db, removeTag(true), tagAction{a.ID, c.ID})
	labels := mustRun(t, db, func(tx *sql.Tx, id string) ([]tag, error) { return tags(tx, "重命", id) }, d.ID)
	if len(labels) != 1 || labels[0].Count != 2 || !labels[0].Assigned || labels[0].Color != "#654321" {
		t.Fatal(labels)
	}
	active = false
	mustRun(t, db, setTag, tagLink{d.ID, c.ID, &active})
	if p := findPage(t, db, "", "tags", c.ID); len(p.Items) != 1 || p.Items[0].ID != other.ID {
		t.Fatal(p)
	}
	mustRun(t, db, removeTag(false), tagAction{ID: c.ID})
	if p := findPage(t, db, ""); len(p.Items) != 2 || string(p.Items[0].Tags) != "[]" {
		t.Fatal(p)
	}
}

func TestKnowledgeSearchVolume(t *testing.T) {
	if testing.Short() {
		t.Skip("批量性能测试")
	}
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "批量测试"})
	start := time.Now()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	const total = 5000
	for i := 1; i <= total; i++ {
		id := strconv.Itoa(i)
		title := "资料" + id
		if i == 1 {
			title = "索引测试"
		}
		if _, err = tx.Exec("INSERT INTO kb_nodes VALUES(?,?,NULL,'document',?,?,1,1,?,NULL,NULL)", id, b.ID, title, i, i); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec("INSERT INTO kb_documents VALUES(?,?)", id, fmt.Sprintf("索引测试 Go %04d %s", i, strings.Repeat("知识库测试文本示例", 20))); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := storage.SyncKnowledgeSearch(tx, true); err != nil || !ok {
		t.Fatal("批量重建失败", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	t.Logf("导入并重建 %d 篇 %v", total, time.Since(start))
	for _, q := range []string{"索引测试", "资料", "知", "Go", "Go 4999"} {
		start = time.Now()
		p := findPage(t, db, q, "sort", "recent")
		elapsed := time.Since(start)
		data, _ := json.Marshal(p)
		t.Logf("q=%q %s 返回 %d 条 %d bytes %v", q, p.Engine, len(p.Items), len(data), elapsed)
		if strings.Contains(string(data), "\"body\":") {
			t.Fatal("泄漏正文")
		}
		if q == "Go 4999" {
			if len(p.Items) != 1 || p.Items[0].ID != "4999" {
				t.Fatal("唯一命中错误")
			}
			continue
		}
		if !p.More || len(p.Items) != 20 || p.Items[0].ID != "5000" {
			t.Fatal("首屏错误")
		}
	}
	if p := findPage(t, db, "索引测试"); p.Items[0].ID != "1" {
		t.Fatal("相关度应优先标题")
	}
	for _, offset := range []int{20, 4980, 5000} {
		p := findPage(t, db, "索引测试", "sort", "recent", "offset", strconv.Itoa(offset))
		if p.More != (offset == 20) || len(p.Items) != min(20, total-offset) || len(p.Items) > 0 && p.Items[0].ID != strconv.Itoa(total-offset) {
			t.Fatal("翻页错误", offset)
		}
	}
}
