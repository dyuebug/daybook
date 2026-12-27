package backend

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

type repetition struct {
	Index, Version, NextID, NextVersion int64
	Current, Active, Skipped            bool
	Rule                                *struct {
		Unit  string
		Count int
	}
}

func (c *taskClient) repeatBody(it apiTask, action, extra string) string {
	c.n++
	return fmt.Sprintf(`{"version":%d,"instance":"%s","requestId":"repeat-%d","action":"%s"%s}`, it.Version, c.instance, c.n, action, extra)
}

func (c *taskClient) rule(it apiTask, action, extra string) repetition {
	c.t.Helper()
	return taskResponse[repetition](c.t, c.h, fmt.Sprintf("/%d/repeat", it.ID), c.repeatBody(it, action, extra))
}

func repeatCount(t *testing.T, db *sql.DB, condition string, want int) {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT count(*) FROM task_meta WHERE " + condition).Scan(&count); err != nil || count != want {
		t.Fatalf("count %s got %d want %d err %v", condition, count, want, err)
	}
}

const dailyRule = `,"rule":{"unit":"day","interval":1,"mode":"plan"}`

func TestRepeatConcurrent(t *testing.T) {
	a := testApp(t)
	c := newTaskClient(t, a.routes())
	first := taskResponse[apiTask](t, c.h, "", `{"title":"早起","dueDate":"2024-01-31","dueTime":"07:00","remind":true}`)
	req := c.repeatBody(first, "set", `,"rule":{"unit":"month","mode":"plan","count":3,"interval":1}`)
	for range 2 {
		state := taskResponse[repetition](t, c.h, "/1/repeat", req)
		if state.Index != 1 || !state.Active || state.Rule.Count != 3 || state.Version != 2 {
			t.Fatal(state)
		}
	}
	var wg sync.WaitGroup
	results := make(chan error, 12)
	for range cap(results) {
		wg.Add(1)
		go func() { defer wg.Done(); results <- tasks.MarkVersion(a.db, 1, 2, true) }()
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else if err != tasks.ErrConflict {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatal(success)
	}
	repeatCount(t, a.db, "series_id IS NOT NULL", 2)
	if _, err := tasks.MarkByID(a.db, 1, true); err != nil {
		t.Fatal(err)
	}
	old, next := c.get(1), c.get(2)
	if old.DueDate != "2024-01-31" || old.CompletedAt == nil || next.DueDate != "2024-02-29" || next.DueTime != "07:00" || !next.Remind || next.CompletedAt != nil || old.SeriesID != next.SeriesID {
		t.Fatal(old, next)
	}
	body := `{"requestId":"retry-complete","version":1,"status":"done"}`
	for range 2 {
		taskResponse[apiTask](t, c.h, "/2", body)
	}
	if c.get(3).DueDate != "2024-03-31" {
		t.Fatal(c.get(3))
	}
	testutil.Request(t, c.h, "/api/tasks/1", `{"version":3,"status":"todo"}`, 409)
	c.run("complete", "", c.get(3))
	repeatCount(t, a.db, "status='done' AND series_id IS NOT NULL", 3)
	repeatCount(t, a.db, "1", 3)
}

func TestRepeatScopeUndo(t *testing.T) {
	a := testApp(t)
	c := newTaskClient(t, a.routes())
	first := taskResponse[apiTask](t, c.h, "", `{"title":"系列","dueDate":"2026-01-01","startDate":"2025-12-31"}`)
	c.rule(first, "set", dailyRule)
	taskResponse[apiTask](t, c.h, "/1", `{"version":2,"repeatScope":"one","title":"仅本次","dueDate":"2026-01-17"}`)
	taskResponse[apiTask](t, c.h, "/1", `{"version":3,"repeatScope":"future","body":"持续","priority":3}`)
	taskResponse[tasks.TaskList](t, c.h, "/lists", `{"name":"第二个"}`)
	move := c.run("move", `,"listId":2,"repeatScope":"future"`, c.get(1))
	c.undo(move.UndoToken)
	done := c.run("complete", "", c.get(1))
	second := c.get(2)
	if second.Title != "系列" || second.Body != "持续" || second.Priority != 3 || second.DueDate != "2026-01-02" || second.StartDate != "2026-01-01" || second.ListID != 1 || !second.AllDay {
		t.Fatal(second)
	}
	c.undo(done.UndoToken)
	repeatCount(t, a.db, "deleted_at IS NOT NULL AND series_id IS NULL", 1)
	if !c.get(1).Repeating || c.get(1).CompletedAt != nil {
		t.Fatal(c.get(1))
	}
	redone := c.run("complete", "", c.get(1))
	repeatCount(t, a.db, "series_id IS NOT NULL", 2)
	taskResponse[apiTask](t, c.h, "/3", `{"version":1,"title":"新任务的内容"}`)
	c.reject(409, "undo", `,"undoToken":"`+redone.UndoToken+`"`)
	if c.get(1).CompletedAt == nil || c.get(3).Title != "新任务的内容" {
		t.Fatal("错误撤销")
	}
	history := taskResponse[repetition](t, c.h, "/1/repeat", "")
	if history.NextID != 3 || history.NextVersion != 2 || history.Current {
		t.Fatal(history)
	}
	testutil.Request(t, c.h, "/api/tasks/1/repeat", c.repeatBody(c.get(1), "deleteFuture", `,"nextId":3,"nextVersion":1`), 409)
	c.rule(c.get(1), "deleteFuture", `,"nextId":3,"nextVersion":2`)
	repeatCount(t, a.db, "deleted_at IS NULL AND status='done'", 1)
	repeatCount(t, a.db, "deleted_at IS NOT NULL", 2)
}

func TestRepeatSkipAndDelete(t *testing.T) {
	a := testApp(t)
	c := newTaskClient(t, a.routes())
	first := taskResponse[apiTask](t, c.h, "", `{"title":"开始","startDate":"2026-12-30"}`)
	c.rule(first, "set", `,"rule":{"unit":"day","interval":1,"mode":"plan","until":"2027-01-01"}`)
	skip := c.rule(c.get(1), "skip", "")
	if !skip.Skipped || skip.Active || skip.NextID != 2 {
		t.Fatal(skip)
	}
	deleted := c.rule(c.get(2), "delete", "")
	if deleted.NextID != 3 || c.get(3).StartDate != "2027-01-01" {
		t.Fatal(deleted)
	}
	c.run("complete", "", c.get(3))
	repeatCount(t, a.db, "1", 3)
	repeatCount(t, a.db, "archived_at IS NOT NULL AND completed_at IS NULL", 1)
	repeatCount(t, a.db, "deleted_at IS NOT NULL AND completed_at IS NULL", 1)
	trash := taskResponse[taskPage](t, c.h, "?scope=trash", "")
	c.run("restore", "", trash.Items...)
	c.run("complete", "", c.get(2))
	c.run("reopen", "", c.get(2))
	repeatCount(t, a.db, "deleted_at IS NULL AND series_id IS NOT NULL", 3)
	c.run("reopen", "", c.get(3))
	c.rule(c.get(3), "stop", "")
	c.run("complete", "", c.get(3))
	repeatCount(t, a.db, "1", 3)
}

func TestRepeatCompletionTimezone(t *testing.T) {
	for _, start := range []string{"2000-01-01", "2099-01-01"} {
		a := testApp(t)
		c := newTaskClient(t, a.routes())
		first := taskResponse[apiTask](t, c.h, "", `{"title":"按完成日","dueTime":"08:00","dueDate":"`+start+`"}`)
		c.rule(first, "set", `,"rule":{"unit":"day","interval":3,"mode":"completion"}`)
		if err := tasks.SetTimezone(a.db, "Pacific/Kiritimati"); err != nil {
			t.Fatal(err)
		}
		if _, err := tasks.MarkByID(a.db, 1, true); err != nil {
			t.Fatal(err)
		}
		loc, err := tasks.Location(a.db)
		if err != nil {
			t.Fatal(err)
		}
		expected := time.Unix(*c.get(1).CompletedAt, 0).In(loc).AddDate(0, 0, 3).Format(time.DateOnly)
		if next := c.get(2); next.DueDate != expected || next.DueTime != "08:00" {
			t.Fatal(expected, next)
		}
	}
}

func TestRepeatRollback(t *testing.T) {
	a := testApp(t)
	c := newTaskClient(t, a.routes())
	first := taskResponse[apiTask](t, c.h, "", `{"title":"原子性","dueDate":"2025-01-01"}`)
	for _, invalid := range []string{
		`{"unit":"week","interval":1,"mode":"plan","weekdays":[1,1]}`,
		`{"unit":"day","interval":0,"mode":"plan"}`,
		`{"unit":"month","interval":1,"mode":"plan","monthDay":32}`,
		`{"unit":"year","interval":1,"mode":"plan","until":"2025-03-01","count":2}`,
	} {
		testutil.Request(t, c.h, "/api/tasks/1/repeat", c.repeatBody(first, "set", `,"rule":`+invalid), 400)
	}
	c.rule(first, "set", dailyRule)
	batchSQL(t, a.db, `INSERT INTO task_alerts(record_id,kind,minutes,fire_at,state)
  VALUES(1,'relative',15,10,'pending'),(1,'fixed',0,20,'pending');
  CREATE TRIGGER fail_repeat BEFORE INSERT ON task_alerts WHEN NEW.record_id<>1 BEGIN SELECT RAISE(ABORT,'test'); END;`)
	c.reject(500, "complete", "", c.get(1))
	repeatCount(t, a.db, "1", 1)
	if c.get(1).CompletedAt != nil || c.get(1).Version != 2 {
		t.Fatal(c.get(1))
	}
	batchSQL(t, a.db, "DROP TRIGGER fail_repeat")
	c.run("complete", "", c.get(1))
	var cnt int
	if err := a.db.QueryRow("SELECT count(*) FROM task_alerts WHERE record_id=2 AND kind='relative' AND minutes=15 AND state='pending'").Scan(&cnt); err != nil || cnt != 1 {
		t.Fatal(cnt, err)
	}
	if c.get(2).AlertCount != 1 {
		t.Fatal(c.get(2))
	}
	batchSQL(t, a.db, "UPDATE task_alerts SET snoozed=1 WHERE record_id=2")
	c.reject(409, "reopen", "", c.get(1))
	repeatCount(t, a.db, "deleted_at IS NULL", 2)
}

func TestRepeatScheduleScope(t *testing.T) {
	a := testApp(t)
	c := newTaskClient(t, a.routes())
	it := taskResponse[apiTask](t, c.h, "", `{"title":"临时改期","startDate":"2025-01-30","startTime":"08:00","dueDate":"2025-01-31","dueTime":"10:30"}`)
	c.rule(it, "set", `,"rule":{"unit":"month","mode":"plan","interval":1}`)
	c.run("complete", "", c.get(1))
	// 二月实例临时挪到三月。只修改系列的截止时刻，不应沿用临时排期。
	taskResponse[apiTask](t, c.h, "/2", `{"version":1,"repeatScope":"one","startDate":"2025-03-01","startTime":"07:30","dueDate":"2025-03-02"}`)
	current := taskResponse[apiTask](t, c.h, "/2", `{"version":2,"repeatScope":"future","dueTime":"11:00"}`)
	if current.StartDate != "2025-03-01" || current.DueDate != "2025-03-02" || current.StartTime != "07:30" || current.DueTime != "11:00" {
		t.Fatal(current)
	}
	c.run("complete", "", current)
	if next := c.get(3); next.StartDate != "2025-03-30" || next.StartTime != "08:00" || next.DueDate != "2025-03-31" || next.DueTime != "11:00" {
		t.Fatal(next)
	}
	// 在三月调整系列起始日时，以当前计划日平移模板，保留新的两天跨度。
	taskResponse[apiTask](t, c.h, "/3", `{"version":1,"repeatScope":"future","startDate":"2025-03-29"}`)
	c.run("complete", "", c.get(3))
	if next := c.get(4); next.StartDate != "2025-04-28" || next.DueDate != "2025-04-30" {
		t.Fatal(next)
	}
}

func TestRepeatInvalidFutureScheduleRollsBack(t *testing.T) {
	a := testApp(t)
	c := newTaskClient(t, a.routes())
	it := taskResponse[apiTask](t, c.h, "", `{"title":"开始日期仅本次","dueDate":"2025-01-31"}`)
	c.rule(it, "set", dailyRule)
	taskResponse[apiTask](t, c.h, "/1", `{"version":2,"repeatScope":"one","startDate":"2025-01-30"}`)
	// 本次存在开始日期，系列没有，不能给后续写入没有日期的时间。
	testutil.Request(t, c.h, "/api/tasks/1", `{"version":3,"repeatScope":"future","startTime":"07:00"}`, 400)
	if got := c.get(1); got.Version != 3 || got.StartTime != "" {
		t.Fatal(got)
	}
	c.run("complete", "", c.get(1))
	if got := c.get(2); got.StartDate != "" || got.DueDate != "2025-02-01" {
		t.Fatal(got)
	}
}

func TestRepeatAnchorAndStop(t *testing.T) {
	a := testApp(t)
	c := newTaskClient(t, a.routes())
	it := taskResponse[apiTask](t, c.h, "", `{"title":"月末","dueDate":"2025-01-31","dueTime":"10:30"}`)
	c.rule(it, "set", `,"rule":{"unit":"month","mode":"plan","interval":1}`)
	c.run("complete", "", c.get(1))
	// 二月只改时钟，三月仍回到月末。
	taskResponse[apiTask](t, c.h, "/2", `{"version":1,"repeatScope":"future","dueTime":"11:00"}`)
	c.run("complete", "", c.get(2))
	if it = c.get(3); it.DueDate != "2025-03-31" || it.DueTime != "11:00" {
		t.Fatal(it)
	}
	state := c.rule(it, "stop", "")
	if state.Active || !state.Current {
		t.Fatal(state)
	}
	c.run("complete", "", c.get(3))
	repeatCount(t, a.db, "1", 3)
	c.run("delete", "", c.get(1), c.get(2), c.get(3))
	trash := taskResponse[taskPage](t, c.h, "?scope=trash", "")
	c.run("empty", `,"confirm":true`, trash.Items...)
	var count int
	if err := a.db.QueryRow("SELECT (SELECT count(*) FROM task_series)+(SELECT count(*) FROM task_occurrences)").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}

func TestRepeatRuleRestart(t *testing.T) {
	a := testApp(t)
	c := newTaskClient(t, a.routes())
	it := taskResponse[apiTask](t, c.h, "", `{"title":"再次设定","dueDate":"2025-01-31"}`)
	c.rule(it, "set", dailyRule)
	c.run("complete", "", c.get(1))
	c.rule(c.get(2), "set", `,"rule":{"unit":"month","mode":"plan","monthDay":31,"interval":1,"count":2}`)
	previous := taskResponse[repetition](t, c.h, "/1/repeat", "")
	if previous.Rule.Unit != "day" {
		t.Fatal(previous)
	}
	c.run("complete", "", c.get(2))
	if c.get(3).DueDate != "2025-03-31" {
		t.Fatal(c.get(3))
	}
	c.rule(c.get(3), "skip", "")
	repeatCount(t, a.db, "1", 3)
	archived := taskResponse[taskPage](t, c.h, "?scope=archived", "")
	if len(archived.Items) != 1 {
		t.Fatal(archived)
	}
	c.run("unarchive", "", archived.Items...)
	if c.get(3).Repeating {
		t.Fatal(c.get(3))
	}
}

func TestRepeatDatabaseRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "repeat.db")
	const body = `{"version":2,"status":"done","requestId":"completion-after-loss"}`
	var completed int64
	for i := 0; i < 2; i++ {
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		c := newTaskClient(t, newApp(db, true).routes())
		if i == 0 {
			task := taskResponse[apiTask](t, c.h, "", `{"title":"关闭后重放","dueDate":"2024-02-29"}`)
			c.rule(task, "set", `,"rule":{"unit":"year","mode":"plan","interval":1}`)
		}
		first := taskResponse[apiTask](t, c.h, "/1", body)
		if first.CompletedAt == nil || first.DueDate != "2024-02-29" || i == 1 && *first.CompletedAt != completed {
			t.Fatal(first)
		}
		completed = *first.CompletedAt
		repeatCount(t, db, "1", 2)
		if next := c.get(2); next.DueDate != "2025-02-28" || !next.Repeating {
			t.Fatal(next)
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
