package backend

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

type batchReply struct {
	Items     []apiTask
	Removed   []int64
	UndoToken string
}

type taskClient struct {
	t        *testing.T
	h        http.Handler
	instance string
	n        int
}

func newTaskClient(t *testing.T, h http.Handler) *taskClient {
	return &taskClient{t: t, h: h, instance: taskResponse[taskPage](t, h, "", "").Instance}
}

func (c *taskClient) payload(action, extra string, items ...apiTask) string {
	c.n++
	refs := make([]map[string]int64, len(items))
	for i, it := range items {
		refs[i] = map[string]int64{"id": it.ID, "version": it.Version}
	}
	b, _ := json.Marshal(refs)
	return fmt.Sprintf(`{"instance":"%s","requestId":"batch-%d","action":"%s","items":%s%s}`, c.instance, c.n, action, b, extra)
}
func (c *taskClient) run(action, extra string, items ...apiTask) batchReply {
	c.t.Helper()
	o := taskResponse[batchReply](c.t, c.h, "/batch", c.payload(action, extra, items...))
	if o.Items == nil || o.Removed == nil {
		c.t.Fatal(o)
	}
	return o
}

func (c *taskClient) reject(code int, action, extra string, items ...apiTask) {
	c.t.Helper()
	testutil.Request(c.t, c.h, "/api/tasks/batch", c.payload(action, extra, items...), code)
}

func (c *taskClient) get(id int64) apiTask {
	c.t.Helper()
	return taskResponse[apiTask](c.t, c.h, fmt.Sprintf("/%d", id), "")
}

func (c *taskClient) undo(token string) batchReply {
	c.t.Helper()
	if token == "" {
		c.t.Fatal("缺少撤销令牌")
	}
	return c.run("undo", `,"undoToken":"`+token+`"`)
}

func batchSQL(t *testing.T, db *sql.DB, q string) {
	t.Helper()
	if _, err := db.Exec(q); err != nil {
		t.Fatal(err)
	}
}

func TestBatchLargeSelection(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	c := newTaskClient(t, h)
	batchSQL(t, a.db, `WITH RECURSIVE x(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM x WHERE i<6000)
		INSERT INTO records SELECT i,'task','任务'||i,'','','','',0,0,0,0,0,123 FROM x`)
	items := make([]apiTask, 6000)
	for i := range items {
		items[i].ID = int64(i + 1)
		items[i].Version = 1
	}
	body := c.payload("complete", "", items...)
	if len(body) <= 128<<10 {
		t.Fatal("未覆盖超出默认限制的请求")
	}
	out := taskResponse[batchReply](t, h, "/batch", body)
	if len(out.Items) != len(items) || out.Items[len(items)-1].Status != "done" {
		t.Fatal(len(out.Items))
	}
	if restored := c.undo(out.UndoToken); len(restored.Items) != len(items) || restored.Items[len(items)-1].Status != "todo" {
		t.Fatal("大批量撤销失败")
	}
}

func TestBatchChildrenAndTrash(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	c := newTaskClient(t, h)
	taskResponse[tasks.TaskList](t, h, "/lists", `{"name":"学习"}`)
	p := taskResponse[apiTask](t, h, "", `{"title":"阅读","listId":2}`)
	s1 := taskResponse[apiTask](t, h, "", `{"title":"开头","parentId":1}`)
	s2 := taskResponse[apiTask](t, h, "", `{"title":"中间","parentId":1,"status":"done"}`)
	s3 := taskResponse[apiTask](t, h, "", `{"title":"结尾","parentId":1}`)
	if s1.ParentID != p.ID || s1.ListID != 2 || c.get(p.ID).ChildCount != 3 || c.get(p.ID).ChildDone != 1 {
		t.Fatal(s1)
	}
	for _, bad := range []string{`{"title":"嵌套","parentId":2}`, `{"title":"自己","parentId":5}`, `{"title":"无效","parentId":-1}`, `{"title":"清单不一致","parentId":1,"listId":1}`} {
		testutil.Request(t, h, "/api/tasks", bad, 400)
	}
	testutil.Request(t, h, "/api/tasks/1", `{"version":1,"parentId":2}`, 400)
	testutil.Request(t, h, "/api/tasks/1/delete", `{"version":1}`, 409)
	c.reject(409, "delete", "", p, s1)
	s1 = c.run("delete", "", s1).Items[0]
	deleted := c.run("delete", "", p, s2, s3)
	if len(deleted.Items) != 3 || len(taskResponse[taskPage](t, h, "?scope=trash", "").Items) != 4 || len(taskResponse[taskPage](t, h, "", "").Items) != 0 {
		t.Fatal(deleted)
	}
	p, s2, s3 = deleted.Items[0], deleted.Items[1], deleted.Items[2]
	// 单独恢复并再次删除，即便时间戳相同，也不应随父项恢复。
	s3 = c.run("restore", "", s3).Items[0]
	s3 = taskResponse[apiTask](t, h, "/4", `{"version":3,"title":"单独恢复后可编辑"}`)
	s3 = c.run("delete", "", s3).Items[0]
	c.reject(409, "undo", `,"undoToken":"`+deleted.UndoToken+`"`)
	batchSQL(t, a.db, "UPDATE task_lists SET archived_at=1 WHERE id=2")
	restored := c.run("restore", "", p)
	if len(restored.Items) != 2 || restored.Items[0].ListID != 1 || restored.Items[1].ID != s2.ID || restored.Items[1].ListID != 1 || restored.Items[0].ChildDone != 1 || restored.Items[0].ChildCount != 1 {
		t.Fatal(restored)
	}
	c.reject(400, "empty", "", s1, s3)
	c.reject(409, "empty", `,"confirm":true`, s1)
	c.reject(409, "purge", `,"confirm":true`, restored.Items[0])
	empty := c.run("empty", `,"confirm":true`, s1, s3)
	if len(empty.Removed) != 2 || c.get(p.ID).ChildCount != 1 || len(taskResponse[taskPage](t, h, "?scope=trash", "").Items) != 0 {
		t.Fatal(empty)
	}
}

func TestUndoInArchivedList(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	c := newTaskClient(t, h)
	taskResponse[tasks.TaskList](t, h, "/lists", `{"name":"旧项目"}`)
	p := taskResponse[apiTask](t, h, "", `{"title":"归档清单中的任务","listId":2}`)
	batchSQL(t, a.db, "UPDATE task_lists SET archived_at=1 WHERE id=2")
	changed := c.run("priority", `,"priority":3`, p)
	restored := c.undo(changed.UndoToken).Items[0]
	if restored.Priority != 0 || restored.ListID != 2 {
		t.Fatal(restored)
	}
	moved := c.run("move", `,"listId":1`, restored)
	c.reject(409, "undo", `,"undoToken":"`+moved.UndoToken+`"`)
}

func TestBatchMoveDetectsNewChild(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	c := newTaskClient(t, h)
	taskResponse[tasks.TaskList](t, h, "/lists", `{"name":"新清单"}`)
	p := taskResponse[apiTask](t, h, "", `{"title":"父项"}`)
	s := taskResponse[apiTask](t, h, "", `{"title":"原子项","parentId":1}`)
	// 另一窗口创建子任务不会递增父项版本，旧选择集必须重新确认。
	newChild := taskResponse[apiTask](t, h, "", `{"title":"新子项","parentId":1}`)
	c.reject(409, "move", `,"listId":2`, p, s)
	for _, before := range []apiTask{p, s, newChild} {
		if got := c.get(before.ID); got.ListID != 1 || got.Version != before.Version {
			t.Fatal("旧选择集导致部分移动", got)
		}
	}
	c.run("archive", "", newChild)
	moved := c.run("move", `,"listId":2`, p, s)
	if len(moved.Items) != 2 || moved.Items[0].ListID != 2 || moved.Items[1].ListID != 2 {
		t.Fatal(moved)
	}
}

func TestBatchArchivePurgeAndLinks(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	c := newTaskClient(t, h)
	r := testutil.Save(t, a.db, Record{Title: "父项", Kind: "task", Tag: "历史标签"})
	p := c.get(r.ID)
	s := taskResponse[apiTask](t, h, "", `{"title":"关联","parentId":1}`)
	archive := c.run("archive", "", s)
	if len(taskResponse[taskPage](t, h, "?scope=archived", "").Items) != 1 || archive.Items[0].ArchivedAt == nil || archive.Items[0].DeletedAt != nil || c.get(p.ID).ChildCount != 0 {
		t.Fatal(archive)
	}
	c.reject(409, "complete", "", archive.Items[0])
	p = c.run("delete", "", p).Items[0]
	s = c.run("unarchive", "", archive.Items[0]).Items[0]
	if s.ParentID != p.ID || s.ArchivedAt != nil {
		t.Fatal(s)
	}
	c.reject(400, "purge", "", p)
	batchSQL(t, a.db, `INSERT INTO checks(record,date) VALUES(1,'2025-01-01');
		INSERT INTO deliveries(record,date,time,channel,state) VALUES
			(1,'2025-01-01','12:00','qq','failed'),(2,'2025-01-01','12:00','qq','failed');
		INSERT INTO prefs(key,value) VALUES
			('delivery.error.1.2025-01-01.12:00.qq','父项错误'),
			('delivery.error.2.2025-01-01.12:00.qq','子项错误'),
			('delivery.error.1.2025-01-01.12:00.other','无关联记录')`)
	payload := c.payload("purge", `,"confirm":true`, p)
	for range 2 {
		out := taskResponse[batchReply](t, h, "/batch", payload)
		if len(out.Removed) != 1 || out.Removed[0] != p.ID || len(out.Items) != 1 || out.Items[0].ParentID != 0 || out.Items[0].Version != s.Version+1 {
			t.Fatal(out)
		}
	}
	if storage.Pref(a.db, "delivery.error.1.2025-01-01.12:00.qq") != "" ||
		storage.Pref(a.db, "delivery.error.2.2025-01-01.12:00.qq") != "子项错误" ||
		storage.Pref(a.db, "delivery.error.1.2025-01-01.12:00.other") != "无关联记录" {
		t.Fatal("永久删除只应移除对应投递记录的错误信息")
	}
	var retained int
	if err := a.db.QueryRow("SELECT count(*) FROM deliveries WHERE record=2").Scan(&retained); err != nil || retained != 1 {
		t.Fatal("其他任务的投递记录未保留", retained, err)
	}
	for _, table := range []string{"task_tag_links", "checks", "deliveries WHERE record=1", "pragma_foreign_key_check"} {
		var n int
		if err := a.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != 0 {
			t.Fatal(table, n, err)
		}
	}
	if page := taskResponse[taskPage](t, h, "", ""); len(page.Tags) != 1 || len(page.Items) != 1 || page.Items[0].ID != s.ID {
		t.Fatal(page)
	}
}

func TestBatchUndoAndAtomicity(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	c := newTaskClient(t, h)
	taskResponse[tasks.TaskList](t, h, "/lists", `{"name":"项目"}`)
	p := taskResponse[apiTask](t, h, "", `{"title":"待修改","status":"doing","listId":2,"dueDate":"2028-02-29","dueTime":"10:30","remind":true}`)
	s := taskResponse[apiTask](t, h, "", `{"title":"另一条","startDate":"2028-02-20"}`)
	batchSQL(t, a.db, `INSERT INTO task_sections(list_id,name) VALUES(2,'分组'); UPDATE task_meta SET section_id=1 WHERE record_id=1`)
	c.reject(400, "date", `,"dueDate":"2028-02-01"`, p, s)
	c.reject(400, "priority", `,"priority":6`, p, s)
	c.reject(400, "move", `,"listId":55`, p, s)
	c.reject(400, "complete", "", p, p)
	c.reject(400, "reorder", "", p, s)
	batchSQL(t, a.db, `CREATE TEMP TRIGGER stop_batch BEFORE INSERT ON task_batches BEGIN SELECT RAISE(ABORT,'reject'); END`)
	c.reject(500, "complete", "", p, s)
	batchSQL(t, a.db, "DROP TRIGGER stop_batch")
	if c.get(p.ID).Version != 1 || c.get(p.ID).Status != "doing" {
		t.Fatal(c.get(p.ID))
	}
	done := c.run("complete", "", p, s)
	if done.Items[0].CompletedAt == nil || done.Items[1].Status != tasks.Done {
		t.Fatal(done)
	}
	c.reject(409, "reopen", "", p, done.Items[1])
	if c.get(s.ID).Version != 2 {
		t.Fatal("版本冲突未回滚")
	}
	reopened := c.run("reopen", "", done.Items...)
	redone := c.undo(reopened.UndoToken)
	if *redone.Items[0].CompletedAt != *done.Items[0].CompletedAt {
		t.Fatal(redone)
	}
	moved := c.run("move", `,"listId":1`, redone.Items...)
	if moved.Items[0].SectionID != 0 {
		t.Fatal(moved)
	}
	reverted := c.undo(moved.UndoToken)
	if reverted.Items[0].SectionID != 1 || reverted.Items[0].ListID != 2 {
		t.Fatal(reverted)
	}
	rescheduled := c.run("date", `,"dueDate":"2028-03-01"`, reverted.Items...)
	if rescheduled.Items[0].DueUnix == nil || rescheduled.Items[0].DueTime != "10:30" || !rescheduled.Items[0].Remind || !rescheduled.Items[1].AllDay {
		t.Fatal(rescheduled)
	}
	cleared := c.run("date", `,"dueDate":""`, rescheduled.Items...)
	if cleared.Items[0].DueTime != "" || cleared.Items[0].DueUnix != nil || cleared.Items[0].Remind || cleared.Items[0].AllDay {
		t.Fatal(cleared)
	}
	high := c.run("priority", `,"priority":3`, cleared.Items...)
	changed := taskResponse[apiTask](t, h, "/2", fmt.Sprintf(`{"version":%d,"title":"新标题"}`, high.Items[1].Version))
	c.reject(409, "undo", `,"undoToken":"`+high.UndoToken+`"`)
	if c.get(p.ID).Priority != 3 || c.get(s.ID).Title != changed.Title {
		t.Fatal("过期撤销破坏了后续修改")
	}
	deleted := c.run("delete", "", changed)
	if restored := c.undo(deleted.UndoToken); restored.Items[0].DeletedAt != nil {
		t.Fatal(restored)
	}
	c.reject(409, "undo", `,"undoToken":"`+deleted.UndoToken+`"`)
}

func TestBatchUndoRacesEdit(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	c := newTaskClient(t, h)
	task := taskResponse[apiTask](t, h, "", `{"title":"原题"}`)
	result := c.run("priority", `,"priority":3`, task)
	ready := make(chan struct{})
	codes := make(chan int, 2)
	for path, body := range map[string]string{
		"/api/tasks/1":     `{"version":2,"title":"并发修改"}`,
		"/api/tasks/batch": c.payload("undo", `,"undoToken":"`+result.UndoToken+`"`),
	} {
		go func() {
			r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			r.Host = "127.0.0.1:8765"
			r.Header.Set("X-Daybook", "1")
			w := httptest.NewRecorder()
			<-ready
			h.ServeHTTP(w, r)
			codes <- w.Code
		}()
	}
	close(ready)
	got := map[int]int{}
	for range 2 {
		got[<-codes]++
	}
	final := c.get(task.ID)
	if got[200] != 1 || got[409] != 1 || final.Version != 3 ||
		!(final.Title == "原题" && final.Priority == 0 || final.Title == "并发修改" && final.Priority == 3) {
		t.Fatal(got, final)
	}
}

func TestBatchOrderRestartAndSingleUndo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "order.db")
	for i := 0; i < 2; i++ {
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		h := newApp(db, true).routes()
		c := newTaskClient(t, h)
		if i == 0 {
			p := taskResponse[apiTask](t, h, "", `{"title":"父项","status":"doing"}`)
			s1 := taskResponse[apiTask](t, h, "", `{"title":"子项一","parentId":1}`)
			s2 := taskResponse[apiTask](t, h, "", `{"title":"子项二","parentId":1}`)
			batchSQL(t, db, "UPDATE task_meta SET sort_order=2 WHERE parent_id=1")
			c.reject(400, "reorder", "", p, s2)
			payload := c.payload("reorder", "", s2, s1)
			first := taskResponse[batchReply](t, h, "/batch", payload)
			again := taskResponse[batchReply](t, h, "/batch", payload)
			if first.UndoToken != again.UndoToken || first.Items[0].SortOrder <= first.Items[1].SortOrder {
				t.Fatal(first, again)
			}
			previous := c.undo(again.UndoToken)
			if previous.Items[0].SortOrder != 2 || previous.Items[1].SortOrder != 2 {
				t.Fatal(previous)
			}
			c.run("reorder", "", previous.Items[1], previous.Items[0])
		} else {
			c.n = 100
			page := taskResponse[taskPage](t, h, "", "")
			if page.Items[1].Title != "子项二" || page.Items[2].Title != "子项一" {
				t.Fatal(page)
			}
			type response struct{ UndoToken string }
			const payload = `{"version":1,"body":"保留本次备注","priority":3,"status":"done","requestId":"single-edit"}`
			one := taskResponse[response](t, h, "/1", payload)
			if again := taskResponse[response](t, h, "/1", payload); again != one {
				t.Fatal(one, again)
			}
			p := c.undo(one.UndoToken).Items[0]
			if p.Body != "保留本次备注" || p.Priority != 0 || p.Status != "doing" || p.CompletedAt != nil {
				t.Fatal(p)
			}
			done := c.run("complete", "", p)
			batchSQL(t, db, "UPDATE task_undo SET expires_at=0")
			c.reject(409, "undo", `,"undoToken":"`+done.UndoToken+`"`)
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
