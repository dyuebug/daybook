package reminders

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
)

func TestSiteAlertsWithoutChannels(t *testing.T) {
	svc := testService(t)
	db := svc.DB
	task, err := tasks.Create(db, tasks.Task{Title: "无渠道提醒", Schedule: tasks.Schedule{DueDate: "2028-04-01", DueTime: "14:30"}})
	if err != nil {
		t.Fatal(err)
	}
	instance := storage.Pref(db, "tasks.instance")
	post := func(path, body string) {
		t.Helper()
		w := httptest.NewRecorder()
		tasks.ServeHTTP(db, w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("POST %s %d %s", path, w.Code, w.Body.String())
		}
	}
	for i, mins := range []int{0, 5, 10, 15, 30, 60, 1440} {
		post(fmt.Sprintf("/api/tasks/%d/alerts", task.ID), fmt.Sprintf(
			`{"instance":"%s","requestId":"preset%d","version":%d,"action":"add","kind":"relative","minutes":%d}`,
			instance, mins, i+1, mins))
	}
	var items struct {
		Items []struct{ ID, Revision, Version int64 }
	}
	assertUnread := func(n int) {
		t.Helper()
		w := httptest.NewRecorder()
		tasks.ServeHTTP(db, w, httptest.NewRequest("GET", "/api/tasks/alerts?unread=1", nil))
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &items) != nil || len(items.Items) != n {
			t.Fatalf("未读数量应为 %d, got %s", n, w.Body.String())
		}
	}
	assertUnread(0)
	now := time.Date(2028, 4, 1, 14, 30, 0, 0, time.Local)
	if err = svc.Dispatch(now.Add(-time.Second), nil); err != nil {
		t.Fatal(err)
	}
	assertUnread(6)
	if err = svc.Dispatch(now, nil); err != nil {
		t.Fatal(err)
	}
	assertUnread(7)
	for i, action := range []string{"read", "dismiss"} {
		a := items.Items[0]
		post("/api/tasks/alerts", fmt.Sprintf(
			`{"instance":"%s","requestId":"%s","version":%d,"action":"%s","alertId":%d,"revision":%d}`,
			instance, action, a.Version, action, a.ID, a.Revision))
		assertUnread(6 - i)
	}
	if err = svc.Dispatch(now.Add(time.Minute), nil); err != nil {
		t.Fatal(err)
	}
	assertUnread(5)
}
