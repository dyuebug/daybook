package knowledge

import (
	"database/sql"
	"daybook/backend/internal/testutil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestLinkParser(t *testing.T) {
	body := "前文 [[中文标题#段落|显示文字]] 后文 [[中文标题]]\r\n" +
		"缩进前空行\n\n    [[缩进代码]]\n\n" +
		"~~~go\n[[围栏代码]]\n~~~\n" +
		"> ```\n> [[引用代码]]\n> ```\n\n" +
		"行内 `[[行内]]` 和 ``x ` [[多重]]`` 以及 `[[跨行]]\n续行`\n" +
		"\\[[转义]] <code>[[示例代码]]</code> [[id:abc#章节|链接]]\n" +
		"[显示[[链接内]]](https://example.org)\n" +
		"![[[图片内]]](file.png)\n" +
		"\n<!-- [[注释]] -->\n\n**[[强调]]**、[[第二个]]"
	refs := parseLinks(body)
	if len(refs) != 5 || refs[0].Name != "中文标题" || refs[0].Label != "显示文字" || refs[0].Section != "段落" || refs[2].ID != "abc" || refs[3].Name != "强调" || refs[4].Name != "第二个" {
		t.Fatalf("解析错误 %+v", refs)
	}
	for _, r := range refs {
		if !strings.HasPrefix(body[r.Offset:], r.Raw) || r.Line != 1+strings.Count(body[:r.Offset], "\n") {
			t.Fatal("位置错误", r)
		}
	}
}

func TestLinkParserConcurrent(t *testing.T) {
	var group sync.WaitGroup
	for i := range 16 {
		group.Add(1)
		go func() {
			defer group.Done()
			for j := range 30 {
				title := "文档" + strconv.Itoa(i) + "-" + strconv.Itoa(j)
				body := "~~~go\n[[代码]]\n~~~\n[[" + title + "]]"
				links := parseLinks(body)
				skip := portableProtected(body)
				if len(links) != 1 || links[0].Name != title || !skip[6] || skip[links[0].Offset] {
					t.Errorf("文档解析结果交叉 %s %+v", title, links)
					return
				}
			}
		}()
	}
	group.Wait()
}

func linkDoc(t *testing.T, db *sql.DB, book, parent, title, body string) Document {
	t.Helper()
	return mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{book, parent, title}, Body: body})
}

func TestLinkLifecycle(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "甲"})
	b2 := mustRun(t, db, saveBook, bookInput{Name: "乙"})
	src := linkDoc(t, db, b.ID, "", "学习指南", "")
	target := linkDoc(t, db, b.ID, "", "安装配置", "[[学习指南]]")
	body := "参考 [[安装配置#环境|查看环境]]\n[[安装配置]] 及 [[id:" + target.ID + "|示例]]"
	src = editDocument(t, db, src, body, false)
	old := src.Revision
	if src.Body != body {
		t.Fatal("不应改写原文")
	}
	panel := func(id string) linkPanel { return mustRun(t, db, documentLinks, id) }
	p := panel(src.ID)
	if len(p.Outgoing) != 3 || len(p.Incoming) != 1 || p.Outgoing[0].ID != target.ID || p.Outgoing[0].Line != 1 || p.Outgoing[1].Line != 2 || p.Outgoing[0].Section != "环境" || len(p.Related) != 1 || !strings.Contains(p.Related[0].Reason, "双向链接") {
		t.Fatalf("引用次数、双向或推荐错误 %+v", p)
	}
	renamed := mustRun(t, db, rename, renameInput{change{target.ID, target.Revision}, "部署配置"})
	linkDoc(t, db, b.ID, "", "安装配置", "")
	folder := mustRun(t, db, createFolder, createInput{BookID: b2.ID, Title: "新目录"})
	moved := mustRun(t, db, move, moveInput{change: change{target.ID, renamed.Revision}, BookID: b2.ID, ParentID: folder.ID})
	src = editDocument(t, db, src, "新内容\n"+body, true)
	for _, r := range panel(src.ID).Outgoing {
		if r.ID != target.ID || r.BookID != b2.ID || r.Path != "新目录" || r.Title != "部署配置" {
			t.Fatal("改名或移动后错误关联", r)
		}
	}
	trash := mustRun(t, db, deleteNode, change{target.ID, moved.Revision})
	p = panel(src.ID)
	if !p.Outgoing[0].Broken || p.Outgoing[0].Summary != "" || len(p.Incoming) > 0 {
		t.Fatalf("删除可见性异常 %+v", p)
	}
	for _, r := range p.Related {
		if r.ID == target.ID || r.ID == src.ID {
			t.Fatal("推荐错误", r)
		}
	}
	mustRun(t, db, restoreNode, change{target.ID, trash.Revision})
	if p = panel(target.ID); len(p.Incoming) != 3 {
		t.Fatal("恢复未关联", p)
	}
	src = editDocument(t, db, src, "删掉引用", false)
	if len(panel(target.ID).Incoming) != 0 {
		t.Fatal("没有移除旧关系")
	}
	mustRun(t, db, restoreVersion, restoreVersionInput{change: change{src.ID, src.Revision}, Version: old})
	if p = panel(src.ID); len(p.Outgoing) != 3 || p.Outgoing[0].ID != target.ID {
		t.Fatal("历史恢复丢失绑定", p)
	}
}

func TestLinkDuplicateAndSuggest(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "技术"})
	one := linkDoc(t, db, b.ID, "", "Go 中文资料", "例子")
	two := linkDoc(t, db, b.ID, "", "Go 中文资料", "例子")
	src := linkDoc(t, db, b.ID, "", "资料目录", "[[Go 中文资料]] [[id:"+two.ID+"|选择]] [[找不到]]")
	p := mustRun(t, db, documentLinks, src.ID)
	if len(p.Outgoing) != 3 || !p.Outgoing[0].Broken || p.Outgoing[1].ID != two.ID || !p.Outgoing[2].Broken {
		t.Fatal("重名误关联", p)
	}
	page := mustRun(t, db, linkSearch, url.Values{"q": {"g中料"}})
	if len(page.Items) != 2 || page.Items[0].ID == page.Items[1].ID {
		t.Fatal("补全重名错误", page)
	}
	if len(mustRun(t, db, linkSearch, url.Values{"q": {"%"}}).Items) != 0 {
		t.Fatal("通配符未按字面搜索")
	}
	mustRun(t, db, deleteNode, change{one.ID, one.Revision})
	src = editDocument(t, db, src, src.Body+"\n改动", true)
	if !mustRun(t, db, documentLinks, src.ID).Outgoing[0].Broken {
		t.Fatal("歧义链接不应自动改投")
	}
	shared := linkDoc(t, db, b.ID, "", "共同引用", "[[id:"+two.ID+"]]")
	tag := mustRun(t, db, saveTag, tagInput{Name: "参考"})
	on := true
	for _, id := range []string{src.ID, shared.ID} {
		mustRun(t, db, setTag, tagLink{id, tag.ID, &on})
	}
	p = mustRun(t, db, documentLinks, src.ID)
	if len(p.Related) == 0 || p.Related[0].ID != shared.ID || !strings.Contains(p.Related[0].Reason, "共同引用") || !strings.Contains(p.Related[0].Reason, "共同标签") {
		t.Fatal("共同引用、标签推荐缺失", p)
	}
}

func TestLinkBackfill(t *testing.T) {
	db := testutil.Open(t)
	src := makeDocument(t, db)
	dest := linkDoc(t, db, src.BookID, "", "旧目标", "")
	if _, err := db.Exec("UPDATE kb_documents SET body='[[旧目标]]' WHERE node_id=?", src.ID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := InitializeLinks(db); err != nil {
			t.Fatal(err)
		}
	}
	p := mustRun(t, db, documentLinks, dest.ID)
	if len(p.Incoming) != 1 || p.Incoming[0].ID != src.ID {
		t.Fatal("升级回填异常", p)
	}
}

func TestLinkSyncRollback(t *testing.T) {
	db := testutil.Open(t)
	d := makeDocument(t, db)
	d = editDocument(t, db, d, "[[初稿]]", false)
	if _, err := db.Exec(`CREATE TRIGGER reject_link BEFORE INSERT ON kb_document_links BEGIN SELECT RAISE(ABORT,'模拟链接写入失败'); END`); err != nil {
		t.Fatal(err)
	}
	_, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) {
		return writeDocument(tx, d, "改标题", "[[id:"+d.ID+"|新文]]", "manual")
	})
	if err == nil {
		t.Fatal("模拟故障未发生")
	}
	now := mustRun(t, db, document, d.ID)
	p := mustRun(t, db, documentLinks, d.ID)
	if now.Body != d.Body || now.Title != d.Title || now.Revision != d.Revision || len(p.Outgoing) != 1 || p.Outgoing[0].Raw != "[[初稿]]" {
		t.Fatal("引用写入失败后正文和关系没有同时回滚", now, p)
	}
}

func TestLinkSearchPagination(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "同名"})
	for range 23 {
		linkDoc(t, db, b.ID, "", "Go 小记", "")
	}
	a := mustRun(t, db, linkSearch, url.Values{"q": {"g记"}})
	batch := mustRun(t, db, linkSearch, url.Values{"q": {"g记"}, "offset": {"20"}})
	if len(a.Items) != 20 || !a.More || len(batch.Items) != 3 || batch.More {
		t.Fatal("分页异常", a, batch)
	}
	seen := map[string]bool{}
	for _, s := range append(a.Items, batch.Items...) {
		if seen[s.ID] {
			t.Fatal("重复 ID", s.ID)
		}
		seen[s.ID] = true
	}
}
