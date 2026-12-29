package tasks

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"testing"
	"time"
)

type blockClient struct {
	t        *testing.T
	db       *sql.DB
	instance string
}

func newBlockClient(t *testing.T) blockClient {
	t.Helper()
	db := openAlertDB(t, filepath.Join(t.TempDir(), "tasks.db"))
	id, err := instanceID(db)
	alertCheck(t, err)
	return blockClient{t, db, id}
}

func (c blockClient) send(path string, input any) *httptest.ResponseRecorder {
	method := "GET"
	var body bytes.Buffer
	if input != nil {
		method = "POST"
		if err := json.NewEncoder(&body).Encode(input); err != nil {
			panic(err)
		}
	}
	w := httptest.NewRecorder()
	ServeHTTP(c.db, w, httptest.NewRequest(method, "/api/tasks/"+path, &body))
	return w
}

func (c blockClient) check(path string, input any, code int, out any) {
	c.t.Helper()
	w := c.send(path, input)
	if w.Code != code {
		c.t.Fatalf("%s got %d want %d: %s", path, w.Code, code, w.Body.String())
	}
	if out != nil {
		alertCheck(c.t, json.Unmarshal(w.Body.Bytes(), out))
	}
}

func (c blockClient) set(key string, version int64, begin int64) map[string]any {
	return map[string]any{"action": "set", "requestId": key, "instance": c.instance, "version": version,
		"timeBlock": TimeBlock{begin, begin + 3600, "America/New_York"}}
}

func (c blockClient) count(query string, want int) {
	c.t.Helper()
	var n int
	alertCheck(c.t, c.db.QueryRow("SELECT count(*) FROM "+query).Scan(&n))
	if n != want {
		c.t.Fatalf("count %s got %d want %d", query, n, want)
	}
}

func TestTimeBlockLifecycle(t *testing.T) {
	c := newBlockClient(t)
	db := c.db
	alertCheck(t, SetTimezone(db, "Asia/Shanghai"))
	target, err := Create(db, Task{Title: "完成月报", Body: "不应出现在窗口查询中", Priority: 3, Status: Doing, Remind: true, EstimateMinutes: 30,
		Schedule: Schedule{StartDate: "2029-01-04", DueDate: "2029-01-05", DueTime: "17:00"}})
	alertCheck(t, err)
	id := strconv.FormatInt(target.ID, 10)
	path := id + "/time-block"
	alert := postAlert(t, db, target.ID, alertRequest{RequestID: "alert", Version: target.Version, Action: "add", Kind: "relative", Minutes: 15}, 200)
	prior := readAlerts(t, db, target.ID, 1)
	// 纽约上午，上海跨年。整个窗口不含任务的开始日和截止日。
	stamp := time.Date(2028, 12, 31, 15, 30, 0, 0, time.UTC).Unix()
	req := c.set("place", alert.Version, stamp)
	var saved, replay taskView
	c.check(path, req, 200, &saved)
	c.check(path, req, 200, &replay)
	if !reflect.DeepEqual(saved, replay) || saved.TimeBlock == nil || *saved.TimeBlock != req["timeBlock"] || saved.Version != alert.Version+1 ||
		saved.Schedule != target.Schedule || saved.EstimateMinutes != 30 || saved.Status != Doing || saved.CompletedAt != nil || !saved.Remind || saved.UndoToken != "" {
		t.Fatal(saved, replay)
	}
	c.check(path, c.set("place", alert.Version, stamp+60), 409, nil)
	c.check(path, c.set("stale", alert.Version, stamp+60), 409, nil)
	c.count("task_requests WHERE request_id='place'", 1)
	c.count("task_time_blocks", 1)
	c.count("records WHERE kind='task' AND date='2029-01-05' AND time='17:00' AND done=0 AND remind=1", 1)
	c.count("calendar_events", 0)
	for _, q := range []string{"from=2028-12-31&until=2029-01-01", "from=2029-01-01&until=2029-01-02"} {
		page := calendarRequest(t, db, "GET", q, 200)
		if len(page.Items) != 0 || len(page.Blocks) != 1 || page.Blocks[0].BlockStart != "2028-12-31T23:30:00+08:00" ||
			page.Blocks[0].BlockEnd != "2029-01-01T00:30:00+08:00" || page.Blocks[0].Body != "" {
			t.Fatal(page)
		}
	}
	tx, err := db.Begin()
	alertCheck(t, err)
	defer tx.Rollback()
	for _, v := range [][3]int64{{stamp - 60, stamp, 0}, {stamp + 3600, stamp + 3660, 0}, {stamp + 60, stamp + 120, 1}, {stamp + 60, stamp + 60, 0}} {
		items, err := TimeBlocks(context.Background(), tx, v[0], v[1])
		alertCheck(t, err)
		spans, err := TimeBlockSpans(context.Background(), tx, v[0], v[1])
		alertCheck(t, err)
		if int64(len(items)) != v[2] || len(spans) != len(items) || len(items) > 0 && *items[0].TimeBlock != spans[0] {
			t.Fatal(v, items, spans)
		}
	}
	alertCheck(t, tx.Commit())
	var moved taskView
	c.check(path, c.set("move", saved.Version, stamp+7200), 200, &moved)
	if moved.TimeBlock == nil || moved.TimeBlock.StartAt != stamp+7200 || moved.Schedule != target.Schedule || moved.Version != saved.Version+1 {
		t.Fatal(moved)
	}
	var edited taskView
	c.check(id, map[string]any{"instance": c.instance, "requestId": "title", "version": moved.Version, "title": "新标题"}, 200, &edited)
	if !reflect.DeepEqual(edited.TimeBlock, moved.TimeBlock) || edited.Body != target.Body {
		t.Fatal(edited)
	}
	clear := map[string]any{"instance": c.instance, "requestId": "cancel", "version": edited.Version, "action": "clear"}
	for range 2 {
		var result taskView
		c.check(path, clear, 200, &result)
		if result.TimeBlock != nil || result.Version != edited.Version+1 || result.Schedule != target.Schedule || result.Status != Doing || result.Title != "新标题" {
			t.Fatal(result)
		}
	}
	c.check(path, req, 409, nil)
	c.count("task_time_blocks", 0)
	c.count("records WHERE kind='task' AND date='2029-01-05' AND time='17:00' AND done=0 AND remind=1", 1)
	// 提醒接口同时投影所属任务的标题和版本。其余字段包括提醒修订号必须完全一致。
	prior[0].Title, prior[0].Version = "新标题", edited.Version+1
	if !reflect.DeepEqual(prior, readAlerts(t, db, target.ID, 1)) {
		t.Fatal("时间块变化不应改变截止提醒")
	}
}

func TestTimeBlockArchiveAndTimezone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "calendar.db")
	db := openAlertDB(t, dir)
	alertCheck(t, SetTimezone(db, "America/New_York"))
	instance, err := instanceID(db)
	alertCheck(t, err)
	c := blockClient{t, db, instance}
	task, err := Create(db, Task{Title: "回拨夜"})
	alertCheck(t, err)
	path := fmt.Sprintf("%d/time-block", task.ID)
	stamp := time.Date(2028, 11, 5, 5, 30, 0, 0, time.UTC).Unix()
	var placed taskView
	c.check(path, c.set("fold", task.Version, stamp), 200, &placed)
	const dates = "from=2028-11-05&until=2028-11-06"
	page := calendarRequest(t, db, "GET", dates, 200)
	if len(page.Blocks) != 1 || page.Blocks[0].BlockStart != "2028-11-05T01:30:00-04:00" ||
		page.Blocks[0].BlockEnd != "2028-11-05T01:30:00-05:00" || len(page.Items) != 0 {
		t.Fatal(page)
	}
	archived, err := batch(db, batchRequest{Action: "archive", Instance: instance, RequestID: "archive", Items: []taskRef{{task.ID, placed.Version}}}, time.UTC)
	alertCheck(t, err)
	c.check(path, c.set("hidden", archived.Items[0].Version, stamp), 404, nil)
	if page = calendarRequest(t, db, "GET", dates, 200); len(page.Blocks) != 0 {
		t.Fatal(page)
	}
	alertCheck(t, db.Close())
	db = openAlertDB(t, dir)
	alertCheck(t, SetTimezone(db, "UTC"))
	_, err = batch(db, batchRequest{Action: "unarchive", Instance: instance, RequestID: "unarchive", Items: []taskRef{{task.ID, archived.Items[0].Version}}}, time.UTC)
	alertCheck(t, err)
	page = calendarRequest(t, db, "GET", dates, 200)
	if len(page.Blocks) != 1 || page.Blocks[0].BlockStart != "2028-11-05T05:30:00Z" ||
		page.Blocks[0].BlockEnd != "2028-11-05T06:30:00Z" || !reflect.DeepEqual(placed.TimeBlock, page.Blocks[0].TimeBlock) {
		t.Fatal(page)
	}
}

func TestTimeBlockInvalidAndAtomic(t *testing.T) {
	c := newBlockClient(t)
	task, err := Create(c.db, Task{Title: "保护任务"})
	alertCheck(t, err)
	path := fmt.Sprintf("%d/time-block", task.ID)
	c.check(path, nil, 404, nil)
	c.check(path+"?id=2", c.set("invalid", 1, 0), 400, nil)
	for _, key := range []string{"version", "instance", "requestId", "timeBlock", "action"} {
		req := c.set("invalid", 1, 0)
		delete(req, key)
		c.check(path, req, 400, nil)
	}
	for key, value := range map[string]any{"instance": "another", "action": "clear", "title": "别改", "dueDate": "2030-02-28", "repeatScope": "future", "requestId": "!"} {
		req := c.set("invalid", 1, 0)
		req[key] = value
		want := 400
		if key == "instance" {
			want = 409
		}
		c.check(path, req, want, nil)
	}
	for _, v := range []any{
		TimeBlock{120, 120, "UTC"}, TimeBlock{60, 0, "UTC"}, TimeBlock{1, 120, "UTC"}, TimeBlock{0, 60, "Local"},
		TimeBlock{0, 60, "unknown_zone"}, TimeBlock{0, 1 << 60, "UTC"}, map[string]any{"endAt": 60, "timezone": "UTC"},
	} {
		req := c.set("invalid", 1, 0)
		req["timeBlock"] = v
		c.check(path, req, 400, nil)
	}
	_, err = c.db.Exec(`CREATE TRIGGER abort_test BEFORE INSERT ON task_requests BEGIN SELECT RAISE(ABORT,'回执失败'); END;`)
	alertCheck(t, err)
	req := c.set("new", 1, 0)
	c.check(path, req, 500, nil)
	c.count("task_requests", 0)
	c.count("task_time_blocks", 0)
	c.count("task_meta WHERE version=1", 1)
	_, err = c.db.Exec("DROP TRIGGER abort_test")
	alertCheck(t, err)
	c.check(path, req, 200, nil)
	c.count("task_time_blocks", 1)
	c.count("task_meta WHERE version=2", 1)
}

func TestConcurrentTimeBlockWrites(t *testing.T) {
	c := newBlockClient(t)
	target, err := Create(c.db, Task{Title: "并发"})
	alertCheck(t, err)
	path := fmt.Sprintf("%d/time-block", target.ID)
	codes := make(chan int, 2)
	for i := range 2 {
		go func() { codes <- c.send(path, c.set(fmt.Sprint(i), target.Version, int64(i)*60)).Code }()
	}
	got := []int{<-codes, <-codes}
	sort.Ints(got)
	if got[0] != 200 || got[1] != 409 {
		t.Fatal(got)
	}
	c.count("task_time_blocks", 1)
	c.count("task_meta WHERE version=2", 1)
	c.count("task_requests", 1)
}

func TestCalendarPreviewMidnightMarker(t *testing.T) {
	c := newBlockClient(t)
	item, err := Create(c.db, Task{Title: "跨夜", Body: "仅详情可见", Schedule: Schedule{StartDate: "2028-01-01", StartTime: "22:00", DueDate: "2028-01-02", DueTime: "00:00"}})
	alertCheck(t, err)
	item = calendarChange(t, c.db, item, "set", &repeatRule{Mode: "plan", Unit: "week", Interval: 1, Count: 2})
	page := calendarRequest(t, c.db, "GET", "from=2028-01-09&until=2028-01-10", 200)
	if len(page.Previews) != 0 {
		t.Fatal("原日历不应显示零点结束的占用区间")
	}
	tx, err := c.db.Begin()
	alertCheck(t, err)
	defer tx.Rollback()
	now := time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
	marks, err := CalendarPreviews(t.Context(), tx, "2028-01-09", "2028-01-10", now)
	alertCheck(t, err)
	if len(marks) != 1 || marks[0].SourceID != item.ID || marks[0].Ordinal != 2 || marks[0].DueTime != "00:00" || marks[0].Body != "" {
		t.Fatal(marks)
	}
	days, err := CalendarPreviewDays(t.Context(), tx, "2028-01-01", "2029-01-01", now)
	alertCheck(t, err)
	if len(days) != 1 || days["2028-01-09"] != 1 {
		t.Fatal(days)
	}
}

func TestTimeBlockRepeatAndUndo(t *testing.T) {
	c := newBlockClient(t)
	item := alertTask(t, c.db, "17:00")
	item = calendarChange(t, c.db, item, "set", &repeatRule{Mode: "plan", Unit: "day", Interval: 1, Count: 3})
	id := strconv.FormatInt(item.ID, 10)
	var placed taskView
	c.check(id+"/time-block", c.set("place", item.Version, 0), 200, &placed)
	var copied taskView
	c.check(id+"/copy", map[string]any{"instance": c.instance, "requestId": "copy", "version": placed.Version}, 200, &copied)
	if copied.TimeBlock != nil || copied.SeriesID != 0 {
		t.Fatal(copied)
	}
	var completed taskView
	req := map[string]any{"instance": c.instance, "requestId": "done", "version": placed.Version, "status": "done"}
	c.check(id, req, 200, &completed)
	c.check(id, req, 200, nil)
	if completed.UndoToken == "" || completed.Status != Done || !reflect.DeepEqual(placed.TimeBlock, completed.TimeBlock) {
		t.Fatal(completed)
	}
	c.check(id+"/time-block", c.set("past", completed.Version, 60), 409, nil)
	c.count("task_occurrences", 2)
	c.count("task_time_blocks", 1)
	next, err := readRepeat(c.db, item.ID)
	alertCheck(t, err)
	successor, err := Get(c.db, next.NextID)
	alertCheck(t, err)
	if successor.TimeBlock != nil || successor.DueDate != "2028-03-01" || successor.DueTime != "17:00" {
		t.Fatal(successor)
	}
	page := calendarRequest(t, c.db, "GET", "from=2028-02-29&until=2028-03-04", 200)
	if len(page.Previews) != 1 || page.Previews[0].TimeBlock != nil || page.Previews[0].SourceID != successor.ID {
		t.Fatal(page)
	}
	undone, err := batch(c.db, batchRequest{Action: "undo", Instance: c.instance, RequestID: "restore", UndoToken: completed.UndoToken}, time.UTC)
	alertCheck(t, err)
	if len(undone.Items) != 1 || undone.Items[0].Status != Todo || !reflect.DeepEqual(undone.Items[0].TimeBlock, placed.TimeBlock) {
		t.Fatal(undone)
	}
	c.count("task_occurrences", 1)
	req["requestId"] = "redone"
	req["version"] = undone.Items[0].Version
	c.check(id, req, 200, &completed)
	next, err = readRepeat(c.db, item.ID)
	alertCheck(t, err)
	c.check(fmt.Sprintf("%d/time-block", next.NextID), c.set("place-next", next.NextVersion, 3600), 200, nil)
	_, err = batch(c.db, batchRequest{Action: "undo", Instance: c.instance, RequestID: "stale", UndoToken: completed.UndoToken}, time.UTC)
	if !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	c.count("task_occurrences", 2)
	c.count("task_time_blocks", 2)
}

func TestUnscheduledAndChildren(t *testing.T) {
	c := newBlockClient(t)
	list, err := CreateList(c.db, TaskList{Name: "工作"})
	alertCheck(t, err)
	newTask := func(title string, parentID int64, status string) Task {
		task, err := Create(c.db, Task{Title: title, Body: "搜索正文", Priority: 3, ParentID: parentID, ListID: list.ID, Status: status,
			Schedule: Schedule{DueDate: "2029-03-02", DueTime: "17:00"}})
		alertCheck(t, err)
		return task
	}
	parent := newTask("工作报告", 0, Doing)
	sub := newTask("检查资料", parent.ID, Todo)
	_ = newTask("已完成", parent.ID, Done)
	archived := newTask("已归档", parent.ID, Todo)
	removed := newTask("已删除", parent.ID, Todo)
	_, err = c.db.Exec("UPDATE task_meta SET archived_at=unixepoch() WHERE record_id=?", archived.ID)
	alertCheck(t, err)
	_, err = SoftDelete(c.db, removed.ID, removed.Version)
	alertCheck(t, err)
	type result struct {
		Instance, NextCursor, Timezone string
		Items                          []Task
		Lists                          []TaskList
	}
	query := fmt.Sprintf("unscheduled?instance=%s&q=%s&priority=3&listId=%d&limit=1", c.instance, url.QueryEscape("搜索正文"), list.ID)
	var before, after int
	alertCheck(t, c.db.QueryRow("SELECT total_changes()").Scan(&before))
	var page result
	c.check(query, nil, 200, &page)
	if len(page.Items) != 1 || page.Items[0].ID != sub.ID || page.Items[0].Body != "" || page.Items[0].DueTime != "17:00" ||
		page.Instance != c.instance || len(page.Lists) != 2 || page.NextCursor == "" || page.Timezone == "" {
		t.Fatal(page)
	}
	children := fmt.Sprintf("%d/children?instance=%s", parent.ID, c.instance)
	var kids result
	c.check(children, nil, 200, &kids)
	if len(kids.Items) != 2 || kids.Items[0].ID != sub.ID || kids.Items[1].Status != Done || kids.Items[0].Body != "" {
		t.Fatal(kids)
	}
	alertCheck(t, c.db.QueryRow("SELECT total_changes()").Scan(&after))
	if before != after {
		t.Fatalf("读取产生写入 %d", after-before)
	}
	var scheduled taskView
	where := fmt.Sprintf("%d/time-block", sub.ID)
	c.check(where, c.set("sub", sub.Version, 0), 200, &scheduled)
	var more result
	c.check(query+"&cursor="+page.NextCursor, nil, 200, &more)
	if len(more.Items) != 1 || more.Items[0].ID != parent.ID || more.NextCursor != "" {
		t.Fatal(more)
	}
	var active result
	c.check("unscheduled", nil, 200, &active)
	if len(active.Items) != 1 || active.Items[0].ID != parent.ID {
		t.Fatal(active)
	}
	for _, filter := range []string{"priority=0", "listId=1", "q=zzzzz"} {
		var filtered result
		c.check("unscheduled?"+filter, nil, 200, &filtered)
		if len(filtered.Items) > 0 {
			t.Fatal(filtered)
		}
	}
	for _, invalid := range []string{"priority=4", "q=a&q=b", "limit=101", "cursor=abc", "listId=-1", "includeDone=1"} {
		c.check("unscheduled?"+invalid, nil, 400, nil)
	}
	c.check("unscheduled?instance=stale", nil, 409, nil)
	c.check("unscheduled", map[string]any{}, 404, nil)
	c.check(fmt.Sprintf("%d/children?instance=other", parent.ID), nil, 409, nil)
	c.check(fmt.Sprintf("%d/children?instance=%s", removed.ID, c.instance), nil, 404, nil)
	deleted, err := SoftDelete(c.db, sub.ID, scheduled.Version)
	alertCheck(t, err)
	c.check(where, c.set("after-delete", deleted.Version, 0), 404, nil)
	visible := func(n int) {
		page := calendarRequest(t, c.db, "GET", "from=1969-12-31&until=1970-01-02", 200)
		if len(page.Blocks) != n {
			t.Fatal(page)
		}
	}
	visible(0)
	restored, err := Restore(c.db, sub.ID, deleted.Version)
	alertCheck(t, err)
	if !reflect.DeepEqual(restored.TimeBlock, scheduled.TimeBlock) {
		t.Fatal(restored)
	}
	visible(1)
	deleted, err = SoftDelete(c.db, sub.ID, restored.Version)
	alertCheck(t, err)
	_, err = batch(c.db, batchRequest{Action: "purge", Instance: c.instance, RequestID: "purge", Items: []taskRef{{sub.ID, deleted.Version}}, Confirm: true}, time.UTC)
	alertCheck(t, err)
	c.count("task_time_blocks", 0)
}
