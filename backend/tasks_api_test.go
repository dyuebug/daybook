package backend

import (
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

type apiTask struct {
	tasks.Task
	DueUnix *int64 `json:"dueUnix"`
	Overdue bool   `json:"overdue"`
}

type taskPage struct {
	Items                          []apiTask
	Lists                          []tasks.TaskList
	Tags                           []tasks.Tag
	Today, Now, Timezone, Instance string
	NowUnix                        int64
	More                           bool
}

func taskResponse[T any](t *testing.T, h http.Handler, path, body string) T {
	t.Helper()
	w := testutil.Request(t, h, "/api/tasks"+path, body, 200)
	var out T
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("响应必须避免缓存")
	}
	return out
}

func TestTasksAPI(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	if err := tasks.SetTimezone(a.db, "Asia/Shanghai"); err != nil {
		t.Fatal(err)
	}
	page := taskResponse[taskPage](t, h, "", "")
	if len(page.Instance) != 32 || page.Timezone != "Asia/Shanghai" || page.NowUnix <= 0 || len(page.Now) != 5 || !tasks.ValidDate(page.Today) || page.Items == nil || len(page.Items) > 0 || len(page.Lists) != 1 || page.Lists[0].SystemKey != "inbox" || page.Tags == nil {
		t.Fatal(page)
	}
	listBody := fmt.Sprintf(`{"name":"项目","instance":"%s","requestId":"list-1"}`, page.Instance)
	l := taskResponse[tasks.TaskList](t, h, "/lists", listBody)
	again := taskResponse[tasks.TaskList](t, h, "/lists", listBody)
	if l.ID <= 1 || l != again || l.Name != "项目" {
		t.Fatal(l, again)
	}
	initial := taskResponse[apiTask](t, h, "", `{"title":"读书"}`)
	if initial.ID <= 0 || initial.Version != 1 || initial.ListID != 1 || initial.Status != tasks.Todo || initial.ChildCount != 0 || initial.DueUnix != nil || initial.CreatedAt == nil {
		t.Fatal(initial)
	}
	path := fmt.Sprintf("/%d", initial.ID)
	write := fmt.Sprintf(`{"title":" 阅读 ","body":"第一章","listId":%d,"startDate":"2024-02-28","startTime":"23:00","dueDate":"2024-02-29","dueTime":"08:30","priority":3,"status":"doing","estimateMinutes":25,"version":1,"requestId":"test-edit-1","instance":"%s"}`, l.ID, page.Instance)
	changed := taskResponse[apiTask](t, h, path, write)
	if changed.Title != "阅读" || changed.Body != "第一章" || changed.Priority != 3 || changed.ListID != l.ID || changed.EstimateMinutes != 25 || changed.Status != tasks.Doing || changed.Version != 2 || changed.DueUnix == nil || !changed.Overdue || changed.AllDay {
		t.Fatal(changed)
	}
	if replay := taskResponse[apiTask](t, h, path, write); replay.Version != changed.Version {
		t.Fatal(replay)
	}
	testutil.Request(t, h, "/api/tasks"+path, strings.Replace(write, "第一章", "第二章", 1), 409)
	testutil.Request(t, h, "/api/tasks"+path, `{"version":1,"title":"不允许覆盖"}`, 409)
	testutil.Request(t, h, "/api/tasks"+path, `{"version":2,"title":"错误实例","instance":"another"}`, 409)
	testutil.Request(t, h, "/api/tasks"+path, `{"version":2,"dueDate":"2024-02-24"}`, 400)
	single := taskResponse[apiTask](t, h, path, `{"version":2,"dueTime":"09:15"}`)
	testutil.Request(t, h, "/api/tasks"+path, write, 409)
	if single.StartDate != changed.StartDate || single.StartTime != "23:00" || single.DueDate != changed.DueDate || single.DueTime != "09:15" || single.Body != changed.Body {
		t.Fatal(single)
	}
	old := testutil.Request(t, h, "/api/list?day=2024-02-29&kind=task", "", 200).Body.String()
	for _, field := range []string{`"taskVersion":3`, `"tag":"重要"`, `"time":"09:15"`, `"title":"阅读"`} {
		if !strings.Contains(old, field) {
			t.Fatal(old)
		}
	}
	done := taskResponse[apiTask](t, h, path, `{"version":3,"status":"done","allDay":true}`)
	if done.CompletedAt == nil || done.Overdue || done.Status != tasks.Done || !done.AllDay || done.StartTime != "" || done.DueTime != "" || done.StartDate != changed.StartDate {
		t.Fatal(done)
	}
	clone := taskResponse[apiTask](t, h, path+"/copy", `{"version":4,"requestId":"copy1"}`)
	copiedAgain := taskResponse[apiTask](t, h, path+"/copy", `{"requestId":"copy1","version":4}`)
	if clone.ID == done.ID || clone.ID != copiedAgain.ID || clone.Title != "阅读（副本）" || clone.CompletedAt != nil || clone.Status != tasks.Todo || clone.EstimateMinutes != 25 || clone.ListID != l.ID || clone.Schedule != done.Schedule {
		t.Fatal(clone)
	}
	first := taskResponse[taskPage](t, h, "?scope=active&limit=1", "")
	second := taskResponse[taskPage](t, h, "?limit=1&offset=1", "")
	if !first.More || second.More || len(first.Items) != 1 || len(second.Items) != 1 || first.Items[0].ID == second.Items[0].ID {
		t.Fatal(first, second)
	}
	removed := taskResponse[apiTask](t, h, path+"/delete", `{"version":4,"requestId":"del"}`)
	retried := taskResponse[apiTask](t, h, path+"/delete", `{"version":4,"requestId":"del"}`)
	if removed.DeletedAt == nil || removed.Version != 5 || removed.Version != retried.Version {
		t.Fatal(removed, retried)
	}
	testutil.Request(t, h, "/api/tasks"+path, "", 404)
	trash := taskResponse[taskPage](t, h, "?scope=trash", "")
	if len(trash.Items) != 1 || trash.Items[0].ID != initial.ID || trash.Items[0].DeletedAt == nil {
		t.Fatal(trash)
	}
	testutil.Request(t, h, "/api/tasks"+path+"/restore", `{"version":4}`, 409)
	restored := taskResponse[apiTask](t, h, path+"/restore", `{"version":5}`)
	if restored.DeletedAt != nil || restored.CompletedAt == nil || *restored.CompletedAt != *done.CompletedAt || restored.Version != 6 {
		t.Fatal(restored)
	}
	reopened := taskResponse[apiTask](t, h, path, `{"version":6,"status":"todo","body":"","priority":0}`)
	if reopened.CompletedAt != nil || reopened.Body != "" || reopened.Priority != 0 || reopened.Status != tasks.Todo {
		t.Fatal(reopened)
	}
}

func TestTasksAccessAndValidation(t *testing.T) {
	a := testApp(t)
	remote := newApp(a.db, false).routes()
	h := a.routes()
	const base = "/api/tasks"
	testutil.Request(t, remote, base, "", 401)
	testutil.Request(t, remote, base, `{"title":"未配对"}`, 401)
	testutil.Request(t, h, base, `{"title":"无请求头"}`, 403, "X-Daybook", "")
	testutil.Request(t, h, base, "", 403, "Origin", "http://wrong.example")
	auth := "Bearer " + storage.Pref(a.db, "pair")
	w := testutil.Request(t, remote, base, `{"title":"配对编辑","requestId":"unique"}`, 200, "Authorization", auth)
	for _, field := range []string{`"listId":1`, `"estimateMinutes":0`, `"title":"配对编辑"`, `"tagIds":[]`, `"dueDate":""`, `"childDone":0`, `"completedAt":null`} {
		if !strings.Contains(w.Body.String(), field) {
			t.Fatal(w.Body.String())
		}
	}
	for _, p := range []string{"?offset=-1", "?limit=0", "?limit=201", "?limit=2&limit=2", "?scope=bad", "?missing=1"} {
		testutil.Request(t, h, base+p, "", 400)
	}
	for _, b := range []string{`{}`, `{"title":" "}`, `{"title":"错","requestId":"x y"}`, `{"title":"错","id":99}`, `{"title":"错","dueTime":"12:00"}`, `{"title":"错","priority":4}`, `{"title":"错","status":"archived"}`, `{"title":"错","listId":1000}`, `{"title":"错","name":"混用"}`, `{"title":"错","estimateMinutes":-2}`} {
		testutil.Request(t, h, base, b, 400)
	}
	testutil.Request(t, h, base+"/1", `{"title":"缺少版本"}`, 400)
	testutil.Request(t, h, base+"/1", `{"version":1}`, 400)
	testutil.Request(t, h, base+"/1/copy", `{"version":1,"title":"混用"}`, 400)
	testutil.Request(t, h, base+"/1/delete", `{"version":1,"requestId":"unique"}`, 409)
	testutil.Request(t, h, base+"/1/copy", "", 404)
	testutil.Request(t, h, base+"/1/other", `{"version":1}`, 404)
	if p := taskResponse[taskPage](t, h, "", ""); len(p.Items) != 1 || p.Items[0].Version != 1 {
		t.Fatal(p)
	}
}

func TestTaskReadAndScheduleGuards(t *testing.T) {
	h := testApp(t).routes()
	page := taskResponse[taskPage](t, h, "", "")
	created := taskResponse[apiTask](t, h, "", `{"title":"保留排期","dueDate":"2028-02-29","dueTime":"08:30"}`)
	path := fmt.Sprintf("/%d", created.ID)
	base := "/api/tasks" + path
	testutil.Request(t, h, base+"?instance=another", "", 409)
	for _, body := range []string{
		`{"version":1,"allDay":true,"dueTime":"09:30"}`,
		`{"version":1,"allDay":true,"startDate":"2028-02-28","startTime":"09:30"}`,
	} {
		testutil.Request(t, h, base, body, 400)
	}
	// Go 的 GET 路由也接收 HEAD，携带正文时仍须只读。
	r := httptest.NewRequest(http.MethodHead, base+"/delete", strings.NewReader(`{"version":1}`))
	r.Host = "127.0.0.1:8765"
	r.Header.Set("X-Daybook", "1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("HEAD delete = %d", w.Code)
	}
	got := taskResponse[apiTask](t, h, path+"?instance="+page.Instance, "")
	if got.Version != 1 || got.DueTime != "08:30" || got.DeletedAt != nil {
		t.Fatal(got)
	}
}

func TestTasksRequestRestartAndRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "retry.db")
	const create = `{"title":"提交后断线","requestId":"durable-request"}`
	for i := 0; i < 2; i++ {
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		h := newApp(db, true).routes()
		if i == 0 {
			if _, err := db.Exec(`CREATE TEMP TRIGGER reject_request BEFORE INSERT ON task_requests BEGIN SELECT RAISE(ABORT,'retry failure'); END;`); err != nil {
				t.Fatal(err)
			}
			w := testutil.Request(t, h, "/api/tasks", create, 500)
			if strings.Contains(w.Body.String(), "retry failure") || len(taskResponse[taskPage](t, h, "", "").Items) != 0 {
				t.Fatal("凭证写入失败时应回滚且隐藏数据库错误")
			}
			if _, err := db.Exec("DROP TRIGGER reject_request"); err != nil {
				t.Fatal(err)
			}
		}
		created := taskResponse[apiTask](t, h, "", create)
		if created.ID != 1 || len(taskResponse[taskPage](t, h, "", "").Items) != 1 {
			t.Fatal(created)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTasksProgressAndTags(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	parent := testutil.Save(t, a.db, Record{Title: "父任务", Kind: "task", Tag: "书单"})
	for i := 0; i < 3; i++ {
		child, err := tasks.Create(a.db, tasks.Task{Title: "子任务", Status: []string{tasks.Done, tasks.Todo, tasks.Done}[i], ParentID: parent.ID})
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			if _, err := tasks.SoftDelete(a.db, child.ID, child.Version); err != nil {
				t.Fatal(err)
			}
		}
	}
	page := taskResponse[taskPage](t, h, "", "")
	root := taskResponse[apiTask](t, h, fmt.Sprintf("/%d", parent.ID), "")
	if len(page.Tags) != 1 || page.Tags[0].Name != "书单" || len(root.TagIDs) != 1 || root.TagIDs[0] != page.Tags[0].ID || root.ChildDone != 1 || root.ChildCount != 2 {
		t.Fatal(page, root)
	}
}

func TestTaskConcurrentRetry(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	const count = 6
	results := make(chan *httptest.ResponseRecorder, count)
	for range count {
		go func() {
			r := httptest.NewRequest("POST", "/api/tasks", strings.NewReader(`{"title":"只创建一次","requestId":"quick:retry"}`))
			r.Host = "127.0.0.1:8765"
			r.Header.Set("X-Daybook", "1")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			results <- w
		}()
	}
	for range count {
		w := <-results
		var task apiTask
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &task) != nil || task.ID != 1 || task.Version != 1 {
			t.Errorf("重复请求返回错误结果 %d %s", w.Code, w.Body.String())
		}
	}
	if page := taskResponse[taskPage](t, h, "", ""); len(page.Items) != 1 {
		t.Fatal(page)
	}
}
