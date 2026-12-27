package tasks

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"daybook/backend/internal/storage"
)

func layoutCall(t *testing.T, db *sql.DB, query string, body any, status int) layoutResponse {
	t.Helper()
	method := "GET"
	if body != nil {
		method = "POST"
	}
	data, err := json.Marshal(body)
	alertCheck(t, err)
	w := httptest.NewRecorder()
	ServeHTTP(db, w, httptest.NewRequest(method, "/api/tasks/layout"+query, bytes.NewReader(data)))
	if w.Code != status {
		t.Fatalf("want %d got %d %s", status, w.Code, w.Body.String()[:min(300, w.Body.Len())])
	}
	var out layoutResponse
	if w.Code == 200 {
		alertCheck(t, json.Unmarshal(w.Body.Bytes(), &out))
		if out.Instance == "" || len(out.Orders) != 4 {
			t.Fatalf("missing instance or orders %v", out)
		}
		for _, mode := range []string{"matrix", "status", "priority", "section"} {
			if out.Orders[mode] == nil {
				t.Fatalf("missing order for %s", mode)
			}
		}
	}
	return out
}

func TestLayoutRulesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "layout.db")
	db := openAlertDB(t, path)
	initial := layoutCall(t, db, "", nil, 200)
	r := initial.Rules
	if initial.Version != 0 || !slices.Equal(r.Important, []int{2, 3}) || r.UrgentDays != 1 ||
		!*r.IncludeUndated || *r.IncludeDone || *r.ListID != 0 || *r.TagID != 0 || storage.Pref(db, "tasks.layout") != "" {
		t.Fatal(initial)
	}
	list, err := CreateList(db, TaskList{Name: "研究"})
	alertCheck(t, err)
	tag, err := CreateTag(db, Tag{Name: "阅读"})
	alertCheck(t, err)
	r.Important, r.UrgentDays = []int{0, 1, 3}, 7
	*r.IncludeDone, *r.IncludeUndated = true, false
	*r.ListID, *r.TagID = list.ID, tag.ID
	req := layoutRequest{Version: &initial.Version, Instance: initial.Instance, RequestID: "layout-rules", Rules: &r}
	saved := layoutCall(t, db, "", req, 200)
	if saved.Version != 1 || !reflect.DeepEqual(r, saved.Rules) {
		t.Fatal(saved)
	}
	alertCheck(t, db.Close())
	db = openAlertDB(t, path)
	if got := layoutCall(t, db, "?instance="+initial.Instance, nil, 200); !reflect.DeepEqual(got, saved) {
		t.Fatal(got)
	}
	if got := layoutCall(t, db, "", req, 200); !reflect.DeepEqual(got, saved) {
		t.Fatal("retry changed saved version")
	}
	r.UrgentDays = 1
	layoutCall(t, db, "", req, 409)
	req.RequestID = "stale-version"
	layoutCall(t, db, "", req, 409)
	req.Version = &saved.Version
	_, err = db.Exec("UPDATE task_lists SET archived_at=1 WHERE id=?", list.ID)
	alertCheck(t, err)
	layoutCall(t, db, "", req, 400)
	_, err = db.Exec("DELETE FROM task_tags WHERE id=?", tag.ID)
	alertCheck(t, err)
	*r.ListID = 0
	layoutCall(t, db, "", req, 400)
	// 失效条件仍按原 ID 匹配空集，不能隐式扩大范围。
	if got := layoutCall(t, db, "", nil, 200); !reflect.DeepEqual(got, saved) {
		t.Fatal(got)
	}
}

func TestLayoutOrderPreservesHiddenTasks(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	state := layoutCall(t, db, "", nil, 200)
	var refs []taskRef
	for i := 1; i <= 4; i++ {
		item, err := Create(db, Task{Title: fmt.Sprint(i)})
		alertCheck(t, err)
		refs = append(refs, taskRef{ID: item.ID, Version: item.Version})
	}
	a, b, c, d := refs[0], refs[1], refs[2], refs[3]
	version := state.Version
	req := layoutRequest{Instance: state.Instance, RequestID: "layout-sort", Version: &version, Mode: "status", Items: []taskRef{d, a}}
	state = layoutCall(t, db, "", req, 200)
	if !slices.Equal(state.Orders["status"], []int64{d.ID, b.ID, c.ID, a.ID}) {
		t.Fatal(state)
	}
	layoutCall(t, db, "", req, 200)
	first := req
	initialVersion := version
	first.Version = &initialVersion
	version = state.Version
	req.Mode, req.RequestID, req.Items = "matrix", "layout-matrix", []taskRef{c, a}
	state = layoutCall(t, db, "", req, 200)
	// 已成功的旧请求延迟重放时，不得回滚后续保存的布局。
	layoutCall(t, db, "", first, 409)
	if got := layoutCall(t, db, "", nil, 200); !reflect.DeepEqual(got, state) {
		t.Fatal("旧请求覆盖了新布局")
	}
	if !slices.Equal(state.Orders["matrix"], []int64{c.ID, b.ID, a.ID, d.ID}) ||
		!slices.Equal(state.Orders["status"], []int64{d.ID, b.ID, c.ID, a.ID}) {
		t.Fatal(state)
	}
	item, err := Create(db, Task{Title: "新任务"})
	alertCheck(t, err)
	version = state.Version
	req.Mode, req.RequestID, req.Items = "status", "layout-again", []taskRef{{ID: item.ID, Version: item.Version}, b}
	state = layoutCall(t, db, "", req, 200)
	if !slices.Equal(state.Orders["status"], []int64{d.ID, item.ID, c.ID, a.ID, b.ID}) {
		t.Fatal(state)
	}
	for _, ref := range refs {
		got, err := Get(db, ref.ID)
		alertCheck(t, err)
		if got.Version != ref.Version || got.SortOrder != ref.ID {
			t.Fatalf("修改了任务版本或列表顺序 %v", got)
		}
	}
	version = state.Version
	req.RequestID = "reject"
	req.Items = []taskRef{a, a}
	layoutCall(t, db, "", req, 400)
	req.Items = []taskRef{a, {ID: b.ID, Version: b.Version + 1}}
	layoutCall(t, db, "", req, 409)
	_, err = SoftDelete(db, b.ID, b.Version)
	alertCheck(t, err)
	req.Items = []taskRef{a, b}
	req.Items[1].Version++
	layoutCall(t, db, "", req, 409)
	_, err = db.Exec("UPDATE task_meta SET archived_at=1 WHERE record_id=?", d.ID)
	alertCheck(t, err)
	req.Items = []taskRef{a, d}
	layoutCall(t, db, "", req, 409)
	if got := layoutCall(t, db, "", nil, 200); !reflect.DeepEqual(got, state) {
		t.Fatal(got)
	}
}

func TestLayoutValidationAndRollback(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	state := layoutCall(t, db, "", nil, 200)
	for _, query := range []string{"?instance=", "?instance=x&instance=y", "?wrong=1"} {
		layoutCall(t, db, query, nil, 400)
	}
	layoutCall(t, db, "?instance=other", nil, 409)
	r := state.Rules
	req := layoutRequest{Version: &state.Version, Instance: state.Instance, RequestID: "validation", Rules: &r}
	for _, bad := range [][]int{nil, {-1}, {4}, {0, 0}} {
		r.Important = bad
		layoutCall(t, db, "", req, 400)
	}
	r.Important = []int{}
	for _, days := range []int{-1, 0, 366} {
		r.UrgentDays = days
		layoutCall(t, db, "", req, 400)
	}
	r.UrgentDays = 365
	req.Mode = "status"
	layoutCall(t, db, "", req, 400)
	req.Mode = ""
	req.Instance = "other"
	layoutCall(t, db, "", req, 409)
	req.Instance = state.Instance
	_, err := db.Exec("CREATE TRIGGER reject_layout BEFORE INSERT ON task_requests BEGIN SELECT RAISE(ABORT,'test'); END")
	alertCheck(t, err)
	layoutCall(t, db, "", req, 500)
	if storage.Pref(db, "tasks.layout") != "" {
		t.Fatal("凭证写入失败时未回滚设置")
	}
	_, err = db.Exec("DROP TRIGGER reject_layout")
	alertCheck(t, err)
	saved := layoutCall(t, db, "", req, 200)
	if saved.Rules.Important == nil || len(saved.Rules.Important) != 0 {
		t.Fatal(saved)
	}
}

func TestLayoutRejectsNullPriority(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	state := layoutCall(t, db, "", nil, 200)
	rules := map[string]any{
		"important": []any{nil, 2}, "urgentDays": 1,
		"includeUndated": true, "includeDone": false, "listId": 0, "tagId": 0,
	}
	req := map[string]any{"version": state.Version, "instance": state.Instance, "requestId": "null-priority", "rules": rules}
	layoutCall(t, db, "", req, 400)
	if got := layoutCall(t, db, "", nil, 200); !reflect.DeepEqual(got, state) {
		t.Fatal("非法输入修改了象限规则")
	}
	rules["important"] = []int{0, 2}
	if got := layoutCall(t, db, "", req, 200); !slices.Equal(got.Rules.Important, []int{0, 2}) {
		t.Fatal("未能区分无优先级和空值")
	}
}

func TestLayoutLargeOrder(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	const count = 10000
	_, err := db.Exec(`WITH RECURSIVE seq(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM seq WHERE x<?)
		INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
		SELECT 'task',x,'','','','',0,0,0,0,0,1 FROM seq`, count)
	alertCheck(t, err)
	state := layoutCall(t, db, "", nil, 200)
	req := layoutRequest{Version: &state.Version, Instance: state.Instance, RequestID: "large", Mode: "priority", Items: make([]taskRef, count)}
	for i := range req.Items {
		req.Items[i] = taskRef{ID: int64(count - i), Version: 1}
	}
	raw, err := json.Marshal(req)
	alertCheck(t, err)
	if len(raw) <= 128<<10 {
		t.Fatal("未覆盖大请求体")
	}
	// 任务数量和请求体字节数各自设限。失败请求不能消耗版本号或请求号。
	tooMany := req
	tooMany.Items = append(req.Items, taskRef{ID: count + 1, Version: 1})
	layoutCall(t, db, "", tooMany, 400)
	w := httptest.NewRecorder()
	body := append(raw, bytes.Repeat([]byte{' '}, (1<<20)+1-len(raw))...)
	ServeHTTP(db, w, httptest.NewRequest("POST", "/api/tasks/layout", bytes.NewReader(body)))
	if w.Code != 400 {
		t.Fatalf("超出 1 MiB 的请求应拒绝，实际 HTTP %d", w.Code)
	}
	out := layoutCall(t, db, "", req, 200)
	if order := out.Orders["priority"]; len(order) != count || order[0] != count || order[count-1] != 1 {
		t.Fatal("large order lost")
	}
}

func TestLayoutConcurrentEditors(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	state := layoutCall(t, db, "", nil, 200)
	outcomes := make(chan int, 2)
	for _, days := range []int{3, 7} {
		rules := state.Rules
		rules.UrgentDays = days
		req := layoutRequest{Instance: state.Instance, Version: &state.Version, RequestID: fmt.Sprintf("window-%d", days), Rules: &rules}
		body, err := json.Marshal(req)
		alertCheck(t, err)
		go func() {
			w := httptest.NewRecorder()
			ServeHTTP(db, w, httptest.NewRequest("POST", "/api/tasks/layout", bytes.NewReader(body)))
			outcomes <- w.Code
		}()
	}
	codes := []int{<-outcomes, <-outcomes}
	slices.Sort(codes)
	saved := layoutCall(t, db, "", nil, 200)
	var receipts int
	alertCheck(t, db.QueryRow("SELECT count(*) FROM task_requests WHERE request_id LIKE 'window-%'").Scan(&receipts))
	if !slices.Equal(codes, []int{200, 409}) || saved.Version != 1 || receipts != 1 ||
		(saved.Rules.UrgentDays != 3 && saved.Rules.UrgentDays != 7) {
		t.Fatalf("并发写入结果 %v，版本 %d，凭证 %d", codes, saved.Version, receipts)
	}
}
