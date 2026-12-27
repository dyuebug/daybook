package tasks

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"daybook/backend/internal/storage"
)

func alertCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func openAlertDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := storage.Open(path)
	alertCheck(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

func alertTask(t *testing.T, db *sql.DB, clock string) Task {
	t.Helper()
	alertCheck(t, SetTimezone(db, "UTC"))
	value, err := Create(db, Task{Title: "提醒专项", Schedule: Schedule{DueDate: "2028-02-29", DueTime: clock}})
	alertCheck(t, err)
	return value
}

func postAlert(t *testing.T, db *sql.DB, id int64, a alertRequest, want int) alertResult {
	t.Helper()
	if a.Instance == "" {
		a.Instance = storage.Pref(db, "tasks.instance")
	}
	src, err := json.Marshal(a)
	alertCheck(t, err)
	path := "/api/tasks/alerts"
	if id != 0 {
		path = fmt.Sprintf("/api/tasks/%d/alerts", id)
	}
	w := httptest.NewRecorder()
	ServeHTTP(db, w, httptest.NewRequest("POST", path, bytes.NewReader(src)))
	if w.Code != want {
		t.Fatalf("%s %s want %d, got %d %s", path, src, want, w.Code, w.Body.String())
	}
	var result alertResult
	if want == 200 {
		alertCheck(t, json.Unmarshal(w.Body.Bytes(), &result))
		if !result.OK || result.ID == 0 {
			t.Fatal(result)
		}
	}
	return result
}

func readAlerts(t *testing.T, db *sql.DB, id int64, n int) []alertItem {
	t.Helper()
	result, err := alertGet(db, id, false)
	alertCheck(t, err)
	items := result.(alertPage).Items
	if len(items) != n {
		t.Fatalf("want %d alerts, got %+v", n, items)
	}
	return items
}

func TestAlertsSchedule(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	task := alertTask(t, db, "")
	req := alertRequest{RequestID: "r1", Version: task.Version, Action: "add", Kind: "relative", Minutes: 15}
	res := postAlert(t, db, task.ID, req, 200)
	if res.Version != 2 || postAlert(t, db, task.ID, req, 200) != res {
		t.Fatal(res)
	}
	req.Minutes = 30
	postAlert(t, db, task.ID, req, 409)
	req.Minutes = 15
	req.RequestID = "r2"
	postAlert(t, db, task.ID, req, 409)
	req.Version = 2
	postAlert(t, db, task.ID, req, 400)
	fixed := alertRequest{RequestID: "f", Version: 2, Action: "add", Kind: "fixed", Date: "2028-03-01", Time: "12:00"}
	postAlert(t, db, task.ID, fixed, 200)
	check := func(at int64) {
		t.Helper()
		items := readAlerts(t, db, task.ID, 2)
		for _, item := range items {
			if item.Kind == "relative" && item.At != at || item.Kind == "fixed" && item.At != time.Date(2028, 3, 1, 12, 0, 0, 0, time.UTC).Unix() {
				t.Fatal(items)
			}
		}
	}
	check(time.Date(2028, 2, 29, 23, 44, 0, 0, time.UTC).Unix())
	newDay := Schedule{DueDate: "2028-03-02", DueTime: "10:00"}
	updated, err := Update(db, task.ID, 3, Patch{Schedule: &newDay})
	alertCheck(t, err)
	check(time.Date(2028, 3, 2, 9, 45, 0, 0, time.UTC).Unix())
	alertCheck(t, SetTimezone(db, "Asia/Shanghai"))
	at := time.Date(2028, 3, 2, 1, 45, 0, 0, time.UTC)
	check(at.Unix())
	alertCheck(t, DispatchAlerts(db, at.Add(-time.Second)))
	check(at.Unix())
	items := readAlerts(t, db, task.ID, 2)
	if items[0].State != "sent" || items[1].State != "pending" {
		t.Fatal(items)
	}
	updated, err = Update(db, task.ID, updated.Version, Patch{Schedule: &Schedule{}})
	alertCheck(t, err)
	if readAlerts(t, db, 0, 1)[0].Kind != "fixed" {
		t.Fatal("取消截止后不应投递相对提醒")
	}
	req.Version = updated.Version
	postAlert(t, db, task.ID, req, 400)
	updated, err = Update(db, task.ID, updated.Version, Patch{Schedule: &newDay})
	alertCheck(t, err)
	readAlerts(t, db, 0, 2)
	postAlert(t, db, task.ID, alertRequest{Action: "cancel", AlertID: res.ID, Revision: items[1].Revision, RequestID: "stale", Version: updated.Version}, 409)
	item := readAlerts(t, db, task.ID, 2)[1]
	postAlert(t, db, task.ID, alertRequest{Action: "cancel", AlertID: item.ID, Revision: item.Revision, RequestID: "cancel", Version: updated.Version}, 200)
	if readAlerts(t, db, task.ID, 1)[0].Kind != "fixed" {
		t.Fatal("误删固定提醒")
	}
}

func TestAlertsProjectedOrder(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	task := alertTask(t, db, "10:00")
	postAlert(t, db, task.ID, alertRequest{Action: "add", RequestID: "five", Kind: "relative", Minutes: 5, Version: 1}, 200)
	postAlert(t, db, task.ID, alertRequest{Action: "add", RequestID: "thirty", Kind: "relative", Minutes: 30, Version: 2}, 200)
	postAlert(t, db, task.ID, alertRequest{Action: "add", RequestID: "fixed", Kind: "fixed", Date: "2028-03-01", Time: "12:00", Version: 3}, 200)
	day := Schedule{DueDate: "2028-03-02", DueTime: "10:00"}
	updated, err := Update(db, task.ID, 4, Patch{Schedule: &day})
	alertCheck(t, err)
	check := func(id int64) {
		t.Helper()
		items := readAlerts(t, db, id, 3)
		if items[0].Kind != "fixed" || items[1].Minutes != 30 || items[2].Minutes != 5 ||
			items[1].Date != day.DueDate || items[1].Time != "09:30" || items[2].Time != "09:55" {
			t.Errorf("提醒顺序或时间错误 %+v", items)
		}
	}
	check(task.ID)
	check(0)
	done := Done
	updated, err = Update(db, task.ID, updated.Version, Patch{Status: &done})
	alertCheck(t, err)
	check(task.ID)
	todo := Todo
	_, err = Update(db, task.ID, updated.Version, Patch{Status: &todo})
	alertCheck(t, err)
	alertCheck(t, DispatchAlerts(db, time.Date(2028, 3, 1, 11, 0, 0, 0, time.UTC)))
	check(task.ID)
	check(0)
}

func TestAlertsActionArguments(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	task := alertTask(t, db, "10:00")
	created := postAlert(t, db, task.ID, alertRequest{Action: "add", RequestID: "add", Kind: "relative", Version: 1}, 200)
	alertCheck(t, DispatchAlerts(db, time.Date(2028, 2, 29, 10, 0, 0, 0, time.UTC)))
	for _, req := range []alertRequest{
		{Action: "read", Kind: "relative"},
		{Action: "dismiss", Date: "2028-02-29"},
		{Action: "snooze", Minutes: 10, Time: "10:30"},
		{Action: "cancel", Minutes: 5},
	} {
		req.AlertID, req.Version, req.Revision, req.RequestID = created.ID, created.Version, 2, req.Action
		postAlert(t, db, 0, req, 400)
	}
	if item := readAlerts(t, db, 0, 1)[0]; item.Revision != 2 || item.Read || item.State != "sent" {
		t.Fatal(item)
	}
}

func TestAlertsRestartConcurrentRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alerts.db")
	db := openAlertDB(t, path)
	task := alertTask(t, db, "10:30")
	postAlert(t, db, task.ID, alertRequest{Action: "add", RequestID: "due", Kind: "relative", Version: 1}, 200)
	postAlert(t, db, task.ID, alertRequest{Action: "add", RequestID: "expired", Kind: "relative", Version: 2, Minutes: 1441}, 200)
	alertCheck(t, db.Close())
	db = openAlertDB(t, path)
	due := time.Date(2028, 2, 29, 10, 30, 0, 0, time.UTC)
	_, err := db.Exec(`CREATE TRIGGER inject BEFORE UPDATE ON task_alerts WHEN NEW.state='sent'
      BEGIN SELECT RAISE(ABORT,'injected'); END;`)
	alertCheck(t, err)
	if DispatchAlerts(db, due) == nil {
		t.Fatal("写入故障未传播")
	}
	for _, item := range readAlerts(t, db, 0, 2) {
		if item.State != "pending" {
			t.Fatal(item)
		}
	}
	_, err = db.Exec("DROP TRIGGER inject")
	alertCheck(t, err)
	errs := make(chan error, 8)
	for range cap(errs) {
		go func() { errs <- DispatchAlerts(db, due) }()
	}
	for range cap(errs) {
		alertCheck(t, <-errs)
	}
	items := readAlerts(t, db, 0, 2)
	if items[0].State != "sent" || items[0].Revision != 2 || items[0].SentAt != due.Unix() ||
		items[1].State != "failed" || items[1].Reason == "" {
		t.Fatal(items)
	}
	read := alertRequest{RequestID: "read", Action: "read", Version: 3, Revision: 2, AlertID: items[0].ID}
	postAlert(t, db, 0, read, 200)
	if !readAlerts(t, db, 0, 2)[0].Read {
		t.Fatal("已读未生效")
	}
	snooze := alertRequest{RequestID: "delay", Action: "snooze", Minutes: 5, Version: 3, Revision: 3, AlertID: items[0].ID}
	postAlert(t, db, 0, snooze, 200)
	postAlert(t, db, 0, snooze, 200)
	again := readAlerts(t, db, 0, 2)[1]
	if again.State != "pending" || !again.Snoozed || again.Read || again.Revision != 4 || again.At < time.Now().Unix()+290 {
		t.Fatal(again)
	}
	alertCheck(t, DispatchAlerts(db, time.Unix(again.At, 0)))
	again = readAlerts(t, db, 0, 2)[0]
	if again.State != "sent" || again.SentAt == items[0].SentAt {
		t.Fatal(again)
	}
	postAlert(t, db, 0, alertRequest{RequestID: "close", Action: "dismiss", Version: 3, Revision: again.Revision, AlertID: again.ID}, 200)
	if readAlerts(t, db, 0, 1)[0].State != "failed" {
		t.Fatal("关闭未生效")
	}
	if !readAlerts(t, db, task.ID, 2)[0].Dismissed {
		t.Fatal("定义丢失")
	}
}

func TestAlertsDSTGap(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	task, err := Create(db, Task{Title: "夏令时", Schedule: Schedule{DueDate: "2028-03-12", DueTime: "02:30"}})
	alertCheck(t, err)
	for i := 0; i < 2; i++ {
		postAlert(t, db, task.ID, alertRequest{Action: "add", RequestID: fmt.Sprintf("dst%d", i), Kind: "relative", Minutes: 5 * i, Version: int64(i + 1)}, 200)
	}
	alertCheck(t, SetTimezone(db, "America/New_York"))
	if item := readAlerts(t, db, 0, 2)[0]; item.State != "pending" || item.Date != "" || item.Reason == "" {
		t.Fatal(item)
	}
	now := time.Date(2028, 3, 12, 2, 30, 0, 0, time.UTC)
	alertCheck(t, DispatchAlerts(db, now))
	item := readAlerts(t, db, 0, 2)[0]
	if item.State != "failed" || item.Reason == "" || item.SentAt != 0 {
		t.Fatal(item)
	}
	postAlert(t, db, 0, alertRequest{Action: "dismiss", RequestID: "dismiss", AlertID: item.ID, Revision: item.Revision, Version: item.Version}, 200)
	alertCheck(t, SetTimezone(db, "UTC"))
	alertCheck(t, DispatchAlerts(db, now))
	if got := readAlerts(t, db, 0, 1)[0]; got.State != "sent" || got.ID == item.ID {
		t.Fatal(got)
	}
	if got := readAlerts(t, db, task.ID, 2)[1]; !got.Dismissed || got.State != "failed" {
		t.Fatal(got)
	}
}

func TestAlertsDSTGapRestore(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	task, err := Create(db, Task{Title: "夏令时归档", Schedule: Schedule{DueDate: "2028-03-12", DueTime: "02:30"}})
	alertCheck(t, err)
	postAlert(t, db, task.ID, alertRequest{Action: "add", RequestID: "dst", Kind: "relative", Version: 1}, 200)
	alertCheck(t, SetTimezone(db, "America/New_York"))
	now := time.Date(2028, 3, 12, 2, 30, 0, 0, time.UTC)
	alertCheck(t, DispatchAlerts(db, now))
	if item := readAlerts(t, db, 0, 1)[0]; item.State != "failed" {
		t.Fatal(item)
	}
	_, err = db.Exec("UPDATE task_meta SET archived_at=123 WHERE record_id=?", task.ID)
	alertCheck(t, err)
	_, err = db.Exec(`CREATE TEMP TRIGGER reject_pause BEFORE UPDATE ON task_alerts
		WHEN NEW.state='cancelled' BEGIN SELECT RAISE(ABORT,'pause failed'); END;`)
	alertCheck(t, err)
	if SetTimezone(db, "UTC") == nil || storage.Pref(db, "tasks.timezone") != "America/New_York" {
		t.Fatal("暂停失败时应回滚时区变更")
	}
	_, err = db.Exec("DROP TRIGGER reject_pause")
	alertCheck(t, err)
	alertCheck(t, SetTimezone(db, "UTC"))
	alertCheck(t, DispatchAlerts(db, now))
	readAlerts(t, db, 0, 0)
	_, err = db.Exec("UPDATE task_meta SET archived_at=NULL WHERE record_id=?", task.ID)
	alertCheck(t, err)
	alertCheck(t, DispatchAlerts(db, now))
	if item := readAlerts(t, db, 0, 1)[0]; item.State != "sent" || item.At != now.Unix() {
		t.Fatal(item)
	}
}

func TestAlertsLifecycle(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	task := alertTask(t, db, "10:30")
	postAlert(t, db, task.ID, alertRequest{Action: "add", RequestID: "due", Kind: "relative", Version: 1}, 200)
	postAlert(t, db, task.ID, alertRequest{Action: "add", RequestID: "fixed", Kind: "fixed", Date: "2028-02-29", Time: "12:30", Version: 2}, 200)
	deleted, err := SoftDelete(db, task.ID, 3)
	alertCheck(t, err)
	readAlerts(t, db, 0, 0)
	at := time.Date(2028, 2, 29, 13, 0, 0, 0, time.UTC)
	alertCheck(t, DispatchAlerts(db, at))
	check := func(want string) {
		t.Helper()
		for _, item := range readAlerts(t, db, task.ID, 2) {
			if item.State != want {
				t.Fatal(item)
			}
		}
	}
	check("cancelled")
	task, err = Restore(db, task.ID, deleted.Version)
	alertCheck(t, err)
	check("pending")
	_, err = db.Exec("UPDATE task_meta SET archived_at=123")
	alertCheck(t, err)
	check("cancelled")
	_, err = db.Exec("UPDATE task_meta SET archived_at=NULL")
	alertCheck(t, err)
	check("pending")
	status := Done
	task, err = Update(db, task.ID, task.Version, Patch{Status: &status})
	alertCheck(t, err)
	check("cancelled")
	next, err := Create(db, Task{Title: "继承相对提醒", Schedule: Schedule{DueDate: "2028-03-01", DueTime: "12:30"}})
	alertCheck(t, err)
	_, err = transaction(db, func(tx *sql.Tx) (int, error) { return 0, cloneAlerts(tx, task.ID, next.ID) })
	alertCheck(t, err)
	if item := readAlerts(t, db, 0, 1)[0]; item.TaskID != next.ID || item.Kind != "relative" || item.Date != "2028-03-01" {
		t.Fatal(item)
	}
	status = Todo
	task, err = Update(db, task.ID, task.Version, Patch{Status: &status})
	alertCheck(t, err)
	check("pending")
	alertCheck(t, DispatchAlerts(db, at))
	check("sent")
	status = Done
	task, err = Update(db, task.ID, task.Version, Patch{Status: &status})
	alertCheck(t, err)
	readAlerts(t, db, 0, 1)
	status = Todo
	_, err = Update(db, task.ID, task.Version, Patch{Status: &status})
	alertCheck(t, err)
	alertCheck(t, DispatchAlerts(db, at.Add(time.Minute)))
	for _, item := range readAlerts(t, db, task.ID, 2) {
		if item.SentAt != at.Unix() {
			t.Fatal("已发送的提醒被重复入箱", item)
		}
	}
}
