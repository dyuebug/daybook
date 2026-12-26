package knowledge

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestNoteLifecycle(t *testing.T) {
	db := testutil.Open(t)
	call, _ := personalClient(t, db)
	read := func(path string, p any) note {
		t.Helper()
		var n note
		if err := json.Unmarshal([]byte(call(path, p, 200)), &n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	list := func(params string) []note {
		t.Helper()
		var page struct {
			scope
			Items []note
		}
		if err := json.Unmarshal([]byte(call("notes?"+params, nil, 200)), &page); err != nil || page.UserID == "" || page.InstanceID == "" {
			t.Fatal("笔记列表身份缺失", err)
		}
		return page.Items
	}
	tag := mustRun(t, db, saveTag, tagInput{Name: "开发"})
	body := "**快速笔记** Go"
	p := noteInput{Body: body, RequestID: "create-once", TagIDs: []string{tag.ID, tag.ID}}
	n := read("notes/save", p)
	if n.ID == "" || n.Body != body || n.Revision != 1 || len(n.TagIDs) != 1 || read("notes/save", p).ID != n.ID {
		t.Fatal(n)
	}
	p.Body = "冲突"
	call("notes/save", p, 409)
	call("notes/save", noteInput{Body: " "}, 400)
	call("notes/save", noteInput{Body: "切换服务器", scope: scope{InstanceID: "other"}}, 409)
	read("notes/save", noteInput{Body: "第二条"})
	p = noteInput{change: change{n.ID, 1}, Body: strings.Repeat("内容", 1200) + body, TagIDs: []string{tag.ID}}
	n = read("notes/save", p)
	call("notes/save", p, 409)
	n = read("notes/pin", change{n.ID, n.Revision})
	if !n.Pinned || list("")[0].ID != n.ID {
		t.Fatal("置顶失败")
	}
	filter := fmt.Sprintf("q=go&tagId=%s&from=%d&to=%d", tag.ID, n.CreatedAt, n.CreatedAt+1)
	rows := list(filter)
	if len(rows) != 1 || !rows[0].Truncated || len([]rune(rows[0].Body)) != 2048 || read("note?id="+n.ID, nil).Body != p.Body {
		t.Fatal("筛选或摘要错误")
	}
	if len(list(fmt.Sprintf("q=go&to=%d", n.CreatedAt))) != 0 {
		t.Fatal("日期上界应排除")
	}
	n = read("notes/delete", change{n.ID, n.Revision})
	if n.DeletedAt == nil || len(list(filter)) != 0 || len(list("deleted=1")) != 1 {
		t.Fatal("回收站错误")
	}
	other := mustRun(t, db, saveTag, tagInput{Name: "编程"})
	mustRun(t, db, removeTag(true), tagAction{ID: tag.ID, TargetID: other.ID})
	n = read("notes/restore", change{n.ID, n.Revision})
	if n.DeletedAt != nil || len(n.TagIDs) != 1 || n.TagIDs[0] != other.ID || n.Body != p.Body {
		t.Fatal("删除恢复后丢失关联或正文")
	}
	call("notes/save", noteInput{change: change{n.ID, n.Revision}, Body: "错误标签", TagIDs: []string{"missing"}}, 409)
	if read("note?id="+n.ID, nil).Body != p.Body {
		t.Fatal("无效编辑未回滚")
	}
}

func TestNoteConversionAndAttachments(t *testing.T) {
	db := testutil.Open(t)
	call, _ := personalClient(t, db)
	exec := func(stmt string, args ...any) {
		t.Helper()
		if _, err := db.Exec(stmt, args...); err != nil {
			t.Fatal(err)
		}
	}
	b := mustRun(t, db, saveBook, bookInput{Name: "笔记归档"})
	folder := mustRun(t, db, createFolder, createInput{BookID: b.ID, Title: "资料"})
	label := mustRun(t, db, saveTag, tagInput{Name: "项目"})
	asset := strings.Repeat("a", 32)
	exec(`INSERT INTO kb_attachments(id,name,ext,mime,size,sha256,width,height,created_at,updated_at)
  VALUES(?,'示例.png','png','image/png',10,'digest',1,1,1,1)`, asset)
	body := "![图片](assets/" + asset + ".png)\n[链接](assets/" + asset + ".png)"
	n := mustRun(t, db, saveNote, noteInput{Body: body, TagIDs: []string{label.ID}})
	exec("UPDATE kb_notes SET created_at=1 WHERE id=?", n.ID)
	trash := mustRun(t, db, noteChange("delete"), change{n.ID, n.Revision})
	refs := mustRun(t, db, attachmentRefs, asset)
	if len(refs) != 1 || !refs[0].Note || !refs[0].Deleted || string(refs[0].Lines) != "[1,2]" {
		t.Fatal(refs)
	}
	call("attachments/delete", removal{IDs: []string{asset}, Confirm: true}, 409)
	n = mustRun(t, db, noteChange("restore"), change{n.ID, trash.Revision})
	keep := false
	p := noteConversion{change: change{n.ID, n.Revision}, createInput: createInput{BookID: b.ID, ParentID: "missing", Title: "整理后的文档"}, Keep: &keep}
	call("notes/convert", p, 400)
	p.ParentID = folder.ID
	// 注入文档已创建之后的写入失败，整个事务应连同文档和索引一同撤回。
	exec("CREATE TRIGGER abort_copy BEFORE INSERT ON kb_document_tags BEGIN SELECT RAISE(ABORT,'test'); END")
	call("notes/convert", p, 500)
	exec("DROP TRIGGER abort_copy")
	original := mustRun(t, db, getNote, n.ID)
	if original.Body != body || original.DocumentID != "" || original.DeletedAt != nil || original.Revision != n.Revision {
		t.Fatal("转换失败损坏原笔记")
	}
	var wg sync.WaitGroup
	ids := make(chan string, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			doc, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return convertNote(tx, p) })
			if err != nil {
				t.Error(err)
				return
			}
			ids <- doc.(Document).ID
		}()
	}
	wg.Wait()
	close(ids)
	converted := mustRun(t, db, getNote, n.ID)
	for id := range ids {
		if id != converted.DocumentID {
			t.Fatal("并发转换重复创建文档")
		}
	}
	if converted.DeletedAt == nil || converted.DocumentID == "" {
		t.Fatal("未正确转换")
	}
	doc := mustRun(t, db, document, converted.DocumentID)
	if doc.Body != body || doc.ParentID != folder.ID || doc.CreatedAt != 1 {
		t.Fatal("转换未保留正文、创建日期或目录")
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM kb_documents").Scan(&count); err != nil || count != 1 {
		t.Fatal("转换文档数量异常", count, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM kb_document_tags WHERE node_id=? AND tag_id=?", doc.ID, label.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("转换未保留标签", err)
	}
	if refs := mustRun(t, db, attachmentRefs, asset); len(refs) != 2 || refs[0].Note == refs[1].Note {
		t.Fatal(refs)
	}
	keep = true
	n = mustRun(t, db, saveNote, noteInput{Body: "保留原始笔记"})
	p.change = change{n.ID, n.Revision}
	var result Document
	if err := json.Unmarshal([]byte(call("notes/convert", p, 200)), &result); err != nil {
		t.Fatal(err)
	}
	if kept := mustRun(t, db, getNote, n.ID); kept.DeletedAt != nil || kept.DocumentID != result.ID || result.ID == "" {
		t.Fatal("保留原始笔记失败")
	}
}
