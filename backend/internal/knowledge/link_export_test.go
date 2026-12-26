package knowledge

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
	"daybook/backend/internal/webapi"
)

func TestLinkedZIPAndHTTP(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	handler := webapi.Guard(db, true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeHTTP(db, dir, w, r) }))
	var data bytes.Buffer
	writer := multipart.NewWriter(&data)
	part, err := writer.CreateFormFile("file", "共享附件.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(part, "附件正文"); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	reply := testutil.Request(t, handler, "/api/knowledge/attachments/upload", data.String(), 200, "Content-Type", writer.FormDataContentType())
	var asset attachment
	if err = json.Unmarshal(reply.Body.Bytes(), &asset); err != nil {
		t.Fatal(err)
	}
	doc := makeDocument(t, db)
	unrelated := linkDoc(t, db, doc.BookID, "", "间接文档", "不会被打包")
	gone := linkDoc(t, db, doc.BookID, "", "回收站", "不要泄露")
	md := "[返回](#标题) [[id:" + doc.ID + "|根文档]] [[id:" + unrelated.ID + "|间接]] [附件](" + asset.Path + ")"
	sameTitle := "../含非法:标题*? /中文"
	dest := linkDoc(t, db, doc.BookID, "", sameTitle, md)
	other := linkDoc(t, db, doc.BookID, "", sameTitle, md)
	mustRun(t, db, deleteNode, change{gone.ID, gone.Revision})
	body := "[[id:" + dest.ID + "#安装 Guide|目标]] [[id:" + other.ID + "|第二篇]] [[id:" + dest.ID + "|重复]] [[id:" + gone.ID + "|已删除]] `[[示例]]`"
	doc = editDocument(t, db, doc, body, false)
	resp := testutil.Request(t, handler, "/api/knowledge/links?id="+doc.ID, "", 200)
	var panel linkPanel
	if err = json.Unmarshal(resp.Body.Bytes(), &panel); err != nil || len(panel.Outgoing) != 4 || !panel.Outgoing[3].Broken || panel.SourceRevision != doc.Revision {
		t.Fatal("链接接口错误", panel, err)
	}
	testutil.Request(t, handler, "/api/knowledge/links?id="+gone.ID, "", 404)
	testutil.Request(t, handler, "/api/knowledge/links/search?q=%E4%B8%AD", "", 200)
	testutil.Request(t, handler, "/api/knowledge/links/search?offset=-1", "", 400)
	read := func(query string) map[string]string {
		t.Helper()
		res := testutil.Request(t, handler, "/api/knowledge/documents/export?id="+doc.ID+query, "", 200)
		z, err := zip.NewReader(bytes.NewReader(res.Body.Bytes()), int64(res.Body.Len()))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, file := range z.File {
			if _, exists := out[file.Name]; exists {
				t.Fatal("压缩包条目重复", file.Name)
			}
			r, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := io.ReadAll(r)
			r.Close()
			if err != nil {
				t.Fatal(err)
			}
			out[file.Name] = string(raw)
		}
		return out
	}
	single := read("")
	first, second := markdownFilename(dest.Title, dest.ID), markdownFilename(other.Title, other.ID)
	if len(single) != 1 || strings.ContainsAny(first, "\\/:*?") || first == second {
		t.Fatal("越界或重名", single)
	}
	if !strings.Contains(single["document.md"], "[目标]("+first+"#安装-guide)") || !strings.Contains(single["document.md"], "已删除（失效链接） `[[示例]]`") {
		t.Fatal("Markdown 链接异常", single)
	}
	linked := read("&linked=1")
	if len(linked) != 4 || linked[asset.Path] != "附件正文" || !strings.Contains(linked[first], "[根文档](document.md)") || linked[second] != linked[first] {
		t.Fatal("范围、回链或附件不符", linked)
	}
	if actual := mustRun(t, db, document, doc.ID); actual.Body != body || actual.Revision != doc.Revision {
		t.Fatal("导出改变了原文")
	}
}
