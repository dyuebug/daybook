package knowledge

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/testutil"
)

func TestDailyTimezone(t *testing.T) {
	for _, c := range []struct{ now, zone, device, expected string }{
		{"2026-01-01T00:01:00Z", "", "America/Los_Angeles", "2025-12-31"},
		{"2025-12-31T16:00:00Z", "Asia/Shanghai", "America/New_York", "2026-01-01"},
		{"2026-03-08T07:59:59Z", "America/Los_Angeles", "", "2026-03-07"},
		{"2026-03-08T08:00:00Z", "America/Los_Angeles", "", "2026-03-08"},
		{"2026-11-01T09:01:00Z", "America/Los_Angeles", "", "2026-11-01"},
		{"2024-02-28T23:50:00Z", "", "Pacific/Kiritimati", "2024-02-29"},
	} {
		now, _ := time.Parse(time.RFC3339, c.now)
		if d, err := dailyToday(now, c.zone, c.device); err != nil || d != c.expected {
			t.Errorf("%+v got=%s err=%v", c, d, err)
		}
	}
	if _, err := dailyToday(time.Now(), "Invalid/Region", ""); err != errDailyZone {
		t.Fatal("无效时区未拒绝")
	}
}

func TestDailyConcurrentAndStable(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "日记本"})
	p := dailyInput{Date: "2026-04-01"}
	type result struct {
		entry any
		err   error
	}
	ch := make(chan result, 16)
	for range cap(ch) {
		go func() {
			v, e := execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return openDaily(tx, p) })
			ch <- result{v, e}
		}()
	}
	var id string
	for range cap(ch) {
		v := <-ch
		if v.err != nil {
			t.Fatal(v.err)
		}
		entry := v.entry.(dailyEntry)
		if id != "" && entry.ID != id {
			t.Fatal("出现重复笔记")
		}
		id = entry.ID
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM kb_nodes").Scan(&count); err != nil || count != 4 {
		t.Fatal(count, err)
	}
	d := mustRun(t, db, document, id)
	if d.Title != p.Date || !strings.HasPrefix(d.Body, "# 2026-04-01 星期三") || !strings.Contains(d.Body, "## 明日计划") {
		t.Fatal(d)
	}
	if r := findPage(t, db, "今日计划", "scope", "daily"); len(r.Items) != 1 || r.Items[0].Day != p.Date || r.Items[0].Path != "每日笔记 / 2026 / 04" {
		t.Fatal(r)
	}
	other := mustRun(t, db, saveBook, bookInput{Name: "另外的库"})
	renamed := mustRun(t, db, rename, renameInput{change{id, d.Revision}, "改名测试"})
	moved := mustRun(t, db, move, moveInput{change: change{id, renamed.Revision}, BookID: other.ID})
	if r := mustRun(t, db, openDaily, p); r.ID != id || r.BookID != other.ID {
		t.Fatal(r)
	}
	if r := findPage(t, db, p.Date, "scope", "daily"); len(r.Items) != 1 || r.Items[0].ID != id {
		t.Fatal(r)
	}
	trash := mustRun(t, db, deleteNode, change{id, moved.Revision})
	_, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return openDaily(tx, p) })
	if err != errDailyHidden {
		t.Fatal("不应替代已删除的当天笔记", err)
	}
	mustRun(t, db, restoreNode, change{id, trash.Revision})
	if r := mustRun(t, db, openDaily, p); r.ID != id {
		t.Fatal(r)
	}
	s := dailySettings{BookID: b.ID, Timezone: "Asia/Shanghai", Template: "## {{weekday}} · {{date}}", Revision: 1}
	saved := mustRun(t, db, saveDailySettings, s)
	if saved.Revision != 2 {
		t.Fatal(saved)
	}
	if _, err = execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return saveDailySettings(tx, s) }); err != errConflict {
		t.Fatal(err)
	}
	tomorrow := mustRun(t, db, openDaily, dailyInput{Date: "2026-04-02"})
	if doc := mustRun(t, db, document, tomorrow.ID); doc.Body != "## 星期四 · 2026-04-02" || doc.BookID != b.ID {
		t.Fatal(doc)
	}
	if existing := mustRun(t, db, document, id); existing.Body != d.Body {
		t.Fatal("设置更改重写了已有笔记")
	}
}

func TestDailyRollback(t *testing.T) {
	db := testutil.Open(t)
	mustRun(t, db, saveBook, bookInput{Name: "日记"})
	if _, err := db.Exec("CREATE TRIGGER fail_day BEFORE INSERT ON kb_daily_notes BEGIN SELECT RAISE(ABORT,'test'); END"); err != nil {
		t.Fatal(err)
	}
	for _, day := range []string{"2026-02-29", "2024-02-29"} {
		_, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return openDaily(tx, dailyInput{Date: day}) })
		if err == nil || day == "2026-02-29" && err != errInput {
			t.Fatal(err)
		}
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM kb_nodes").Scan(&count); err != nil || count != 0 {
		t.Fatal("失败后遗留目录或文档", count, err)
	}
}

func TestKnowledgeNotesInSearch(t *testing.T) {
	db := testutil.Open(t)
	a := mustRun(t, db, saveTag, tagInput{Name: "开发进度"})
	b := mustRun(t, db, saveTag, tagInput{Name: "项目日程"})
	n := mustRun(t, db, saveNote, noteInput{Body: "碎片想法和 Go", TagIDs: []string{a.ID}})
	for _, word := range []string{"想", "Go", "碎片想法", "开发进度"} {
		r := findPage(t, db, word, "tags", a.ID)
		if len(r.Items) != 1 || r.Items[0].Kind != "note" || r.Items[0].ID != n.ID || !strings.Contains(string(r.Items[0].Tags), a.ID) {
			t.Fatal(r)
		}
	}
	mustRun(t, db, removeTag(true), tagAction{a.ID, b.ID})
	if r := findPage(t, db, "碎片", "tags", b.ID); len(r.Items) != 1 {
		t.Fatal(r)
	}
	for _, scope := range []string{"title", "daily"} {
		if len(findPage(t, db, "碎片", "scope", scope).Items) > 0 {
			t.Fatal(scope)
		}
	}
	mustRun(t, db, noteChange("delete"), change{n.ID, n.Revision})
	if len(findPage(t, db, "碎片").Items) > 0 {
		t.Fatal("回收站笔记仍可见")
	}
}
