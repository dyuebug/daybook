package knowledge

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
	"daybook/backend/internal/webapi"
)

func portableHandler(db *sql.DB, dir string) http.Handler {
	return webapi.Guard(db, true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ServeHTTP(db, dir, w, r)
	}))
}
func portableUpload(t *testing.T, h http.Handler, name, body string) attachment {
	t.Helper()
	var data bytes.Buffer
	w := multipart.NewWriter(&data)
	f, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(f, body); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	res := testutil.Request(t, h, "/api/knowledge/attachments/upload", data.String(), 200, "Content-Type", w.FormDataContentType())
	var a attachment
	if err = json.Unmarshal(res.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	return a
}
func portableRead(t *testing.T, h http.Handler, q string) (portableManifest, map[string]string) {
	t.Helper()
	res := testutil.Request(t, h, "/api/knowledge/portable?"+q, "", 200)
	z, err := zip.NewReader(bytes.NewReader(res.Body.Bytes()), int64(res.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	seen := map[string]bool{}
	for _, f := range z.File {
		name := strings.ToLower(f.Name)
		if seen[name] || len(name) > 210 || strings.ContainsAny(name, "\\:*?\"<>|") || strings.HasPrefix(name, "/") || strings.Contains(name, "../") {
			t.Fatal("无效或重名路径", name)
		}
		seen[name] = true
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(raw)
	}
	var m portableManifest
	if err := json.Unmarshal([]byte(files["manifest.json"]), &m); err != nil {
		t.Fatal(err)
	}
	if m.Format != portableFormat || m.Version != 1 {
		t.Fatal("清单版本异常", m)
	}
	for _, n := range m.Nodes {
		if n.Kind == "folder" {
			continue
		}
		body, exists := files[n.Path]
		if !exists || portableHash(body) != n.SHA256 || !strings.HasPrefix(body, n.Prefix) {
			t.Fatal("摘要或前缀无效", n.Path)
		}
	}
	return m, files
}

func TestPortableExport(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	h := portableHandler(db, dir)
	a := portableUpload(t, h, "附件.txt", "一")
	a2 := portableUpload(t, h, "附件.txt", "二")
	b := mustRun(t, db, saveBook, bookInput{Name: "中文资料"})
	other := mustRun(t, db, saveBook, bookInput{Name: "其他库"})
	sub := mustRun(t, db, createFolder, createInput{b.ID, "", "项目 / 学习"})
	inside := mustRun(t, db, createFolder, createInput{b.ID, sub.ID, "CON"})
	target := linkDoc(t, db, b.ID, sub.ID, "笔记", "原始正文")
	gone := linkDoc(t, db, b.ID, sub.ID, "已删除", "隐藏")
	mustRun(t, db, deleteNode, change{gone.ID, gone.Revision})
	second := linkDoc(t, db, b.ID, sub.ID, "笔记", "第二篇")
	extra := linkDoc(t, db, other.ID, "", "README", "其他库内容")
	code := "`[附件](" + a.Path + ")`\n\n~~~go\n[附件](" + a.Path + ")\n~~~\n\n|甲|乙|\n|---|---|\n|1|2|"
	body := "[[id:" + target.ID + "#环境|安装说明]] [[id:" + extra.ID + "|跨库]]\n\n[附件](" + a.Path + " \"说明\") [附件](" + a2.Path + ")\n\n" + code
	source := linkDoc(t, db, b.ID, inside.ID, "工作笔记", body)
	tag := mustRun(t, db, saveTag, tagInput{Name: "记录", Color: "#123456"})
	if _, err := db.Exec("INSERT INTO kb_document_tags VALUES(?,?,1)", source.ID, tag.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO kb_favorites(node_id,created_at) VALUES(?,1)", source.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO kb_pins VALUES(?,9)", source.ID); err != nil {
		t.Fatal(err)
	}
	m, files := portableRead(t, h, "scope=all&meta=1&personal=1")
	if len(m.Books) != 2 || len(m.Nodes) != 6 || len(m.Attachments) != 2 || len(m.Links) != 2 || files[a.Path] != "一" || files[a2.Path] != "二" {
		t.Fatalf("导出不完整 %+v", m)
	}
	byID := map[string]portableNode{}
	for _, n := range m.Nodes {
		byID[n.ID] = n
	}
	n := byID[source.ID]
	if n.Path != "中文资料/项目---学习/_CON/工作笔记.md" || len(n.Tags) != 1 || !n.Favorite || n.PinOrder != 9 || n.CreatedAt != source.CreatedAt {
		t.Fatal(n)
	}
	if byID[second.ID].Path == byID[target.ID].Path || byID[extra.ID].Path == "其他库/README.md" {
		t.Fatal("同名错误")
	}
	if !strings.Contains(files[n.Path], "[安装说明](../笔记.md#环境)") || !strings.Contains(files[n.Path], "../../../"+a.Path) || !strings.Contains(files[n.Path], code) {
		t.Fatal(files[n.Path])
	}
	for _, link := range m.Links {
		href, _, _ := strings.Cut(link.Path, "#")
		if path.Join(path.Dir(byID[link.SourceID].Path), href) != byID[link.TargetID].Path {
			t.Fatal(link)
		}
	}
	m, _ = portableRead(t, h, "scope=selected&ids="+extra.ID+","+target.ID)
	if len(m.Books) != 2 || len(m.Nodes) != 3 || len(m.Attachments) != 0 {
		t.Fatal("选择范围错误", m)
	}
	m, _ = portableRead(t, h, "scope=book&bookId="+b.ID)
	if len(m.Books) != 1 || len(m.Nodes) != 5 {
		t.Fatal("整库范围错误", m)
	}
	m, _ = portableRead(t, h, "scope=folder&id="+inside.ID)
	if len(m.Nodes) != 3 || len(m.Books) != 1 {
		t.Fatal("目录范围错误", m)
	}
	m, files = portableRead(t, h, "scope=single&id="+source.ID)
	if len(m.Nodes) != 1 || len(files) != 4 || m.Nodes[0].Favorite || m.Nodes[0].CreatedAt != 0 || len(m.Nodes[0].Tags) != 0 {
		t.Fatal("单篇元数据错误", m)
	}
	raw := testutil.Request(t, h, "/api/knowledge/portable?scope=markdown&meta=1&id="+source.ID, "", 200)
	if !strings.HasPrefix(raw.Body.String(), "# 工作笔记\n\n> 标签 · 记录") || !strings.Contains(raw.Body.String(), code) {
		t.Fatal(raw.Body.String())
	}
	if d := mustRun(t, db, document, source.ID); d.Body != body || d.Revision != source.Revision {
		t.Fatal("导出改变了文档")
	}
	testutil.Request(t, h, "/api/knowledge/portable/tree?bookId="+b.ID, "", 200)
	testutil.Request(t, h, "/api/knowledge/portable?scope=folder&id="+source.ID, "", 400)
	testutil.Request(t, h, "/api/knowledge/portable?scope=markdown&id="+gone.ID, "", 404)
	if err := os.Remove(filepath.Join(dir, filepath.Base(a.Path))); err != nil {
		t.Fatal(err)
	}
	failed := testutil.Request(t, h, "/api/knowledge/portable?scope=all", "", 500)
	if strings.HasPrefix(failed.Body.String(), "PK") {
		t.Fatal("生成了残缺 ZIP")
	}
}

func TestPortableImageIntegrity(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	h := portableHandler(db, dir)
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 3, 7))); err != nil {
		t.Fatal(err)
	}
	a := portableUpload(t, h, "资料图.png", data.String())
	d := makeDocument(t, db)
	markdown := "![图](" + a.Path + " \"说明\")"
	editDocument(t, db, d, markdown, false)
	linkDoc(t, db, d.BookID, "", "另一篇", markdown)
	m, files := portableRead(t, h, "scope=book&bookId="+d.BookID)
	if len(m.Attachments) != 1 || files[a.Path] != data.String() || m.Attachments[0].SHA256 != portableHash(data.String()) {
		t.Fatal("图片丢失或重复")
	}
	for _, n := range m.Nodes {
		if !strings.Contains(files[n.Path], "![图](../"+a.Path+" \"说明\")") {
			t.Fatal("图片路径错误", files[n.Path])
		}
	}
	file := filepath.Join(dir, filepath.Base(a.Path))
	bad := bytes.Clone(data.Bytes())
	bad[len(bad)-1] ^= 1
	if err := os.WriteFile(file, bad, 0600); err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, h, "/api/knowledge/portable?scope=single&id="+d.ID, "", 500)
}

func TestPortableItemBoundary(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	h := portableHandler(db, dir)
	b := mustRun(t, db, saveBook, bookInput{Name: "主库"})
	other := mustRun(t, db, saveBook, bookInput{Name: "其他"})
	linkDoc(t, db, other.ID, "", "其他文档", "乙")
	f := mustRun(t, db, createFolder, createInput{BookID: b.ID, Title: "小目录"})
	d := linkDoc(t, db, b.ID, f.ID, "小文档", "甲")
	// 4998 个节点，另有 README 和清单。其他知识库只影响 all。
	_, err := db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<?1)
 INSERT INTO kb_nodes(id,book_id,kind,title,sort_order,revision,created_at,updated_at)
 SELECT 'dir'||i,?2,'folder','目录'||i,i,1,1,1 FROM seq`, portableItemLimit-4, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	whole := "scope=book&bookId=" + b.ID
	if _, files := portableRead(t, h, whole); len(files) != portableItemLimit {
		t.Fatal("错误拒绝合法边界", len(files))
	}
	testutil.Request(t, h, "/api/knowledge/portable?scope=all", "", 413)
	extra := mustRun(t, db, createFolder, createInput{BookID: b.ID, Title: "多出一项"})
	testutil.Request(t, h, "/api/knowledge/portable?"+whole, "", 413)
	for _, q := range []string{"scope=book&bookId=" + other.ID, "scope=folder&id=" + f.ID, "scope=selected&ids=" + d.ID, "scope=single&id=" + d.ID} {
		if m, _ := portableRead(t, h, q); len(m.Nodes) > 2 || len(m.Nodes) == 0 {
			t.Fatal("局部导出范围错误", q)
		}
	}
	mustRun(t, db, deleteNode, change{extra.ID, extra.Revision})
	mustRun(t, db, bookVisibility(false), change{other.ID, other.Revision})
	testutil.Request(t, h, "/api/knowledge/portable?scope=all", "", 200)
}

func TestPortableCanceledTransfer(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	pkg := bundle{docs: []markdownEntry{{"说明.md", "测试"}}}
	serveBundle(pkg, dir, rec, req, 0)
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 || rec.Body.Len() != 0 {
		t.Fatal("取消后残留文件或返回了残缺内容", files, err)
	}
	reader := importReader{ctx, strings.NewReader("文档")}
	if _, err := reader.ReadAt(make([]byte, 1), 0); err != context.Canceled {
		t.Fatal("取消后仍读入内容", err)
	}
}

func TestPortableLongPathsAndMissing(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	h := portableHandler(db, dir)
	b := mustRun(t, db, saveBook, bookInput{Name: strings.Repeat("书", 190)})
	empty := mustRun(t, db, createFolder, createInput{b.ID, "", "空目录"})
	parent := ""
	for range 10 {
		parent = mustRun(t, db, createFolder, createInput{b.ID, parent, strings.Repeat("学习", 85)}).ID
	}
	linkDoc(t, db, b.ID, parent, strings.Repeat("练习", 80), "内容")
	m, files := portableRead(t, h, "scope=all")
	if len(m.Nodes) != 12 || m.Nodes[11].ParentID != parent {
		t.Fatal("长路径层级丢失")
	}
	if _, ok := files[m.Nodes[0].Path+"/"]; !ok || m.Nodes[0].ID != empty.ID {
		t.Fatal("空目录未导出")
	}
	linkDoc(t, db, b.ID, "", "缺失图片", "![图](assets/"+strings.Repeat("a", 32)+".png)")
	testutil.Request(t, h, "/api/knowledge/portable?scope=all", "", 409)
}
