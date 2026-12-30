package backend

import (
	"context"
	"slices"
	"testing"
	"time"
)

// 在空的隔离库中生成 10000 个对象。每个来源只有前 20 条同名，其余均为干扰项。
// 只测发现适配器的读路径，写入校验、权限与原件重核由接口用例独立覆盖。
func seedDiscoveryScale(t *testing.T, a *App) {
	t.Helper()
	d, _ := time.ParseInLocation(time.DateOnly, discoverDay, time.Local)
	searchExec(t, a, `CREATE TEMP TABLE sample AS
 WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<2000)
 SELECT n,CASE WHEN n<=20 THEN '同名专项' ELSE '其它内容-'||n END AS label FROM seq`)
	searchExec(t, a, `INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
 SELECT kind,label,?,'','正文','',0,0,0,0,0,n FROM sample CROSS JOIN
 (SELECT 'task' kind,2000 num UNION ALL SELECT 'note',1500 UNION ALL SELECT 'count',1000)
 WHERE n<=num`, discoverDay)
	searchExec(t, a, `INSERT OR IGNORE INTO note_meta(record_id,created) SELECT id,updated FROM records WHERE kind='note'`)
	searchExec(t, a, `INSERT INTO kb_books(id,name,description,icon,color,sort_order,revision,tree_revision,created_at,updated_at)
 VALUES('scale','测试','','','',1,1,1,1,1)`)
	searchExec(t, a, `INSERT INTO kb_nodes(id,book_id,kind,title,sort_order,revision,created_at,updated_at)
 SELECT 'doc-'||n,'scale','document',label,n,1,1,?+n FROM sample WHERE n<=1500`, d.UnixMilli())
	searchExec(t, a, `INSERT INTO kb_documents(node_id,body) SELECT id,'正文' FROM kb_nodes WHERE book_id='scale'`)
	searchExec(t, a, `INSERT INTO kb_notes(id,request_id,body,created_at,updated_at)
 SELECT 'note-'||n,'req-'||n,label,1,?+n FROM sample WHERE n<=1500`, d.UnixMilli())
	searchExec(t, a, `INSERT INTO calendar_events(uid,calendar_id,title,busy,all_day,start_date,end_date,created_at,updated_at)
 SELECT 'event-'||n,1,label,1,1,?,'2028-02-29',n,n FROM sample WHERE n<=1500`, discoverDay)
	searchExec(t, a, `INSERT INTO finance_transactions(kind,day,clock,amount,fee,interest,account,stats,budget,info,source,request)
 SELECT 'expense',?,'10:00',100,0,0,1,1,1,json_object('title',label),'test','req-'||n FROM sample WHERE n<=1000`, discoverDay)
}

func TestDiscoverMixed10000(t *testing.T) {
	if testing.Short() {
		t.Skip("万条混合样本")
	}
	a := testApp(t)
	seedDiscoveryScale(t, a)
	p := searchFixture(t, a)
	for _, source := range []string{"task", "event", "note", "document", "annotation", "countdown", "finance"} {
		p.Source = source
		ctx := context.Background()
		seen := map[string]bool{}
		p.Limit = 7
		for p.Offset = 0; p.Offset < 21; p.Offset += 7 {
			page, err := a.discoverPage(ctx, p)
			if err != nil || page.More != (p.Offset < 14) || len(page.Items) != min(7, 20-p.Offset) {
				t.Fatalf("%s 分页失败 offset=%d len=%d more=%v err=%v", source, p.Offset, len(page.Items), page.More, err)
			}
			for _, item := range page.Items {
				if seen[item.SourceID] || item.Title != p.Q || item.Source != source || item.Route == "" {
					t.Fatalf("%s 重复或误召回", source)
				}
				seen[item.SourceID] = true
			}
		}
		if len(seen) != 20 {
			t.Fatalf("%s 召回 %d，期望 20", source, len(seen))
		}
		p.Limit, p.Offset = 8, 0
		outside := p
		outside.From, outside.To = "2028-03-01", "2028-03-01"
		if page, err := a.discoverPage(ctx, outside); err != nil || len(page.Items) != 0 {
			t.Fatalf("%s 越过日期边界 %v", source, err)
		}
		var samples []time.Duration
		for i := 0; i < 11; i++ {
			start := time.Now()
			const batch = 10
			for k := 0; k < batch; k++ {
				page, err := a.discoverPage(ctx, p)
				if err != nil || len(page.Items) != p.Limit || !page.More {
					t.Fatal(source, err)
				}
			}
			samples = append(samples, time.Since(start)/batch)
		}
		slices.Sort(samples)
		t.Logf("%-10s first 8, 11 batches x 10 warm reads, median=%s max=%s recall=%d/20", source, samples[5], samples[10], len(seen))
	}
}

// 检查常用过滤条件的代表性访问路径。不同 SQLite 版本可选择不同索引，因此只记录计划，不绑定计划文本。
func TestDiscoverAccessPlans(t *testing.T) {
	a := testApp(t)
	seedDiscoveryScale(t, a)
	for _, q := range []struct{ domain, sql string }{
		{"task", `SELECT r.id FROM task_meta m JOIN records r ON r.id=m.record_id JOIN task_lists l ON l.id=m.list_id WHERE r.kind='task' AND m.deleted_at IS NULL AND m.archived_at IS NULL AND l.archived_at IS NULL AND instr(lower(r.title),?1) ORDER BY r.updated DESC,r.id DESC LIMIT 9`},
		{"note", `SELECT r.id FROM records r JOIN note_meta n ON n.record_id=r.id WHERE r.kind='note' AND instr(lower(r.body),?1) ORDER BY r.updated DESC,r.id DESC LIMIT 9`},
		{"countdown", `SELECT r.id FROM countdown_meta m JOIN records r ON r.id=m.record_id WHERE r.kind='count' AND m.archived=0 AND instr(lower(r.title),?1) ORDER BY r.updated DESC,r.id DESC LIMIT 9`},
		{"document", `SELECT v.id FROM kb_visible_edits v JOIN kb_documents d ON d.node_id=v.id WHERE v.kind='document' AND instr(lower(d.body),?1) ORDER BY v.edited_at DESC,v.id LIMIT 9`},
		{"annotation", `SELECT d.id FROM kb_notes d WHERE d.deleted_at IS NULL AND instr(lower(d.body),?1) ORDER BY d.updated_at DESC,d.id LIMIT 9`},
		{"finance", `SELECT t.id FROM finance_transactions t JOIN finance_accounts a ON t.account=a.id WHERE t.book=1 AND t.deleted=0 AND instr(lower(t.info),?1) ORDER BY t.day DESC,t.clock DESC,t.id DESC LIMIT 9`},
		{"event", `SELECT id FROM calendar_events WHERE calendar_id=1 AND all_day=1 AND deleted_at IS NULL AND start_date<?1 AND end_date>'2028-02-27'`},
	} {
		key := "同名专项"
		if q.domain == "event" {
			key = "2028-03-01"
		}
		rows, err := a.db.Query("EXPLAIN QUERY PLAN "+q.sql, key)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id, parent, n int
			var detail string
			if err = rows.Scan(&id, &parent, &n, &detail); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			t.Log(q.domain, detail)
		}
		rows.Close()
		if rows.Err() != nil {
			t.Fatal(rows.Err())
		}
	}
}
