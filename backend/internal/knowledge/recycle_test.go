package knowledge

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestRecycleHTTP(t *testing.T) {
	db := testutil.Open(t)
	call, _ := personalClient(t, db)
	n := mustRun(t, db, saveNote, noteInput{Body: "回收站正文" + strings.Repeat("中文", 128)})
	call("recycle/view?kind=note&id="+n.ID, nil, 404)
	call("notes/delete", change{n.ID, n.Revision}, 200)
	var page recyclePage
	body := call("recycle?q=回收站&kind=note", nil, 200)
	if err := json.Unmarshal([]byte(body), &page); err != nil || len(page.Items) != 1 || strings.Contains(body, n.Body) {
		t.Fatal(body, err)
	}
	if !strings.Contains(call("recycle/view?kind=note&id="+n.ID, nil, 200), n.Body) {
		t.Fatal("预览丢失内容")
	}
	p := recycleInput{Items: []recycleRef{page.Items[0].recycleRef}}
	var stats recycleStats
	if err := json.Unmarshal([]byte(call("recycle/impact", p, 200)), &stats); err != nil || stats.Notes != 1 {
		t.Fatal(stats, err)
	}
	p.Token = stats.Token
	call("recycle/purge", p, 400)
	call("recycle/restore", recycleInput{Items: p.Items}, 200)
	call("recycle/view?kind=note&id="+n.ID, nil, 404)
	p.Confirm = "永久删除"
	call("recycle/purge", p, 409)
	call("recycle?offset=-1", nil, 400)
}

func binRef(n Node) recycleRef {
	return recycleRef{n.Kind, n.ID, n.Revision, *n.DeletedAt}
}
func TestRecyclePlacementAndPaths(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "资料库"})
	target := mustRun(t, db, saveBook, bookInput{Name: "归档"})
	root := mustRun(t, db, createFolder, createInput{b.ID, "", "原目录"})
	group := mustRun(t, db, createFolder, createInput{b.ID, root.ID, "子目录"})
	doc := linkDoc(t, db, b.ID, group.ID, "单独删除", "搜索正文abc")
	sibling := linkDoc(t, db, b.ID, group.ID, "随目录删除", "[[单独删除]]")
	single := mustRun(t, db, deleteNode, change{doc.ID, doc.Revision})
	ancestor := mustRun(t, db, deleteNode, change{group.ID, group.Revision})
	mustRun(t, db, rename, renameInput{change{root.ID, root.Revision}, "新的目录"})
	hidden := mustRun(t, db, bookVisibility(false), change{b.ID, b.Revision})
	page := mustRun(t, db, listRecycle, url.Values{})
	if len(page.Items) != 3 {
		t.Fatalf("独立删除批次丢失 %+v", page)
	}
	search := mustRun(t, db, listRecycle, url.Values{"q": {"abc"}})
	if len(search.Items) != 1 || search.Items[0].Path != "原目录 / 子目录" || !search.Items[0].Blocked {
		t.Fatal(search)
	}
	if view := mustRun(t, db, func(tx *sql.Tx, id string) (map[string]string, error) { return viewRecycle(tx, "document", id) }, doc.ID); view["body"] != doc.Body {
		t.Fatal(view)
	}
	p := recycleInput{Items: []recycleRef{binRef(ancestor)}}
	if _, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return restoreRecycle(tx, p) }); err != errRestore {
		t.Fatal("不应自动恢复上级", err)
	}
	folder := mustRun(t, db, createFolder, createInput{target.ID, "", "新位置"})
	mustRun(t, db, createFolder, createInput{target.ID, folder.ID, "子目录"})
	p.BookID, p.ParentID = target.ID, folder.ID
	also := mustRun(t, db, listRecycle, url.Values{"q": {"随目录删除"}})
	if len(also.Items) != 1 || !also.Items[0].Inherited {
		t.Fatal(also)
	}
	p.Items = append(p.Items, also.Items[0].recycleRef)
	mustRun(t, db, restoreRecycle, p)
	check := mustRun(t, db, func(tx *sql.Tx, id string) (Node, error) { return node(tx, id, false) }, ancestor.ID)
	if check.Title != "子目录（恢复 1）" || check.ParentID != folder.ID || check.BookID != target.ID {
		t.Fatal(check)
	}
	if got := mustRun(t, db, document, sibling.ID); got.BookID != target.ID || got.Body != sibling.Body || got.ParentID != ancestor.ID {
		t.Fatal(got)
	}
	page = mustRun(t, db, listRecycle, url.Values{"kind": {"document"}})
	if len(page.Items) != 1 || page.Items[0].ID != single.ID || page.Items[0].Book != "资料库" || page.Items[0].BookID != target.ID {
		t.Fatal("已单独删除的文档不应随目录恢复", page)
	}
	mustRun(t, db, saveBook, bookInput{Name: "资料库"})
	p = recycleInput{Items: []recycleRef{page.Items[0].recycleRef, {"book", b.ID, hidden.Revision, *hidden.DeletedAt}}}
	mustRun(t, db, restoreRecycle, p)
	rebook := mustRun(t, db, func(tx *sql.Tx, id string) (Book, error) { return book(tx, id, false) }, b.ID)
	if rebook.Name != "资料库（恢复 1）" {
		t.Fatal(rebook)
	}
	links := mustRun(t, db, documentLinks, sibling.ID)
	if len(links.Outgoing) != 1 || links.Outgoing[0].Broken || links.Outgoing[0].ID != doc.ID {
		t.Fatal(links)
	}
}

func TestRecycleParentAndHiddenBook(t *testing.T) {
	db := testutil.Open(t)
	a := mustRun(t, db, saveBook, bookInput{Name: "历史"})
	b := mustRun(t, db, saveBook, bookInput{Name: "公开"})
	folder := mustRun(t, db, createFolder, createInput{a.ID, "", "资料"})
	first := linkDoc(t, db, a.ID, folder.ID, "先删", "甲")
	second := linkDoc(t, db, a.ID, folder.ID, "后删", "乙")
	deleted := mustRun(t, db, deleteNode, change{first.ID, first.Revision})
	parent := mustRun(t, db, deleteNode, change{folder.ID, folder.Revision})
	p := recycleInput{Items: []recycleRef{binRef(deleted), binRef(parent)}}
	p.Items[1].Revision++
	if _, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return restoreRecycle(tx, p) }); err != errConflict {
		t.Fatal("未拦截批量过期版本", err)
	}
	p.Items[1].Revision--
	mustRun(t, db, restoreRecycle, p)
	if len(mustRun(t, db, listRecycle, url.Values{}).Items) != 0 {
		t.Fatal("未按父子顺序恢复")
	}
	mustRun(t, db, bookVisibility(false), change{a.ID, a.Revision})
	page := mustRun(t, db, listRecycle, url.Values{"q": {"后删"}})
	if len(page.Items) != 1 || !page.Items[0].Inherited || page.Items[0].Path != "资料" {
		t.Fatal(page)
	}
	mustRun(t, db, restoreRecycle, recycleInput{Items: []recycleRef{page.Items[0].recycleRef}, BookID: b.ID})
	if got := mustRun(t, db, document, second.ID); got.BookID != b.ID || got.ParentID != "" {
		t.Fatal(got)
	}
}

func TestRecyclePurge(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "旧库"})
	other := mustRun(t, db, saveBook, bookInput{Name: "保留库"})
	asset := strings.Repeat("a", 32)
	if _, err := db.Exec(`INSERT INTO kb_attachments(id,name,ext,mime,size,sha256,width,height,created_at,updated_at)
    VALUES(?,'测试.png','png','image/png',10,'digest',1,1,1,1)`, asset); err != nil {
		t.Fatal(err)
	}
	body := "![共享](assets/" + asset + ".png)"
	d := linkDoc(t, db, b.ID, "", "共享内容", body)
	dest := linkDoc(t, db, other.ID, "", "保留内容", body+"\n[[共享内容]]")
	n := mustRun(t, db, saveNote, noteInput{Body: body})
	mustRun(t, db, noteChange("delete"), change{n.ID, n.Revision})
	mustRun(t, db, deleteNode, change{d.ID, d.Revision})
	mustRun(t, db, bookVisibility(false), change{b.ID, b.Revision})
	p := recycleInput{All: true}
	impact := mustRun(t, db, recycleImpact, p)
	if impact.Documents != 1 || impact.Attachments != 1 || impact.Notes != 1 || impact.Books != 1 || impact.Batches != 1 {
		t.Fatal(impact)
	}
	checkFail := func() {
		t.Helper()
		if _, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return purgeRecycle(tx, p) }); err == nil {
			t.Fatal("应拒绝未经确认或变化后的清空")
		}
	}
	p.Token = impact.Token
	checkFail()
	p.Confirm = "永久删除"
	more := mustRun(t, db, saveNote, noteInput{Body: "新增回收项"})
	mustRun(t, db, noteChange("delete"), change{more.ID, more.Revision})
	checkFail()
	p.Token = mustRun(t, db, recycleImpact, p).Token
	if _, err := db.Exec("CREATE TRIGGER fail_purge BEFORE DELETE ON kb_nodes BEGIN SELECT RAISE(ABORT,'test'); END"); err != nil {
		t.Fatal(err)
	}
	checkFail()
	if _, err := db.Exec("DROP TRIGGER fail_purge"); err != nil {
		t.Fatal(err)
	}
	if got := mustRun(t, db, recycleImpact, p); got.Token != p.Token {
		t.Fatal("删除失败未完整回滚", got)
	}
	mustRun(t, db, purgeRecycle, p)
	if got := mustRun(t, db, listRecycle, url.Values{}); len(got.Items) != 0 {
		t.Fatal(got)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM kb_document_attachments WHERE node_id=? AND attachment_id=?`, dest.ID, asset).Scan(&count); err != nil || count != 1 {
		t.Fatal("共享文件丢失", count, err)
	}
	if panel := mustRun(t, db, documentLinks, dest.ID); len(panel.Outgoing) != 1 || !panel.Outgoing[0].Broken {
		t.Fatal("永久删除后应保留失效引用提示", panel)
	}
	if err := db.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
