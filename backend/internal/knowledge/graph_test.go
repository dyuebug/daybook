package knowledge

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/testutil"
)

func fetchGraph(t *testing.T, db *sql.DB, query string) graphResult {
	t.Helper()
	op, err := graphRoute(httptest.NewRequest("GET", "/api/knowledge/graph?"+query, nil))
	if err != nil {
		t.Fatal(err)
	}
	result, err := execute(t.Context(), db, op)
	if err != nil {
		t.Fatal(query, err)
	}
	g := result.(graphResult)
	if g.Nodes == nil || g.Edges == nil {
		t.Fatal("空图应序列化为空数组")
	}
	degree := map[string]int{}
	seen := map[string]bool{}
	for _, n := range g.Nodes {
		if seen[n.ID] {
			t.Fatalf("重复节点 %+v", n)
		}
		seen[n.ID] = true
	}
	for _, e := range g.Edges {
		if !seen[e.Source] || !seen[e.Target] || e.Count < 1 {
			t.Fatalf("无效边 %+v", e)
		}
		degree[e.Source]++
		degree[e.Target]++
	}
	for _, n := range g.Nodes {
		if degree[n.ID] != n.Degree {
			t.Fatalf("关联数错误 %+v", n)
		}
	}
	return g
}

func TestGraphScopes(t *testing.T) {
	db := testutil.Open(t)
	fetchGraph(t, db, "")
	a := mustRun(t, db, saveBook, bookInput{Name: "笔记"})
	b := mustRun(t, db, saveBook, bookInput{Name: "资料"})
	parent := mustRun(t, db, createFolder, createInput{a.ID, "", "一级"})
	child := mustRun(t, db, createFolder, createInput{a.ID, parent.ID, "二级"})
	root := linkDoc(t, db, a.ID, parent.ID, "同名", "正文绝不能发到图谱")
	next := linkDoc(t, db, a.ID, child.ID, "同名", "[[id:"+root.ID+"]] [[id:"+root.ID+"|重复引用]] [[同名]]")
	other := linkDoc(t, db, b.ID, "", "跨库", "[[id:"+next.ID+"]]")
	last := linkDoc(t, db, a.ID, "", "三级", "[[id:"+other.ID+"]]")
	isolated := linkDoc(t, db, a.ID, "", "孤立", "[[不存在]]")
	isolated = editDocument(t, db, isolated, isolated.Body+" [[id:"+isolated.ID+"]]", true)
	root = editDocument(t, db, root, root.Body+" [[id:"+next.ID+"]]", true)
	tag := mustRun(t, db, saveTag, tagInput{Name: "测试"})
	enabled := true
	for _, d := range []Document{root, next, other, isolated} {
		mustRun(t, db, setTag, tagLink{d.ID, tag.ID, &enabled})
	}
	expect := func(q string, docs ...Document) graphResult {
		t.Helper()
		g := fetchGraph(t, db, q)
		if g.Truncated {
			t.Fatal("小图不应触发截断")
		}
		want := map[string]bool{}
		for _, d := range docs {
			want[d.ID] = true
		}
		for _, n := range g.Nodes {
			if n.Kind != "document" {
				continue
			}
			if !want[n.ID] {
				t.Fatalf("%s 范围外的文档 %v", q, n)
			}
			delete(want, n.ID)
		}
		if len(want) != 0 {
			t.Fatalf("%s 缺少文档 %v", q, want)
		}
		return g
	}
	all := expect("scope=global", root, next, other, last, isolated)
	if len(all.Nodes) != 8 || len(all.Edges) != 13 {
		t.Fatalf("全局节点或关系数错误 %+v", all)
	}
	for _, e := range []graphEdge{
		{root.ID, next.ID, "link", 1}, {next.ID, root.ID, "link", 2},
		{root.ID, tag.ID, "tag", 1}, {other.ID, b.ID, "book", 1},
	} {
		if !slices.Contains(all.Edges, e) {
			t.Fatalf("关系缺失 %+v", e)
		}
	}
	payload, _ := json.Marshal(all)
	if strings.Contains(string(payload), "正文绝不能发到图谱") || strings.Contains(string(payload), "[[") {
		t.Fatal("图谱包含了正文")
	}
	expect("scope=folder&id="+parent.ID+"&bookId="+a.ID+"&tagId="+tag.ID, root, next)
	expect("scope=folder&id="+child.ID, next)
	expect("scope=book&id="+b.ID, other)
	expect("scope=tag&id="+tag.ID, root, next, other, isolated)
	expect("scope=global&bookId="+a.ID+"&tagId="+tag.ID+"&hideIsolated=1", root, next)
	expect("scope=global&hideIsolated=1", root, next, other, last)
	local := "scope=document&id=" + root.ID
	expect(local, root, next)
	expect(local+"&depth=2", root, next, other)
	expect(local+"&depth=4", root, next, other, last)
	expect(local+"&depth=4&bookId="+a.ID, root, next)
	expect(local+"&depth=4&tagId="+tag.ID, root, next, other)
	expect(local + "&depth=4&bookId=" + b.ID)
	expect("scope=book&id=" + a.ID + "&bookId=" + b.ID)
	small := fetchGraph(t, db, local+"&limit=3")
	if len(small.Nodes) != 3 || !small.Truncated || !slices.Contains(small.Edges, graphEdge{root.ID, tag.ID, "tag", 1}) {
		t.Fatalf("上限处理错误 %+v", small)
	}

	removed := mustRun(t, db, deleteNode, change{next.ID, next.Revision})
	expect(local+"&depth=4", root)
	expect("scope=global&hideIsolated=1", other, last)
	mustRun(t, db, restoreNode, change{removed.ID, removed.Revision})
	expect(local+"&depth=3", root, next, other, last)
	mustRun(t, db, bookVisibility(false), change{b.ID, b.Revision})
	expect(local+"&depth=4", root, next)
	expect("scope=global&hideIsolated=1", root, next)
}

func TestGraphBounds(t *testing.T) {
	for _, query := range []string{"scope=tag", "scope=folder", "scope=document", "scope=book", "scope=other", "depth=5", "depth=-1", "limit=2", "limit=600", "limit=x"} {
		if _, err := graphRoute(httptest.NewRequest("GET", "/api/knowledge/graph?"+query, nil)); err != errInput {
			t.Errorf("参数无效 %s", query)
		}
	}
}

func TestGraphDenseHTTP(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeHTTP(db, dir, w, r) })
	testutil.Request(t, handler, "/api/knowledge/graph?limit=501", "", 400)
	b := mustRun(t, db, saveBook, bookInput{Name: "密集关系"})
	docs := make([]Document, 32)
	for i := range docs {
		docs[i] = linkDoc(t, db, b.ID, "", fmt.Sprintf("笔记 %d", i), "")
	}
	for _, d := range docs {
		var body strings.Builder
		for _, other := range docs {
			if other.ID != d.ID {
				fmt.Fprintf(&body, "[[id:%s]] ", other.ID)
			}
		}
		editDocument(t, db, d, body.String(), true)
	}
	start := time.Now()
	payload := testutil.Request(t, handler, "/api/knowledge/graph?scope=document&id="+docs[0].ID+"&depth=4&limit=36", "", 200).Body.Bytes()
	var g graphResult
	if err := json.Unmarshal(payload, &g); err != nil {
		t.Fatal(err)
	}
	if len(g.Nodes) != 33 || len(g.Edges) != 8*36 || !g.Truncated {
		t.Fatal("高密度图未正确截断关系", len(g.Nodes), len(g.Edges))
	}
	t.Logf("32 篇全互引、992 个引用，HTTP 含 JSON 编解码 %s，响应 %d 字节", time.Since(start), len(payload))
	full := fetchGraph(t, db, "scope=book&id="+b.ID+"&limit=500")
	if full.Truncated || len(full.Edges) != 32*32 {
		t.Fatal("提高上限后应展示全部引用")
	}
}

// 生成真实文档与指向上一篇文档的稳定引用。只计查询与组装耗时，不包含造数、网络或渲染。
func TestGraphScale(t *testing.T) {
	for _, size := range []int{50, 1000, 10000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			db := testutil.Open(t)
			b := mustRun(t, db, saveBook, bookInput{Name: "批量图谱"})
			if _, err := db.Exec(`WITH RECURSIVE seq(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM seq WHERE i<?)
 INSERT INTO kb_nodes(id,book_id,kind,title,sort_order,revision,created_at,updated_at)
 SELECT 'doc'||i,?,'document','记录'||i,i,1,i,i FROM seq`, size, b.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO kb_documents(node_id,body)
 SELECT id,CASE WHEN sort_order>1 THEN '[[id:doc'||(sort_order-1)||']]' ELSE '起点' END FROM kb_nodes;
 INSERT INTO kb_document_links(source_id,byte_offset,target_id,raw,label,section,line,context,created_at)
 SELECT n.id,0,'doc'||(n.sort_order-1),d.body,'','',1,d.body,n.created_at FROM kb_nodes n
 JOIN kb_documents d ON d.node_id=n.id WHERE n.sort_order>1;
 DELETE FROM kb_link_pending`); err != nil {
				t.Fatal(err)
			}
			for _, query := range []string{"scope=document&id=doc20&depth=4", "scope=global&limit=120", "scope=global&limit=500&hideIsolated=1"} {
				start := time.Now()
				var g graphResult
				const trials = 5
				for i := 0; i < trials; i++ {
					g = fetchGraph(t, db, query)
				}
				elapsed := time.Since(start) / trials
				payload, _ := json.Marshal(g)
				t.Logf("%s 五次平均 %s, 节点 %d 边 %d, 响应 %d 字节", query, elapsed, len(g.Nodes), len(g.Edges), len(payload))
				cap := 120
				if strings.Contains(query, "500") {
					cap = 500
				}
				want := min(cap, size+1)
				if strings.Contains(query, "document") {
					want = 10
				}
				if len(g.Nodes) != want || len(g.Edges) != 2*(want-1)-1 || g.Truncated != (size+1 > cap && want == cap) {
					t.Fatal("实际节点、边、截断标记不符合预期")
				}
			}
		})
	}
}
