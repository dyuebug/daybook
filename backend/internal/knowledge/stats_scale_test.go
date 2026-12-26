package knowledge

import (
	"database/sql"
	"strconv"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/testutil"
)

func TestStatsLargeBodyBatch(t *testing.T) {
	db := testutil.Open(t)
	h := statsHandler(t, db)
	b := mustRun(t, db, saveBook, bookInput{Name: "大文档"})
	for i := range 5 {
		linkDoc(t, db, b.ID, "", strconv.Itoa(i), "")
	}
	// 每篇 2 MiB，刻意让一组重复正文跨过单批字节上限。
	if _, err := db.Exec("UPDATE kb_documents SET body=hex(zeroblob(?))", maxBody/2); err != nil {
		t.Fatal(err)
	}
	if partial := readStats[statsPage](t, h, "sameBody"); partial.Pending != 1 || len(partial.Items) != 0 {
		t.Fatal("不应提前展示部分结果", partial)
	}
	if full := readStats[statsPage](t, h, "sameBody"); full.Pending != 0 || len(full.Items) != 5 || full.Items[0].Count != 5 {
		t.Fatal("跨批次的重复内容分组失败", full)
	}
	if got := readStats[knowledgeTotals](t, h, "overview"); got.Characters != 5*maxBody || got.Pending != 0 {
		t.Fatal(got)
	}
}

// 用真实查询、临时 SQLite 和可复现的分布测试批处理，不把特定机器的墙钟时间作为门槛。
func TestStatsScale(t *testing.T) {
	for _, size := range []int{100, 1000, 5000} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			db := testutil.Open(t)
			b := mustRun(t, db, saveBook, bookInput{Name: "学习"})
			tag := mustRun(t, db, saveTag, tagInput{Name: "课程"})
			now := time.Now().UnixMilli()
			body := strings.Repeat("知识库中文正文 ", 15) + "[[id:d1|文档]]"
			seed := func(q string, args ...any) {
				t.Helper()
				if _, err := db.Exec(q, args...); err != nil {
					t.Fatal(err)
				}
			}
			seed(`WITH RECURSIVE docs(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM docs WHERE i<?)
 INSERT INTO kb_nodes(id,book_id,kind,title,sort_order,revision,created_at,updated_at)
 SELECT 'd'||i,?,'document','文档'||i,i,2,?,? FROM docs`, size, b.ID, now, now)
			seed("INSERT INTO kb_documents(node_id,body) SELECT id,? FROM kb_nodes", body)
			seed(`INSERT INTO kb_document_links(source_id,byte_offset,target_id,raw,label,section,line,context,created_at)
 SELECT id,?,'d1','[[id:d1|文档]]','文档','',1,'',? FROM kb_nodes`, strings.Index(body, "[["), now)
			seed("DELETE FROM kb_link_pending")
			seed("INSERT INTO kb_edit_events(node_id,edited_at) SELECT id,updated_at FROM kb_nodes")
			seed("INSERT INTO kb_document_tags(node_id,tag_id,created_at) SELECT id,?,created_at FROM kb_nodes WHERE sort_order%2=0", tag.ID)
			h := statsHandler(t, db)
			start := time.Now()
			calls := 0
			var maxBatch time.Duration
			for pending := size; pending > 0; {
				tick := time.Now()
				part := readStats[knowledgeTotals](t, h, "overview")
				maxBatch = max(maxBatch, time.Since(tick))
				calls++
				pending = max(0, pending-200)
				if part.Pending != int64(pending) || part.Documents != int64(size) || part.Untagged != int64(size/2) || part.Isolated != 0 || part.Links != int64(size-1) {
					t.Fatal(part)
				}
			}
			cold := time.Since(start)
			start = time.Now()
			overview := readStats[knowledgeTotals](t, h, "overview")
			warm := time.Since(start)
			if overview.Pending != 0 || overview.Characters != int64(countCharacters(body)*size) {
				t.Fatal(overview)
			}
			start = time.Now()
			// 用固定查询时间避免在测试跨午夜时把当天的事件计入上一天。
			raw, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) {
				return statsTrend(t.Context(), tx, statsOptions{days: 30, zone: "UTC"}, time.UnixMilli(now))
			})
			if err != nil {
				t.Fatal(err)
			}
			day := raw.(knowledgeTrend).Days[29]
			if day.Created != int64(size) || day.Edited == nil || *day.Edited != int64(size) {
				t.Fatal(day)
			}
			trend := time.Since(start)
			start = time.Now()
			duplicates := readStats[statsPage](t, h, "sameBody")
			same := time.Since(start)
			if !duplicates.More || len(duplicates.Items) != 20 || duplicates.Items[0].Count != int64(size) {
				t.Fatal("同组或分页错误")
			}
			start = time.Now()
			top := readStats[statsPage](t, h, "cited")
			citations := time.Since(start)
			if len(top.Items) != 1 || top.Items[0].Count != int64(size-1) {
				t.Fatal(top)
			}
			start = time.Now()
			broken := readStats[statsPage](t, h, "broken")
			if len(broken.Items) != 0 {
				t.Fatal("误报失效引用")
			}
			t.Logf("冷缓存 %d 批合计 %v 单批最长 %v 热概览 %v 30 日趋势 %v 相同内容 %v 引用排行 %v 失效链接 %v", calls, cold, maxBatch, warm, trend, same, citations, time.Since(start))
		})
	}
}
