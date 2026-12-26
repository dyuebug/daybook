package knowledge

import (
	"database/sql"
	"flag"
	"fmt"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

// go test ./backend/internal/knowledge -run '^TestKnowledgeQueryScale$' -count=1 -v -args -kb-query-scale
var runQueryScale = flag.Bool("kb-query-scale", false, "在独立临时 SQLite 上运行知识库规模测试")

// 每百篇一个目录，每篇引用下一篇，末篇回到首篇。只用于空的临时数据库。
func seedQueryScale(t *testing.T, db *sql.DB, size int) (bookID, tagID string) {
	t.Helper()
	b := mustRun(t, db, saveBook, bookInput{Name: "工程实践"})
	label := mustRun(t, db, saveTag, tagInput{Name: "工程标签"})
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	insert := func(stmt string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(stmt, args...); err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Now().UnixMilli() - int64(size+1)
	const seq = `WITH RECURSIVE docs(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM docs WHERE i<?1) `
	insert(seq+`INSERT INTO kb_nodes(id,book_id,kind,title,sort_order,revision,created_at,updated_at)
 SELECT 'f'||(i-1),?2,'folder','分组'||i,i*1024,1,?3,?3 FROM docs`, (size+99)/100, b.ID, stamp)
	insert(seq+`INSERT INTO kb_nodes(id,book_id,parent_id,kind,title,sort_order,revision,created_at,updated_at)
 SELECT 'd'||i,?2,'f'||((i-1)/100),'document','项目记录'||i,i*1024,1,?3+i,?3+i FROM docs`, size, b.ID, stamp)
	insert(seq+`INSERT INTO kb_documents(node_id,body)
 SELECT 'd'||i,?2||CASE WHEN i%10=0 THEN '中文检索' ELSE '技术笔记' END||i||char(10)||'[[id:d'||(i%?1+1)||'|下一篇]]' FROM docs`, size, strings.Repeat("整理个人知识库 ", 12))
	insert(seq+`INSERT INTO kb_document_links(source_id,byte_offset,target_id,raw,label,section,line,context,created_at)
 SELECT node_id,length(cast(substr(body,1,instr(body,'[[')-1) as blob)),'d'||(i%?1+1),
 substr(body,instr(body,'[[')),'下一篇','',2,substr(body,instr(body,'[[')),?2+i
 FROM docs JOIN kb_documents ON node_id='d'||i`, size, stamp)
	insert("DELETE FROM kb_link_pending")
	insert("INSERT INTO kb_document_tags SELECT id,?,created_at FROM kb_nodes WHERE kind='document' AND sort_order%2048=0", label.ID)
	insert("INSERT INTO kb_recent_views SELECT id,created_at,0.5 FROM kb_nodes WHERE kind='document' ORDER BY created_at DESC LIMIT 50")
	insert("INSERT INTO kb_favorites(node_id,created_at) SELECT id,created_at FROM kb_nodes WHERE kind='document' ORDER BY created_at DESC LIMIT 10")
	insert("INSERT INTO kb_pins SELECT id,sort_order FROM kb_nodes WHERE kind='document' ORDER BY created_at DESC LIMIT 5")
	ok, err := storage.EnsureKnowledgeSearch(tx, false)
	if err != nil || !ok {
		t.Fatalf("FTS 同步失败 %v", err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return b.ID, label.ID
}

func queryPlans(t *testing.T, db *sql.DB, bookID, tagID string) {
	explain := func(name, stmt string, args ...any) {
		t.Helper()
		rows, err := db.Query("EXPLAIN QUERY PLAN "+stmt, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var details []string
		for rows.Next() {
			var n, parent, unused int
			var detail string
			if err := rows.Scan(&n, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			details = append(details, detail)
		}
		if err = rows.Err(); err != nil {
			t.Fatal(err)
		}
		t.Logf("PLAN %s %s", name, strings.Join(details, " | "))
	}
	explain("tree", treeSQL, bookID, "f0")
	explain("edited", homeEdited)
	explain("recent", homeRecent)
	explain("outgoing", linkItemQuery(false), "d1")
	explain("incoming", linkItemQuery(true), "d1")
	explain("pinned", homePinned)
	explain("favorites", homeFavorites)
	explain("links", recommendSQL, "d1", bookID, "f0", `["项目","记录"]`)
	explain("attachment", "SELECT node_id FROM kb_document_attachments WHERE attachment_id=?", "a")
	explain("fts-sync", "SELECT seq FROM kb_search_rows WHERE dirty=1")
	for _, f := range []filters{{text: "中文检索", scope: "all", tags: []string{}}, {tags: []string{tagID}, scope: "all"}} {
		engine := "trigram"
		if f.text == "" {
			engine = "literal"
		}
		query, args := f.query(engine)
		explain(engine, query, args...)
	}
}

func TestKnowledgeQueryScale(t *testing.T) {
	if !*runQueryScale {
		t.Skip("显式传入 -args -kb-query-scale 执行规模回归")
	}
	for _, size := range []int{100, 1000, 5000, 10000} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			db := testutil.Open(t)
			bookID, tagID := seedQueryScale(t, db, size)
			if size == 10000 {
				var ver, journal string
				var fk, busy int
				if err := db.QueryRow("SELECT sqlite_version(),journal_mode,foreign_keys,timeout FROM pragma_journal_mode,pragma_foreign_keys,pragma_busy_timeout").Scan(&ver, &journal, &fk, &busy); err != nil {
					t.Fatal(err)
				}
				t.Logf("Go %s %s/%s SQLite %s %s foreign_keys=%d busy_timeout=%d pool=%d", runtime.Version(), runtime.GOOS, runtime.GOARCH, ver, journal, fk, busy, db.Stats().MaxOpenConnections)
				queryPlans(t, db, bookID, tagID)
			}
			measure := func(name string, fn func()) {
				t.Helper()
				// 批内均值降低 Windows 计时器量化误差；移动包含预热共 36 次，最终回到原目录。
				batch := 5
				switch name {
				case "open":
					batch = 100
				case "tree100":
					batch = 25
				case "move", "save":
					batch = 7
				}
				fn()
				var durations [5]time.Duration
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				for i := range durations {
					start := time.Now()
					for range batch {
						fn()
					}
					durations[i] = time.Since(start) / time.Duration(batch)
				}
				runtime.ReadMemStats(&after)
				slices.Sort(durations[:])
				t.Logf("SCALE %d %-12s median=%.3fms max=%.3fms alloc=%dB/op", size, name, float64(durations[2])/1e6, float64(durations[4])/1e6, (after.TotalAlloc-before.TotalAlloc)/uint64(batch*len(durations)))
			}
			measure("home", func() {
				v, err := execute(t.Context(), db, personalHome)
				if err != nil || v.(map[string]any)["count"] != int64(size) {
					t.Fatalf("首页 %v", err)
				}
			})
			measure("tree100", func() {
				v, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return tree(tx, bookID, "f0") })
				if err != nil || len(v.(Tree).Nodes) != 100 {
					t.Fatalf("目录 %v", err)
				}
			})
			var d Document
			measure("open", func() { d = mustRun(t, db, document, "d1") })
			for _, test := range []struct {
				name   string
				params url.Values
				total  int
			}{
				{"search", url.Values{"q": {"中文检索"}}, size / 10},
				{"short", url.Values{"q": {"检索"}}, size / 10},
				{"tag", url.Values{"tags": {tagID}}, size / 2},
			} {
				measure(test.name, func() {
					p := mustRun(t, db, search, test.params)
					if len(p.Items) != min(test.total, 20) || p.More != (test.total > 20) {
						t.Fatal("错误页", test.name)
					}
				})
			}
			measure("links", func() {
				p := mustRun(t, db, documentLinks, d.ID)
				if len(p.Incoming) != 1 || len(p.Outgoing) != 1 || len(p.Related) != 6 {
					t.Fatal("引用缺失")
				}
			})
			body := d.Body
			measure("save", func() {
				text := fmt.Sprintf("自动保存 %d\n%s", d.Revision, body)
				d = mustRun(t, db, saveDocument, saveDocumentInput{renameInput: renameInput{change{d.ID, d.Revision}, d.Title}, Body: &text, Auto: true})
			})
			measure("move", func() {
				parent := "f0"
				if d.ParentID == parent {
					parent = ""
				}
				d.Node = mustRun(t, db, move, moveInput{change: change{d.ID, d.Revision}, BookID: bookID, ParentID: parent})
			})
			if p := findPage(t, db, "自动保存"); p.Engine != "trigram" || len(p.Items) != 1 || p.Items[0].ID != d.ID {
				t.Fatal("保存后搜索未同步")
			}
			if size == 10000 {
				queryContention(t, db, d)
			}
		})
	}
}

func TestKnowledgeMixedTagPages(t *testing.T) {
	db := testutil.Open(t)
	book, tag := seedQueryScale(t, db, 100)
	note := mustRun(t, db, saveNote, noteInput{Body: "笔记", TagIDs: []string{tag}})
	if _, err := db.Exec("UPDATE kb_document_edits SET edited_at=100"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE kb_notes SET updated_at=101"); err != nil {
		t.Fatal(err)
	}
	var expected []string
	for i := 2; i <= 100; i += 2 {
		expected = append(expected, "d"+strconv.Itoa(i))
	}
	slices.Sort(expected)
	expected = append([]string{note.ID}, expected...)
	var ids []string
	for _, offset := range []int{0, 20, 40} {
		page := findPage(t, db, "", "tags", tag, "offset", strconv.Itoa(offset))
		if page.More != (offset < 40) || len(page.Items) != min(20, 51-offset) {
			t.Fatal("混合结果分页错误", offset)
		}
		for _, item := range page.Items {
			ids = append(ids, item.ID)
		}
	}
	if !slices.Equal(expected, ids) {
		t.Fatal("同一编辑时间应按 ID 稳定分页", ids)
	}
	for _, opts := range [][]string{{"scope", "title"}, {"bookId", book}, {"from", "100", "to", "101"}} {
		if p := findPage(t, db, "", opts...); !p.More || p.Items[0].ID != "d1" {
			t.Fatal("文档筛选混入笔记", opts)
		}
	}
}

func TestKnowledgeLinkedBookVisibility(t *testing.T) {
	db := testutil.Open(t)
	a := mustRun(t, db, saveBook, bookInput{Name: "甲"})
	b := mustRun(t, db, saveBook, bookInput{Name: "乙"})
	folder := mustRun(t, db, createFolder, createInput{BookID: b.ID, Title: "归档"})
	dest := linkDoc(t, db, b.ID, folder.ID, "目标", "保密")
	ref := "[[id:" + dest.ID + "|前往]]"
	src := linkDoc(t, db, a.ID, "", "来源", ref+ref+" [[没有这个标题]]")
	other := linkDoc(t, db, a.ID, "", "参考", ref)
	verify := func(visible bool) {
		t.Helper()
		p := mustRun(t, db, documentLinks, src.ID)
		if len(p.Outgoing) != 3 || !p.Outgoing[2].Broken {
			t.Fatal("引用顺序或未解析目标错误", p)
		}
		for _, r := range p.Outgoing[:2] {
			if visible && (r.Broken || r.ID != dest.ID || r.Book != b.Name || r.Path != folder.Title || r.Summary != dest.Body) {
				t.Fatal("引用目标不完整", r)
			}
			if !visible && (!r.Broken || r.ID+r.Title+r.Book+r.BookID+r.Path+r.Summary != "") {
				t.Fatal("泄露隐藏目标元数据", r)
			}
		}
		common := false
		for _, r := range p.Related {
			if !visible && r.ID == dest.ID {
				t.Fatal("不应推荐已删除知识库中的文档")
			}
			if r.ID == other.ID {
				common = strings.Contains(r.Reason, "共同引用")
			}
		}
		if common != visible {
			t.Fatal("共同引用必须排除隐藏目标", p.Related)
		}
	}
	verify(true)
	hidden := mustRun(t, db, bookVisibility(false), change{b.ID, b.Revision})
	verify(false)
	mustRun(t, db, bookVisibility(true), change{hidden.ID, hidden.Revision})
	verify(true)
}

func queryContention(t *testing.T, db *sql.DB, d Document) {
	id := d.ID
	before := db.Stats()
	start := time.Now()
	var wg sync.WaitGroup
	for _, op := range []operation{
		personalHome,
		func(tx *sql.Tx) (any, error) { return documentLinks(tx, id) },
		func(tx *sql.Tx) (any, error) { return search(tx, url.Values{"q": {"中文检索"}}) },
		func(tx *sql.Tx) (any, error) {
			content := fmt.Sprintf("并发写入 %d", d.Revision)
			saved, err := saveDocument(tx, saveDocumentInput{renameInput: renameInput{change{d.ID, d.Revision}, d.Title}, Body: &content, Auto: true})
			if err == nil {
				d.Revision = saved.Revision
			}
			return saved, err
		},
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				if _, err := execute(t.Context(), db, op); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	after := db.Stats()
	t.Logf("40 transactions (3 readers, 1 writer) elapsed=%v pool waits=%d aggregate=%v", time.Since(start), after.WaitCount-before.WaitCount, after.WaitDuration-before.WaitDuration)
	if v := mustRun(t, db, document, d.ID); v.Revision != d.Revision || v.Body != fmt.Sprintf("并发写入 %d", d.Revision-1) {
		t.Fatal("并发写入结果不一致")
	}
}
