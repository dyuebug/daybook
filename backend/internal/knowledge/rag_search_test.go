package knowledge

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"daybook/backend/internal/testutil"
)

func keywordSources(t *testing.T, db *sql.DB, q string, s RAGScope, ids []string, budget int) []RAGSource {
	t.Helper()
	return mustRun(t, db, func(tx *sql.Tx, arg RAGScope) ([]RAGSource, error) {
		return (KeywordRetriever{}).Retrieve(tx, q, arg, ids, budget)
	}, s)
}

func TestRAGKeywordScope(t *testing.T) {
	db := testutil.Open(t)
	a := mustRun(t, db, saveBook, bookInput{Name: "研发"})
	b := mustRun(t, db, saveBook, bookInput{Name: "市场"})
	c := mustRun(t, db, saveBook, bookInput{Name: "不允许外发"})
	folder := mustRun(t, db, createFolder, createInput{a.ID, "", "计划"})
	nested := mustRun(t, db, createFolder, createInput{a.ID, folder.ID, "夏季"})
	d := linkDoc(t, db, a.ID, nested.ID, "周报", "# 星舟项目\n## 上线时间\n七月六日。")
	e := linkDoc(t, db, a.ID, "", "星舟项目", "合并测试。")
	f := linkDoc(t, db, b.ID, "", "周报", "星舟项目首发安排。")
	g := linkDoc(t, db, c.ID, "", "周报", "星舟项目秘密安排。")
	tag := mustRun(t, db, saveTag, tagInput{Name: "战略客户"})
	enabled := true
	for _, id := range []string{d.ID, g.ID} {
		mustRun(t, db, setTag, tagLink{id, tag.ID, &enabled})
	}
	allowed := []string{a.ID, b.ID}
	for _, tc := range []struct {
		s    RAGScope
		want []string
	}{
		{RAGScope{Kind: "all"}, []string{d.ID, e.ID, f.ID}},
		{RAGScope{Kind: "document", DocumentID: d.ID}, []string{d.ID}},
		{RAGScope{Kind: "document", DocumentID: g.ID}, nil},
		{RAGScope{Kind: "folder", BookID: a.ID, FolderID: folder.ID}, []string{d.ID}},
		{RAGScope{Kind: "folder", BookID: b.ID, FolderID: folder.ID}, nil},
		{RAGScope{Kind: "folder", BookID: a.ID}, []string{d.ID, e.ID}},
		{RAGScope{Kind: "book", BookID: b.ID}, []string{f.ID}},
		{RAGScope{Kind: "books", BookIDs: []string{b.ID, c.ID}}, []string{f.ID}},
		{RAGScope{Kind: "tags", TagIDs: []string{tag.ID}}, []string{d.ID}},
		{RAGScope{Kind: "tags"}, nil},
	} {
		got := []string{}
		for _, s := range keywordSources(t, db, "请问星舟项目的上线时间是什么？", tc.s, allowed, 16000) {
			got = append(got, s.DocumentID)
			if s.ChunkID == "" || s.UpdatedAt <= 0 || s.Revision < 1 || s.Ordinal != 1 {
				t.Fatalf("来源元数据缺失 %+v", s)
			}
			if s.DocumentID == d.ID && (s.Section != "星舟项目 / 上线时间" || s.Text != "七月六日。" || s.BookName != a.Name) {
				t.Fatalf("章节定位不正确 %+v", s)
			}
		}
		slices.Sort(got)
		slices.Sort(tc.want)
		if !slices.Equal(got, tc.want) {
			t.Fatalf("范围 %+v 得到 %v 期望 %v", tc.s, got, tc.want)
		}
	}
	all := RAGScope{Kind: "all"}
	if got := keywordSources(t, db, "战略客户", all, allowed, 1000); len(got) != 1 || got[0].DocumentID != d.ID {
		t.Fatalf("标签匹配 %+v", got)
	}
	if len(keywordSources(t, db, "星舟", all, nil, 1000)) != 0 || len(keywordSources(t, db, "火星探险", all, allowed, 1000)) != 0 {
		t.Fatal("空白名单或无命中不应返回资料")
	}
}

func TestRAGKeywordLifecycle(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "生命周期"})
	d := linkDoc(t, db, b.ID, "", "功能", "中文规范 Go JS startup.go")
	find := func(q string) []RAGSource {
		return keywordSources(t, db, q, RAGScope{Kind: "all"}, []string{b.ID}, 5000)
	}
	for _, q := range []string{"中文", "go", "JS", "STARTUP.go", "中"} {
		if got := find(q); len(got) != 1 || got[0].Text != d.Body {
			t.Fatalf("%q %+v", q, got)
		}
	}
	old := find("startup.go")[0]
	d = editDocument(t, db, d, "中文规范 shutdown.go", false)
	updated := find("shutdown.go")
	if len(find("startup.go")) != 0 || len(updated) != 1 || updated[0].Revision != d.Revision || updated[0].ChunkID == old.ChunkID {
		t.Fatalf("修订未更新 %+v", updated)
	}
	del := mustRun(t, db, deleteNode, change{d.ID, d.Revision})
	if len(find("shutdown.go")) != 0 {
		t.Fatal("已删除文档仍命中")
	}
	mustRun(t, db, restoreNode, change{d.ID, del.Revision})
	if len(find("shutdown.go")) != 1 {
		t.Fatal("恢复后未命中")
	}
	if _, err := db.Exec("DROP TABLE IF EXISTS kb_document_fts"); err != nil {
		t.Fatal(err)
	}
	if len(find("shutdown.go")) != 1 {
		t.Fatal("缺少 FTS 索引时未降级")
	}
	b = mustRun(t, db, func(tx *sql.Tx, id string) (Book, error) { return book(tx, id, false) }, b.ID)
	mustRun(t, db, bookVisibility(false), change{b.ID, b.Revision})
	if len(find("shutdown.go")) != 0 {
		t.Fatal("已删除知识库仍命中")
	}
}

func TestRAGKeywordRanking(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "排序"})
	a := linkDoc(t, db, b.ID, "", "入门", "月球原理")
	z := linkDoc(t, db, b.ID, "", "来源", "月球见 [[id:"+a.ID+"|入门]]")
	for i := range 10 {
		linkDoc(t, db, b.ID, "", fmt.Sprint("材料", i), fmt.Sprint("月球记录", i))
	}
	find := func(limit int) []RAGSource {
		return keywordSources(t, db, "月球", RAGScope{Kind: "all"}, []string{b.ID}, limit)
	}
	got := find(4000)
	if len(got) != 8 || got[0].DocumentID != a.ID || got[1].DocumentID != z.ID || !slices.Equal(got, find(4000)) {
		t.Fatalf("链接加权、来源上限或顺序异常 %+v", got)
	}
	if len(find(0)) != 0 || len(find(len(a.Body))) != 1 {
		t.Fatal("预算超限")
	}
	p := strings.Repeat("地月距离测量原理与实施流程。", 12)
	if !ragSimilar(p, p+"。") || ragSimilar(p+"1", p+"2") {
		t.Fatal("近似去重错误")
	}
	unique := chooseRAG([]ragMatch{
		{RAGSource{DocumentID: "a", Text: p}, 3},
		{RAGSource{DocumentID: "b", Text: p + "。"}, 2},
		{RAGSource{DocumentID: "b", Text: "独立原文"}, 1},
	}, 10000)
	if len(unique) != 2 || unique[1].Text != "独立原文" {
		t.Fatalf("去重后丢失其他候选 %+v", unique)
	}
}

func TestRAGKeywordRecall(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "候选"})
	want := linkDoc(t, db, b.ID, "", "首篇", "星舟项目 夜航计划")
	for i := range 40 {
		linkDoc(t, db, b.ID, "", fmt.Sprint("新文", i), fmt.Sprint("星舟项目", i))
	}
	for _, fts := range []bool{true, false} {
		got := mustRun(t, db, func(tx *sql.Tx, fts bool) ([]RAGSource, error) {
			terms := ragTerms("星舟项目 夜航计划")
			rows, err := ragCandidates(tx, RAGScope{Kind: "all"}, []string{b.ID}, terms, fts)
			if err != nil {
				return nil, err
			}
			hits, err := rankRAG(rows, terms, 4000)
			return chooseRAG(hits, 4000), err
		}, fts)
		if len(got) == 0 || got[0].DocumentID != want.ID {
			t.Fatalf("fts=%v 弱命中挤掉核心答案 %+v", fts, got)
		}
	}
}

func TestRAGChunks(t *testing.T) {
	body := "# 指南\r\n## 安装\r\n### 验证\r\n段落\r\n- 甲\r\n  补充\r\n- 乙\r\n\r\n| A | B |\r\n|---|---|\r\n| 1 | 2 |\r\n~~~go\r\n\r\n# 示例\r\n~~~\r\n## 发布\r\n上线。"
	var got []RAGSource
	walkRAGChunks(RAGSource{}, body, 5000, func(s RAGSource) { got = append(got, s) })
	if len(got) != 5 || got[0].Section != "指南 / 安装 / 验证" || got[1].Text != "- 甲\r\n  补充\r\n- 乙" ||
		got[2].Text != "| A | B |\r\n|---|---|\r\n| 1 | 2 |" || got[3].Text != "~~~go\r\n\r\n# 示例\r\n~~~" ||
		got[4].Section != "指南 / 发布" || got[4].Ordinal != 5 {
		t.Fatalf("Markdown 分块 %+v", got)
	}
	long := strings.Repeat("汉字🚀", 200) + "句号。收尾"
	var last RAGSource
	walkRAGChunks(RAGSource{}, long, 77, func(s RAGSource) {
		if !utf8.ValidString(s.Text) || len(s.Text) > 77 || !strings.Contains(long, s.Text) || s.Ordinal != last.Ordinal+1 {
			t.Fatalf("长内容拆分错误 %+v", s)
		}
		last = s
	})
	if last.Ordinal < 2 || !strings.HasSuffix(last.Text, "收尾") {
		t.Fatal("长内容尾段丢失")
	}
}
