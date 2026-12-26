package knowledge

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/testutil"
)

// 显式启用，避免大批备份与临时文件拖慢普通回归。仅使用临时库。
func TestTransferScale(t *testing.T) {
	if os.Getenv("KB_TRANSFER_SCALE") != "1" {
		t.Skip("设置 KB_TRANSFER_SCALE=1 执行迁移规模测试")
	}
	for _, size := range []int{100, 1000, 5000, 10000} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			db := testutil.Open(t)
			assets := filepath.Join(t.TempDir(), "assets")
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(os.Mkdir(assets, 0700))
			b := mustRun(t, db, saveBook, bookInput{Name: "笔记"})
			tag := mustRun(t, db, saveTag, tagInput{Name: "中文"})
			body := strings.Repeat("测试 ABC 自动保存、备份、迁移。\n", 8)
			tx, err := db.Begin()
			must(err)
			defer tx.Rollback()
			run := func(q string, args ...any) { t.Helper(); _, e := tx.Exec(q, args...); must(e) }
			run(`WITH RECURSIVE d(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM d WHERE i<?)
   INSERT INTO kb_nodes(id,book_id,kind,title,sort_order,revision,created_at,updated_at)
   SELECT 'doc'||i,?,'document','资料'||i,i,1,1730000000000,1730000000000 FROM d`, size, b.ID)
			run("INSERT INTO kb_documents(node_id,body) SELECT id,? FROM kb_nodes", body)
			run("INSERT INTO kb_document_tags(node_id,tag_id,created_at) SELECT id,?,created_at FROM kb_nodes WHERE sort_order%2=0", tag.ID)
			run("DELETE FROM kb_link_pending")
			must(tx.Commit())
			measure := func(name string, fn func()) {
				runtime.GC()
				var a, b runtime.MemStats
				runtime.ReadMemStats(&a)
				start := time.Now()
				fn()
				elapsed := time.Since(start)
				runtime.ReadMemStats(&b)
				t.Logf("%d %s %.2f ms allocated %.2f MiB heapEnd %.2f MiB", size, name, float64(elapsed.Microseconds())/1000, float64(b.TotalAlloc-a.TotalAlloc)/(1<<20), float64(b.HeapAlloc)/(1<<20))
			}
			measure("export", func() {
				r := httptest.NewRequest("GET", "/api/knowledge/portable?scope=book&bookId="+b.ID+"&meta=1&personal=1", nil)
				w := httptest.NewRecorder()
				portableHTTP(db, assets, w, r)
				if size >= 5000 {
					if w.Code != 413 {
						t.Fatal(w.Code)
					}
					t.Log("export HTTP 413")
					return
				}
				if w.Code != 200 || w.Body.Len() < 2 || string(w.Body.Bytes()[:2]) != "PK" {
					t.Fatal(w.Code)
				}
			})
			var m backupInfo
			measure("backup", func() { m, err = createBackup(t.Context(), db, assets, "manual", ""); must(err) })
			_, err = db.Exec("INSERT INTO prefs VALUES('transfer-test','untouched')")
			must(err)
			var instance string
			must(db.QueryRow("SELECT instance_id FROM kb_scope WHERE id=1").Scan(&instance))
			measure("restore", func() {
				s, e := prepareBackup(filepath.Join(backupDir(assets), m.ID), t.TempDir())
				must(e)
				defer s.close()
				r := httptest.NewRequest("POST", "/", nil).WithContext(t.Context())
				v, e := inspectOrRestore(db, assets, r, s, backupRequest{}, instance, false)
				must(e)
				_, e = inspectOrRestore(db, assets, r, s, backupRequest{Token: v.(map[string]any)["token"].(string), Confirm: "恢复知识库"}, instance, true)
				must(e)
			})
			var count int
			must(db.QueryRow("SELECT count(*) FROM kb_documents WHERE body=?", body).Scan(&count))
			if count != size {
				t.Fatal(count)
			}
			var sentinel string
			must(db.QueryRow("SELECT value FROM prefs WHERE key='transfer-test'").Scan(&sentinel))
			if sentinel != "untouched" {
				t.Fatal(sentinel)
			}
			files := make([]importFixture, 100)
			for i := range files {
				files[i] = importFixture{fmt.Sprintf("新增%d.md", i), body}
			}
			zip := importZip(t, files...)
			opt := importOptions{BookID: b.ID, Strategy: "rename"}
			var p importPlan
			measure("preview100", func() { p = runImportTest(t, db, assets, zip, opt, "", "", 200) })
			measure("import100", func() { runImportTest(t, db, assets, zip, opt, p.Token, "IMPORT", 200) })
			must(db.QueryRow("SELECT count(*) FROM kb_documents").Scan(&count))
			if count != size+100 {
				t.Fatal(count)
			}
		})
	}
}
