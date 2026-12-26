package knowledge

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
	"daybook/backend/internal/webapi"
)

func TestImageTransferAndPortableExport(t *testing.T) {
	db := testutil.Open(t)
	dir := t.TempDir()
	handler := webapi.Guard(db, true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ServeHTTP(db, dir, w, r)
	}))
	var imageData, request bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 9, 8))); err != nil {
		t.Fatal(err)
	}
	form := multipart.NewWriter(&request)
	part, err := form.CreateFormFile("file", "原图.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write(imageData.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err = form.Close(); err != nil {
		t.Fatal(err)
	}
	resp := testutil.Request(t, handler, "/api/knowledge/attachments/upload", request.String(), 200, "Content-Type", form.FormDataContentType())
	var a attachment
	if err = json.Unmarshal(resp.Body.Bytes(), &a); err != nil || a.Mime != "image/png" || a.Width != 9 || a.Height != 8 || !safeFile(a) {
		t.Fatalf("图片响应不符 %v %v", a, err)
	}
	resp = testutil.Request(t, handler, "/api/knowledge/attachments/file?id="+a.ID, "", 200)
	if !bytes.Equal(resp.Body.Bytes(), imageData.Bytes()) || resp.Header().Get("Content-Type") != "image/png" {
		t.Fatal("未返回原始图片")
	}
	b := mustRun(t, db, saveBook, bookInput{Name: "资料"})
	md := strings.Repeat("![原图]("+a.Path+")\n", 2)
	doc := mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{BookID: b.ID, Title: "旅行"}, Body: md})
	endpoint := "/api/knowledge/documents/export?id=" + doc.ID
	resp = testutil.Request(t, handler, endpoint, "", 200)
	z, err := zip.NewReader(bytes.NewReader(resp.Body.Bytes()), int64(resp.Body.Len()))
	if err != nil || len(z.File) != 2 {
		t.Fatalf("导出的压缩包应包含文档和一份原图，%v", err)
	}
	for path, expect := range map[string][]byte{"document.md": []byte(md), a.Path: imageData.Bytes()} {
		f, err := z.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(f)
		f.Close()
		if err != nil || !bytes.Equal(got, expect) {
			t.Fatalf("导出内容不符 %s %v", path, err)
		}
	}
	// 同长度损坏也不能导出看似成功的备份。
	if err := os.WriteFile(filepath.Join(dir, a.ID+"."+a.Ext), make([]byte, a.Size), 0600); err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, handler, endpoint, "", 500)
	if err := os.Remove(filepath.Join(dir, a.ID+"."+a.Ext)); err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, handler, endpoint, "", 500)
	testutil.Request(t, handler, "/api/knowledge/attachments/file?id="+a.ID, "", 404)
}

func TestKnowledgeFileTransfer(t *testing.T) {
	dir := t.TempDir()
	db := testutil.Open(t)
	auth := "Bearer " + storage.Pref(db, "pair")
	handler := webapi.Guard(db, false, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ServeHTTP(db, dir, w, r)
	}))
	b := mustRun(t, db, saveBook, bookInput{Name: "资料"})
	doc := mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{BookID: b.ID, Title: "记录"}})
	const original = "财务记录.md"
	const content = "# 记录\n正文原样保存"
	upload := func(name string, want int, scenario string) string {
		t.Helper()
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		instance := doc.InstanceID
		if scenario == "wrongInstance" {
			instance = "other"
		}
		for k, v := range map[string]string{"documentId": doc.ID, "instanceId": instance, "userId": doc.UserID} {
			if err := m.WriteField(k, v); err != nil {
				t.Fatal(err)
			}
		}
		p, err := m.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = p.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
		if scenario == "duplicate" {
			if _, err := m.CreateFormFile("file", name); err != nil {
				t.Fatal(err)
			}
		}
		if err = m.Close(); err != nil {
			t.Fatal(err)
		}
		var payload io.Reader = &body
		if scenario == "stream" {
			// 不声明 Content-Length，逐块写入超过限制的文件，避免测试本身持有整个附件。
			parts := bytes.SplitN(body.Bytes(), []byte(content), 2)
			chunks := []io.Reader{bytes.NewReader(parts[0])}
			chunk := strings.Repeat("x", 1<<20)
			for i := 0; i < maxFileSize; i += len(chunk) {
				chunks = append(chunks, strings.NewReader(chunk))
			}
			payload = io.MultiReader(append(chunks, strings.NewReader("!"), bytes.NewReader(parts[1]))...)
		}
		r := httptest.NewRequest("POST", "/api/knowledge/attachments/upload", payload)
		if scenario == "large" {
			r.ContentLength = maxFileSize + 1<<20
		}
		r.Header.Set("Content-Type", m.FormDataContentType())
		r.Header.Set("X-Daybook", "1")
		r.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("上传错误 %d，期望 %d，%s", w.Code, want, w.Body)
		}
		if want != 200 {
			return ""
		}
		var got struct{ ID, Name, Path, Mime string }
		if err = json.Unmarshal(w.Body.Bytes(), &got); err != nil || !assetPattern.MatchString(got.Path) ||
			got.Name != original || got.Path != "assets/"+got.ID+".md" || got.Mime != "text/markdown" {
			t.Fatalf("附件信息 %v %v", got, err)
		}
		file, err := os.ReadFile(filepath.Join(dir, got.ID+".md"))
		if err != nil || string(file) != content {
			t.Fatalf("附件内容错误 %v", err)
		}
		return got.ID
	}
	id := upload(original, 200, "")
	if id == upload(original, 200, "") {
		t.Fatal("同名附件必须独立")
	}
	upload(original, 409, "wrongInstance")
	upload(original, 413, "large")
	upload(original, 413, "stream")
	upload(original, 400, "duplicate")
	upload("图片.png", 400, "")
	if _, err := db.Exec("CREATE TEMP TRIGGER fail_insert BEFORE INSERT ON kb_attachments BEGIN SELECT RAISE(ABORT,'fail_insert'); END"); err != nil {
		t.Fatal(err)
	}
	upload(original, 500, "")
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatal("失败请求遗留文件", files, err)
	}
	endpoint := "/api/knowledge/attachments/file?id=" + id
	testutil.Request(t, handler, endpoint, "", 401)
	testutil.Request(t, handler, endpoint, "", 403, "X-Daybook", "", "Authorization", auth)
	testutil.Request(t, handler, "/api/knowledge/attachments/file?id=../daybook.db", "", 404, "Authorization", auth)
	w := testutil.Request(t, handler, endpoint, "", 200, "Authorization", auth)
	part := testutil.Request(t, handler, endpoint, "", 206, "Authorization", auth, "Range", "bytes=0-1")
	if part.Body.String() != content[:2] {
		t.Fatal("范围请求返回错误内容")
	}
	kind, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
	if err != nil || kind != "attachment" || params["filename"] != original || w.Header().Get("Content-Type") != "text/markdown" ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cache-Control") != "private, no-store" || w.Body.String() != content {
		t.Fatalf("附件下载错误 %v %v", w.Header(), err)
	}
	if _, err := db.Exec("UPDATE kb_attachments SET deleted_at=1 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, handler, endpoint, "", 404, "Authorization", auth)
}
