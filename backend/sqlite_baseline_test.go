package backend

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

var runSQLiteBaseline = flag.Bool("sqlite-baseline", false, "在空白临时库运行主库并发基线")

const baselineBatches = 25

func baselineImport(batch, size int, date string) string {
	var csv strings.Builder
	csv.WriteString("日期,类型,金额,事项,账户,分类\n")
	for i := range size {
		fmt.Fprintf(&csv, "%s,支出,2.31,合成样本%d-%d,现金,餐饮/午餐\n", date, batch, i)
	}
	return fmt.Sprintf(`{"name":"sample.csv","requestId":"batch-%d","data":"%s"}`, batch, base64.StdEncoding.EncodeToString([]byte(csv.String())))
}

func seedBaseline(t *testing.T, a *App, h http.Handler) {
	t.Helper()
	batchSQL(t, a.db, `WITH RECURSIVE x(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM x WHERE i<2000)
		INSERT INTO records SELECT i,'task','任务'||i,CASE WHEN i%10=0 THEN '2028-02-29' ELSE '' END,'','','',0,0,0,0,0,123 FROM x`)
	local, _ := calendarClients(t, a)
	for i := range 20 {
		local.create("events/create", calendarDay(fmt.Sprintf("event-%d", i), "1"))
	}
	book := kbCall(t, h, "books/save", kbPayload{"name": "性能样本"})
	const seq = `WITH RECURSIVE x(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM x WHERE i<1000) `
	if _, err := a.db.Exec(seq+`INSERT INTO kb_nodes(id,book_id,kind,title,sort_order,revision,created_at,updated_at)
		SELECT 'd'||i,?,'document','项目记录'||i,i*1024,1,1730000000000+i,1730000000000+i FROM x`, book.ID); err != nil {
		t.Fatal(err)
	}
	batchSQL(t, a.db, seq+`INSERT INTO kb_documents(node_id,body)
		SELECT 'd'||i,CASE WHEN i%10=0 THEN '中文检索' ELSE '技术笔记' END||i FROM x`)
	if r := baselineHTTP(h, "import", "/api/finance/import/commit", baselineImport(0, 200, "2024-02-29"), 200); r.err != nil {
		t.Fatal(r.err)
	}
}

type baselineSample struct {
	name    string
	elapsed time.Duration
	err     error
}

func baselineHTTP(h http.Handler, name, path, body string, count int) baselineSample {
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:8765"
	req.Header.Set("X-Daybook", "1")
	w := httptest.NewRecorder()
	started := time.Now()
	h.ServeHTTP(w, req)
	result := baselineSample{name, time.Since(started), nil}
	var out struct {
		Items            []json.RawMessage
		Engine, Snapshot string
		Complete, More   bool
		Count, Skipped   int
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil ||
		(name == "import" && (out.Count != count || out.Skipped != 0)) ||
		(name != "import" && len(out.Items) != count) ||
		(name == "tasks" && (out.Snapshot == "" || !out.More)) ||
		(name == "calendar" && !out.Complete) ||
		(name == "knowledge" && out.Engine != "trigram") {
		result.err = fmt.Errorf("%s: status=%d items=%d complete=%t count=%d skipped=%d engine=%q", name, w.Code, len(out.Items), out.Complete, out.Count, out.Skipped, out.Engine)
	}
	return result
}

func baselineRead(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT r.id,r.title,m.due_date,m.status,m.version FROM task_meta m
		JOIN records r ON r.id=m.record_id WHERE m.deleted_at IS NULL AND m.archived_at IS NULL
		ORDER BY m.sort_order`)
	if err != nil {
		return err
	}
	defer rows.Close()
	count, due := 0, 0
	for rows.Next() {
		var id, version int
		var title, date, status string
		if err := rows.Scan(&id, &title, &date, &status, &version); err != nil {
			return err
		}
		count++
		if date == "2028-02-29" {
			due++
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count != 2000 || due != 200 {
		return fmt.Errorf("任务 %d 到期 %d", count, due)
	}
	return nil
}

// 单独测量一笔固定读事务。Begin 包含取连接和开启事务的耗时。
func baselineProbe(db *sql.DB) []baselineSample {
	start := time.Now()
	tx, err := db.Begin()
	held := time.Now()
	samples := []baselineSample{{"begin", held.Sub(start), err}}
	if err != nil {
		return samples
	}
	defer tx.Rollback()
	start = time.Now()
	err = baselineRead(tx)
	query := time.Since(start)
	commit := tx.Commit()
	return append(samples, baselineSample{"query", query, err}, baselineSample{"transaction", time.Since(held), commit})
}

type baselineTimes map[string][]time.Duration

func (m baselineTimes) report(t *testing.T, group string) {
	for _, name := range []string{"begin", "query", "transaction", "calendar", "tasks", "knowledge", "report", "import"} {
		times := m[name]
		if len(times) == 0 {
			t.Errorf("%s 无有效样本", name)
			continue
		}
		slices.Sort(times)
		ms := func(p int) float64 { return float64(times[(len(times)*p+99)/100-1]) / float64(time.Millisecond) }
		t.Logf("%s %s n=%d p50=%.3fms p95=%.3fms", group, name, len(times), ms(50), ms(95))
	}
}

func baselineRound(t *testing.T, concurrent bool, total baselineTimes) {
	a := testApp(t)
	h := a.routes()
	var version, wal string
	var fk, busy, cache int
	if err := a.db.QueryRow(`SELECT sqlite_version(),journal_mode,foreign_keys,timeout,cache_size
		FROM pragma_journal_mode,pragma_foreign_keys,pragma_busy_timeout,pragma_cache_size`).Scan(&version, &wal, &fk, &busy, &cache); err != nil {
		t.Fatal(err)
	}
	t.Logf("sqlite=%s journal=%s fk=%d busy=%d cache=%d maxOpen=%d", version, wal, fk, busy, cache, a.db.Stats().MaxOpenConnections)
	seedBaseline(t, a, h)
	reads := []func() []baselineSample{func() []baselineSample { return baselineProbe(a.db) }}
	for _, q := range []struct {
		name, path string
		count      int
	}{
		{"calendar", "/api/calendar/range?from=2028-02-01&until=2028-03-01&zone=UTC&sources=event,task", 220},
		{"tasks", "/api/tasks?limit=200&scope=active&offset=0&sync=new", 200},
		{"knowledge", "/api/knowledge/search?q=" + url.QueryEscape("中文检索") + "&limit=20", 20},
		{"report", "/api/finance/report?from=2024-02-01&to=2024-02-29", 200},
	} {
		reads = append(reads, func() []baselineSample { return []baselineSample{baselineHTTP(h, q.name, q.path, "", q.count)} })
	}
	// 预热并同步检索索引，不计入三轮统计。
	for _, read := range reads {
		for _, r := range read() {
			if r.err != nil {
				t.Fatal(r.err)
			}
		}
	}
	times := baselineTimes{}
	before := a.db.Stats()
	errors, observations := 0, 0
	for batch := 1; batch <= baselineBatches; batch++ {
		body := baselineImport(batch, 25, "2024-03-01")
		work := append(reads, func() []baselineSample {
			return []baselineSample{baselineHTTP(h, "import", "/api/finance/import/commit", body, 25)}
		})
		done := make(chan []baselineSample, len(work))
		start := make(chan struct{})
		for _, op := range work {
			if concurrent {
				go func() { <-start; done <- op() }()
			} else {
				done <- op()
			}
		}
		close(start)
		for range work {
			for _, r := range <-done {
				observations++
				if r.err != nil {
					errors++
					t.Errorf("%s: %v", r.name, r.err)
					continue
				}
				times[r.name] = append(times[r.name], r.elapsed)
				total[r.name] = append(total[r.name], r.elapsed)
			}
		}
	}
	after := a.db.Stats()
	t.Logf("waitCount=%d waitDuration=%s errors=%d/%d", after.WaitCount-before.WaitCount, after.WaitDuration-before.WaitDuration, errors, observations)
	times.report(t, "round")
	var transactions, entries, matched int
	if err := a.db.QueryRow(`SELECT (SELECT count(*) FROM finance_transactions),(SELECT count(*) FROM finance_entries),
		count(DISTINCT t.id) FROM finance_transactions t JOIN finance_entries e ON e.tx=t.id AND e.account=t.account
		WHERE t.deleted=0 AND e.delta=-t.amount AND t.amount=231`).Scan(&transactions, &entries, &matched); err != nil {
		t.Fatal(err)
	}
	if transactions != 200+baselineBatches*25 || entries != transactions || matched != transactions {
		t.Fatalf("流水=%d 分录=%d 核对成功=%d", transactions, entries, matched)
	}
}

// go test ./backend -run '^TestSQLiteBaseline$' -count=1 -v -args -sqlite-baseline
func TestSQLiteBaseline(t *testing.T) {
	if !*runSQLiteBaseline {
		t.Skip("使用 -args -sqlite-baseline 启用隔离测量")
	}
	for _, mode := range []string{"serial", "mixed"} {
		total := baselineTimes{}
		for i := 1; i <= 3; i++ {
			if !t.Run(fmt.Sprintf("%s-%d", mode, i), func(t *testing.T) { baselineRound(t, mode == "mixed", total) }) {
				t.FailNow()
			}
		}
		total.report(t, mode)
	}
}
