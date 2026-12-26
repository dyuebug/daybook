package knowledge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"daybook/backend/internal/testutil"
	"daybook/backend/internal/webapi"
)

func TestAttachmentList(t *testing.T) {
	db := testutil.Open(t)
	for i := 1; i <= 23; i++ {
		_, err := db.Exec(`INSERT INTO kb_attachments(id,name,ext,mime,size,sha256,width,height,created_at,updated_at)
			VALUES(?,?,'txt','text/plain',?,'',0,0,?,1)`, fmt.Sprintf("%032x", i), fmt.Sprintf("笔记%02d.txt", i), i, 24-i)
		if err != nil {
			t.Fatal(err)
		}
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeHTTP(db, "", w, r) })
	const path = "/api/knowledge/attachments?"
	for _, tc := range []struct {
		query         string
		count, length int
		first         int64
	}{
		{"type=eligible&sort=largest", 23, 20, 23},
		{"type=unused&sort=smallest&offset=20", 23, 3, 21},
		{"type=txt&q=笔记1&sort=oldest", 10, 10, 19},
		{"type=files", 23, 20, 1},
		{"type=images", 0, 0, 0},
		{"q=%25", 0, 0, 0},
	} {
		w := testutil.Request(t, handler, path+tc.query, "", 200)
		var res struct {
			Count, Total, Images, Bytes, Unused int
			Items                               []attachment
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || res.Items == nil ||
			res.Count != tc.count || res.Total != 23 || res.Bytes != 276 || res.Unused != 23 || res.Images != 0 ||
			len(res.Items) != tc.length || tc.length > 0 && res.Items[0].Size != tc.first {
			t.Fatalf("筛选结果错误 %s: %+v %v", tc.query, res, err)
		}
	}
	for _, q := range []string{"sort=random", "type=unknown", "offset=-1"} {
		testutil.Request(t, handler, path+q, "", 400)
	}
}

func TestFileReferenceRetentionAndRecovery(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	handler := webapi.Guard(db, true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ServeHTTP(db, dir, w, r)
	}))
	var req bytes.Buffer
	form := multipart.NewWriter(&req)
	f, err := form.CreateFormFile("file", "资料.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write([]byte("引用内容")); err != nil {
		t.Fatal(err)
	}
	if err = form.Close(); err != nil {
		t.Fatal(err)
	}
	resp := testutil.Request(t, handler, "/api/knowledge/attachments/upload", req.String(), 200, "Content-Type", form.FormDataContentType())
	var a attachment
	if err = json.Unmarshal(resp.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	disk := filepath.Join(dir, a.ID+"."+a.Ext)
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(want int) {
		t.Helper()
		testutil.Request(t, handler, "/api/knowledge/attachments/delete", `{"ids":["`+a.ID+`"],"confirm":true}`, want)
	}
	remove(409) // 上传成功但尚未写入正文。
	b := mustRun(t, db, saveBook, bookInput{Name: "共享资料"})
	md := "[引用](" + a.Path + ")\n"
	create := func(title string) Document {
		return mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{BookID: b.ID, Title: title}, Body: md + md})
	}
	save := func(d Document, body string) Document {
		return mustRun(t, db, saveDocument, saveDocumentInput{renameInput: renameInput{change{d.ID, d.Revision}, d.Title}, Body: &body})
	}
	first, second := create("第一篇"), create("第二篇")
	deleted := mustRun(t, db, deleteNode, change{first.ID, first.Revision})
	refs := mustRun(t, db, attachmentRefs, a.ID)
	if len(refs) != 2 || refs[0].Deleted == refs[1].Deleted || string(refs[0].Lines) != "[1,2]" {
		t.Fatalf("多文档、回收站或重复引用记录异常 %v", refs)
	}
	exec("UPDATE kb_attachments SET updated_at=1")
	remove(409)
	// 第二个附件仍有引用，前一个也不能被标记删除。
	exec(`INSERT INTO kb_attachments(id,name,ext,mime,size,sha256,width,height,created_at,updated_at)
		VALUES('aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','候选.txt','txt','text/plain',1,'',0,0,1,1)`)
	testutil.Request(t, handler, "/api/knowledge/attachments/delete", `{"ids":["aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","`+a.ID+`"],"confirm":true}`, 409)
	testutil.Request(t, handler, "/api/knowledge/attachment?id=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "", 200)
	mustRun(t, db, restoreNode, change{deleted.ID, deleted.Revision})
	first = mustRun(t, db, document, first.ID)
	rev := first.Revision
	first = save(first, "去掉引用")
	second = save(second, "去掉引用")
	exec("UPDATE kb_attachments SET updated_at=1")
	remove(409) // 当前正文均已解除，历史仍需保留。
	first = mustRun(t, db, restoreVersion, restoreVersionInput{change: change{first.ID, first.Revision}, Version: rev})
	if first.Body != md+md {
		t.Fatal("恢复版本丢失附件")
	}
	testutil.Request(t, handler, "/api/knowledge/attachments/file?id="+a.ID, "", 200)
	// 通过实际保存触发历史版本数上限，最后一项引用被级联裁剪时应重新计算保护期。
	for n := 0; n <= maxSnapshots; n++ {
		first = save(first, strconv.Itoa(n))
		second = save(second, strconv.Itoa(n))
	}
	if refs := mustRun(t, db, attachmentRefs, a.ID); len(refs) != 0 {
		t.Fatal("裁剪后仍有引用", refs)
	}
	remove(409)
	exec("UPDATE kb_attachments SET updated_at=1")
	testutil.Request(t, handler, "/api/knowledge/attachments/delete", `{"ids":["`+a.ID+`"]}`, 400)
	exec("CREATE TEMP TRIGGER fail_removal BEFORE DELETE ON kb_attachments BEGIN SELECT RAISE(ABORT,'fail_removal'); END")
	remove(500)
	if _, err := os.Stat(disk); !os.IsNotExist(err) {
		t.Fatal("应已删除磁盘文件", err)
	}
	var pending bool
	if err := db.QueryRow("SELECT deleted_at IS NOT NULL FROM kb_attachments WHERE id=?", a.ID).Scan(&pending); err != nil || !pending {
		t.Fatal("删除状态应支持重试", err)
	}
	exec("DROP TRIGGER fail_removal")
	stale := func() {
		t.Helper()
		body, err := json.Marshal(map[string]any{"id": first.ID, "title": first.Title, "body": md, "revision": first.Revision})
		if err != nil {
			t.Fatal(err)
		}
		res := testutil.Request(t, handler, "/api/knowledge/documents/save", string(body), 409)
		current := mustRun(t, db, document, first.ID)
		if !bytes.Contains(res.Body.Bytes(), []byte("ATTACHMENT_CONFLICT")) || current.Revision != first.Revision || current.Body != first.Body {
			t.Fatal("失效的离线引用应阻止整次提交", res.Body)
		}
	}
	stale()
	remove(200)
	stale()
	testutil.Request(t, handler, "/api/knowledge/attachment?id="+a.ID, "", 404)
}
