package tasks

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/storage"
)

func TestTaskQueryOverdueAtLocalBoundary(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// 回拨日第一次 01:30 后的第二次 01:10，按墙上时间做字符串比较会误判为未到期。
	for _, clock := range []string{"01:30", ""} {
		if _, err = Create(db, Task{Title: "回拨日", Schedule: Schedule{DueDate: "2026-11-01", DueTime: clock}}); err != nil {
			t.Fatal(err)
		}
	}
	late := true
	for _, test := range []struct {
		utc  string
		want int
	}{
		{"2026-11-01T05:30:59Z", 0},
		{"2026-11-01T05:31:00Z", 1},
		{"2026-11-01T06:10:00Z", 1},
		{"2026-11-02T04:59:59Z", 1},
		{"2026-11-02T05:00:00Z", 2},
	} {
		instant, err := time.Parse(time.RFC3339, test.utc)
		if err != nil {
			t.Fatal(err)
		}
		items, err := List(db, Filter{Overdue: &late, now: instant.In(loc)})
		if err != nil || len(items) != test.want || len(items) > 0 && items[0].ID != 1 {
			t.Fatalf("%s: %v %v", test.utc, items, err)
		}
	}
}

func TestTaskQueryLegacyMutationEncoding(t *testing.T) {
	title := "历史请求"
	raw, err := json.Marshal(mutation{edits: edits{Title: &title}, RequestID: "old"})
	const expected = `{"title":"历史请求","body":null,"status":null,"listId":null,"priority":null,"estimateMinutes":null,"remind":null,"startDate":null,"startTime":null,"dueDate":null,"dueTime":null,"allDay":null,"requestId":"old","instance":"","version":0,"name":null}`
	if err != nil || string(raw) != expected {
		t.Fatalf("旧版请求指纹发生变化: %s %v", raw, err)
	}
}

func TestTaskQueryLegacyTagRevision(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	check := func(want int64) {
		t.Helper()
		version, err := catalogRevision(db)
		if err != nil || version != want {
			t.Fatalf("目录版本 %d, 预期 %d: %v", version, want, err)
		}
	}
	create := func(tag string) LegacyInput {
		t.Helper()
		in, err := SaveLegacy(db, LegacyInput{Title: "旧入口", Tag: tag})
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	create("重要")
	create("")
	check(0)
	in := create(" Work ")
	check(1)
	create("work")
	check(1)
	for _, tag := range []string{"项目", "项目", "WORK", "中优先级"} {
		in.Tag = tag
		in, err = SaveLegacy(db, in)
		if err != nil {
			t.Fatal(err)
		}
		check(2)
	}
	task, err := Get(db, in.ID)
	if err != nil || len(task.TagIDs) != 2 || task.Priority != 2 {
		t.Fatal(task, err)
	}
	in.Title, in.Tag = "", "回滚"
	if _, err = SaveLegacy(db, in); err == nil {
		t.Fatal("无效修改被接受")
	}
	check(2)
	if tags, err := Tags(db); err != nil || len(tags) != 2 {
		t.Fatal(tags, err)
	}
}

func TestTaskQueryCatalogPlan(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var fts5 bool
	if err = db.QueryRow("SELECT sqlite_compileoption_used('ENABLE_FTS5')").Scan(&fts5); err != nil {
		t.Fatal(err)
	}
	t.Logf("SQLite ENABLE_FTS5=%t", fts5)
	_, err = db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<10000)
 INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
 SELECT 'task','工作'||i,'','','普通备注','',0,0,0,0,0,i FROM seq;
 INSERT INTO task_tags(name) VALUES('命中甲'),('命中乙');
 INSERT INTO task_tag_links SELECT record_id,id FROM task_meta CROSS JOIN task_tags WHERE record_id%100=0;
 ANALYZE;`)
	if err != nil {
		t.Fatal(err)
	}
	f := Filter{Search: "命中", Limit: 200}
	q, args, err := f.query()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := storage.Query(db, "EXPLAIN QUERY PLAN "+q, planStep, args...)
	if err != nil {
		t.Fatal(err)
	}
	steps := strings.Join(plan, " | ")
	if strings.Contains(steps, "CORRELATED LIST") || strings.Contains(steps, "SCAN r ") {
		t.Fatal(steps)
	}
	started := time.Now()
	rows, err := List(db, f)
	if err != nil || len(rows) != 100 {
		t.Fatalf("同一任务匹配多个标签时应去重: %d %v", len(rows), err)
	}
	t.Logf("10000 项搜索命中两个标签并去重: %v, %s", time.Since(started), steps)
}
