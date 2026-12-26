package knowledge

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

type importFixture struct{ name, content string }

func importZip(t *testing.T, entries ...importFixture) []importFixture {
	t.Helper()
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	for _, entry := range entries {
		w, err := z.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(entry.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return []importFixture{{"知识库.zip", data.String()}}
}

func runImportTest(t *testing.T, db *sql.DB, dir string, files []importFixture, opt importOptions, token, confirm string, status int) importPlan {
	t.Helper()
	name := "preview"
	if token != "" {
		name = "apply"
	}
	var data bytes.Buffer
	writer := multipart.NewWriter(&data)
	for _, file := range files {
		w, err := writer.CreateFormFile("file", file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(file.content)); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range map[string]string{"token": token, "confirm": confirm, "strategy": opt.Strategy, "bookId": opt.BookID, "parentId": opt.ParentID} {
		if err := writer.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/knowledge/import/"+name, &data)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	res := httptest.NewRecorder()
	importHTTP(db, dir, res, req)
	if res.Code != status {
		t.Fatalf("want %d, got %d %s", status, res.Code, res.Body.String())
	}
	var p importPlan
	if status == 200 {
		if err := json.Unmarshal(res.Body.Bytes(), &p); err != nil || p.Token == "" {
			t.Fatal("invalid plan", p, err)
		}
	}
	return p
}

func TestImportConflicts(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	b := mustRun(t, db, saveBook, bookInput{Name: "学习"})
	folder := mustRun(t, db, createFolder, createInput{BookID: b.ID, Title: "资料"})
	old := linkDoc(t, db, b.ID, folder.ID, "示例", "初稿")
	files := []importFixture{{"示例.md", "\ufeff# 新稿\n\n|代码|\n|---|\n|123|"}}
	preview := func(strategy string) importPlan {
		return runImportTest(t, db, dir, files, importOptions{b.ID, folder.ID, strategy}, "", "", 200)
	}
	for k, want := range map[string]string{"rename": "示例 (2)", "copy": "示例（副本）", "skip": "示例", "overwrite": "示例"} {
		plan := preview(k)
		if plan.Conflicts != 1 || plan.Items[0].Title != want || plan.Items[0].Action != k {
			t.Fatal(k, plan)
		}
	}
	opt := importOptions{b.ID, folder.ID, "overwrite"}
	p := preview("overwrite")
	runImportTest(t, db, dir, files, opt, p.Token, "IMPORT", 400)
	updated := editDocument(t, db, old, "第二稿", false)
	runImportTest(t, db, dir, files, opt, p.Token, "OVERWRITE", 409)
	p = preview("overwrite")
	runImportTest(t, db, dir, files, opt, p.Token, "OVERWRITE", 200)
	if d := mustRun(t, db, document, old.ID); d.Body != strings.TrimPrefix(files[0].content, "\ufeff") || d.Revision != updated.Revision+1 {
		t.Fatal(d)
	}
	var kept string
	if err := db.QueryRow("SELECT body FROM kb_versions WHERE node_id=? AND revision=?", old.ID, updated.Revision).Scan(&kept); err != nil || kept != "第二稿" {
		t.Fatal("未保留覆盖前版本", kept, err)
	}
	p = preview("skip")
	if skipped := runImportTest(t, db, dir, files, importOptions{b.ID, folder.ID, "skip"}, p.Token, "IMPORT", 200); skipped.Skipped != 1 {
		t.Fatal(skipped)
	}
	files = []importFixture{{"记录.txt", "第一份"}, {"记录.txt", "另一份"}}
	p = preview("rename")
	saved := runImportTest(t, db, dir, files, importOptions{b.ID, folder.ID, "rename"}, p.Token, "IMPORT", 200)
	for i, row := range saved.Items {
		d := mustRun(t, db, document, row.Target)
		if d.Body != files[i].content || d.ParentID != folder.ID {
			t.Fatal(d)
		}
	}
}

func TestImportAmbiguousOverwrite(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	b := mustRun(t, db, saveBook, bookInput{Name: "目标"})
	for _, title := range []string{"Go", "GO", "go"} {
		linkDoc(t, db, b.ID, "", title, "原文")
	}
	files := []importFixture{{"Go.md", "新稿"}}
	p := runImportTest(t, db, dir, files, importOptions{BookID: b.ID, Strategy: "overwrite"}, "", "", 200)
	if p.Conflicts != 1 || p.Overwrite != 0 || len(p.Items) != 1 || p.Items[0].Target != "" || p.Items[0].Action != "rename" {
		t.Fatal("同名歧义不应覆盖已有文档", p)
	}
}

func TestImportRoundTrip(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 3, 7))); err != nil {
		t.Fatal(err)
	}
	raw := "\n\n`[示例](乙.md)`\n\nhttps://example.invalid/图片.jpg"
	files := importZip(t, importFixture{"中文/甲.md", "[查看](乙.md#章节) ![图片](../资源/图片.png \"说明\") [附件](../assets/资料.txt)" + raw},
		importFixture{"中文/乙.md", "## 章节\n\n[回链](甲.md)"}, importFixture{"资源/图片.png", imageData.String()}, importFixture{"assets/资料.txt", "附件原文"})
	opt := importOptions{}
	p := runImportTest(t, db, dir, files, opt, "", "", 200)
	if p.Folders != 1 || p.Documents != 2 || p.Attachments != 2 || len(p.Warning) != 0 {
		t.Fatal(p)
	}
	empty, err := os.ReadDir(dir)
	if err != nil || len(empty) != 0 {
		t.Fatal(empty, err)
	}
	saved := runImportTest(t, db, dir, files, opt, p.Token, "IMPORT", 200)
	a, b := saved.Items[2].Target, saved.Items[3].Target
	d := mustRun(t, db, document, a)
	if !strings.Contains(d.Body, "[[id:"+b+"#章节|查看]]") || !strings.HasSuffix(d.Body, raw) {
		t.Fatal(d)
	}
	yes := true
	tag := mustRun(t, db, saveTag, tagInput{Name: "记录"})
	mustRun(t, db, setTag, tagLink{a, tag.ID, &yes})
	mustRun(t, db, setFavorite, favoriteRequest{pinRequest{a, &yes}, "document"})
	mustRun(t, db, setPin, pinRequest{a, &yes})
	linkDoc(t, db, d.BookID, d.ParentID, "乙", "同名")
	bundle := mustRun(t, db, portableBundle, url.Values{"scope": {"all"}, "meta": {"1"}, "personal": {"1"}})
	var data bytes.Buffer
	if err := bundle.write(t.Context(), &data, dir); err != nil {
		t.Fatal(err)
	}
	target, dst := testutil.Open(t), t.TempDir()
	archive := []importFixture{{"中文.zip", data.String()}}
	p = runImportTest(t, target, dst, archive, opt, "", "", 200)
	if p.Documents != 3 || p.Attachments != 2 || p.Folders != 1 {
		t.Fatal(p)
	}
	imported := runImportTest(t, target, dst, archive, opt, p.Token, "IMPORT", 200)
	a2, b2 := imported.Items[2].Target, imported.Items[3].Target
	doc := mustRun(t, target, document, a2)
	if d.CreatedAt != doc.CreatedAt || d.ID == doc.ID || doc.BookID == d.BookID || !strings.HasSuffix(doc.Body, raw) {
		t.Fatal(doc)
	}
	panel := mustRun(t, target, documentLinks, a2)
	if len(panel.Incoming) != 1 || len(panel.Outgoing) != 1 || panel.Outgoing[0].ID != b2 || panel.Outgoing[0].Label != "查看" || panel.Outgoing[0].Section != "章节" {
		t.Fatal(panel)
	}
	var ok bool
	err = target.QueryRow(`SELECT (SELECT count(*) FROM kb_document_attachments WHERE node_id=?1)=2 AND
    EXISTS(SELECT 1 FROM kb_favorites JOIN kb_pins USING(node_id) JOIN kb_document_tags USING(node_id)
    WHERE node_id=?1) AND NOT EXISTS(SELECT 1 FROM pragma_foreign_key_check)`, a2).Scan(&ok)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	for _, name := range assetPattern.FindAllString(doc.Body, -1) {
		actual, err := os.ReadFile(filepath.Join(dst, filepath.Base(name)))
		if err != nil || (!bytes.Equal(actual, imageData.Bytes()) && string(actual) != "附件原文") {
			t.Fatal("附件字节不一致", err)
		}
	}
	if r := findPage(t, target, "附件原文"); len(r.Items) > 0 {
		t.Fatal("附件原文写入正文")
	}
	if r := findPage(t, target, "查看"); len(r.Items) != 1 || r.Items[0].ID != a2 {
		t.Fatal("索引未更新", r)
	}
}

func TestImportSingleAndManyBooks(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	ba := mustRun(t, db, saveBook, bookInput{Name: "同名库"})
	bb := mustRun(t, db, saveBook, bookInput{Name: "同名库"})
	a := linkDoc(t, db, ba.ID, "", "前/言", "正文")
	b := linkDoc(t, db, bb.ID, "", "后记", "[[id:"+a.ID+"|开头]]")
	a = editDocument(t, db, a, "[[id:"+b.ID+"|结尾]]", false)
	target, dst := testutil.Open(t), t.TempDir()
	write := func(q url.Values) []importFixture {
		t.Helper()
		pkg := mustRun(t, db, portableBundle, q)
		var out bytes.Buffer
		if err := pkg.write(t.Context(), &out, dir); err != nil {
			t.Fatal(err)
		}
		return []importFixture{{"源文件.zip", out.String()}}
	}
	single := write(url.Values{"scope": {"single"}, "id": {a.ID}})
	opt := importOptions{}
	p := runImportTest(t, target, dst, single, opt, "", "", 200)
	if p.Documents != 1 || p.Folders != 0 || p.Books != 1 || len(p.Warning) != 1 {
		t.Fatal(p)
	}
	done := runImportTest(t, target, dst, single, opt, p.Token, "IMPORT", 200)
	d := mustRun(t, target, document, done.Items[1].Target)
	if d.Title != a.Title || !strings.HasPrefix(d.Body, "[结尾](") {
		t.Fatal(d)
	}
	all := write(url.Values{"scope": {"all"}})
	opt.BookID = done.BookID
	p = runImportTest(t, target, dst, all, opt, "", "", 200)
	if p.Documents != 2 || p.Folders != 2 || p.Books != 0 || p.Items[0].Title == p.Items[1].Title {
		t.Fatal(p)
	}
	result := runImportTest(t, target, dst, all, opt, p.Token, "IMPORT", 200)
	left, right := result.Items[2].Target, result.Items[3].Target
	links := mustRun(t, target, documentLinks, left)
	if len(links.Outgoing) != 1 || len(links.Incoming) != 1 || links.Outgoing[0].ID != right || links.Incoming[0].ID != right {
		t.Fatal(links)
	}
	pkg := mustRun(t, db, portableBundle, url.Values{"scope": {"all"}})
	pkg.docs[0].body += "内容被修改"
	var corrupt bytes.Buffer
	if err := pkg.write(t.Context(), &corrupt, dir); err != nil {
		t.Fatal(err)
	}
	runImportTest(t, target, dst, []importFixture{{"损坏.zip", corrupt.String()}}, opt, "", "", 400)
}

func TestImportValidationRollback(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	opt := importOptions{}
	for _, entry := range []importFixture{{"../越界.md", "禁止"}, {"C:/越界.md", "禁止"}, {"dir\\test.md", "禁止"}, {"非法.exe", "禁止"}, {"图.png", "不是图片"}, {"manifest.json", "{}"}, {"中文.md", string([]byte{255})}} {
		runImportTest(t, db, dir, importZip(t, entry), opt, "", "", 400)
	}
	runImportTest(t, db, dir, importZip(t, importFixture{"a.md", "a"}, importFixture{"a.md", "b"}), opt, "", "", 400)
	runImportTest(t, db, dir, importZip(t, importFixture{"a.md", strings.Repeat("a", maxBody+1)}), opt, "", "", 413)
	files := importZip(t, importFixture{"资料/甲.md", "[文件](../assets/附件.txt)"}, importFixture{"assets/附件.txt", "文件"})
	p := runImportTest(t, db, dir, files, opt, "", "", 200)
	changed := importZip(t, importFixture{"资料/甲.md", "正文改变"}, importFixture{"assets/附件.txt", "文件"})
	runImportTest(t, db, dir, changed, opt, p.Token, "IMPORT", 409)
	if _, err := db.Exec("CREATE TRIGGER reject_import BEFORE INSERT ON kb_documents BEGIN SELECT RAISE(ABORT,'test'); END"); err != nil {
		t.Fatal(err)
	}
	runImportTest(t, db, dir, files, opt, p.Token, "IMPORT", 500)
	var count int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM kb_books)+(SELECT count(*) FROM kb_nodes)+(SELECT count(*) FROM kb_attachments)").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	list, err := os.ReadDir(dir)
	if err != nil || len(list) > 0 {
		t.Fatal(list, err)
	}
}

func TestImportArchiveLimits(t *testing.T) {
	entries := make([]*zip.File, importItemLimit+1)
	if _, err := importZIPFiles(&zip.Reader{File: entries}); err != errRequestSize {
		t.Fatal("未限制条目数量", err)
	}
	var z zip.Reader
	for i := 0; i <= importExpandedLimit/maxFileSize; i++ {
		z.File = append(z.File, &zip.File{FileHeader: zip.FileHeader{Name: string(rune('a'+i)) + ".pdf", UncompressedSize64: maxFileSize}})
	}
	if _, err := importZIPFiles(&z); err != errRequestSize {
		t.Fatal("未限制解压总量", err)
	}
	special := &zip.File{FileHeader: zip.FileHeader{Name: "link.md"}}
	special.SetMode(os.ModeSymlink | 0600)
	if _, err := importZIPFiles(&zip.Reader{File: []*zip.File{special}}); err == nil {
		t.Fatal("允许符号链接")
	}
	special.SetMode(0600)
	special.Flags = 1
	if _, err := importZIPFiles(&zip.Reader{File: []*zip.File{special}}); err == nil {
		t.Fatal("允许加密 ZIP")
	}
}

func TestImportSourceReferences(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	original := "![缺失](missing.png)\n\n![不下载](https://example.invalid/image.png)\n\n<script>unsafe()</script>\n\n```md\n[参考](assets/a.txt)\n```"
	files := importZip(t, importFixture{"中文.md", "[说明][说明]\n\n[说明]: <assets/含%20空格.txt>\n\n" + original}, importFixture{"assets/含 空格.txt", "附件正文"}, importFixture{"assets/a.txt", "示例中的文件"})
	p := runImportTest(t, db, dir, files, importOptions{}, "", "", 200)
	if len(p.Warning) != 1 || p.Attachments != 1 {
		t.Fatal(p)
	}
	done := runImportTest(t, db, dir, files, importOptions{}, p.Token, "IMPORT", 200)
	d := mustRun(t, db, document, done.Items[1].Target)
	if !strings.HasSuffix(d.Body, original) || len(assetPattern.FindAllString(d.Body, -1)) != 1 {
		t.Fatal(d)
	}
	list, err := os.ReadDir(dir)
	if err != nil || len(list) != 1 {
		t.Fatal("未引用文件应被移除", list, err)
	}
}
