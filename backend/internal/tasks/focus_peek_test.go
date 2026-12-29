package tasks

import (
	"errors"
	"testing"
	"time"
)

func TestHomeFocusPeekReadOnly(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC)
	idle := focusRead(t, db, now, "")
	q := "?peek=1&instance=" + idle.Instance
	value, err := focusCall(db, now, q, nil)
	alertCheck(t, err)
	if idleView := value.(focusSnapshot); idleView.Active != nil || idleView.Settings != idle.Settings || idleView.Instance != idle.Instance {
		t.Fatal(idleView)
	}
	started := focusWrite(t, db, now, idle, focusCommand{Action: "start", Mode: "pomodoro", Minutes: 1})
	due := now.Add(time.Minute)
	for _, bad := range []string{"?peek=1", q + "&offset=1", q + "&peek=1", q + "&instance=1", "?peek=2&instance=" + idle.Instance} {
		if _, err := focusCall(db, due, bad, nil); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid query %s: %v", bad, err)
		}
	}
	if _, err := focusCall(db, due, q, &focusCommand{Action: "pause"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := focusCall(db, due, "?peek=1&instance=other", nil); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	for range 2 {
		value, err := focusCall(db, due, q, nil)
		alertCheck(t, err)
		view := value.(focusSnapshot)
		if view.Now != due.Unix() || view.Version != started.Version || view.Active == nil || *view.Active != *started.Active {
			t.Fatalf("首页读取改变专注状态: %+v", view)
		}
	}
	if normal := focusRead(t, db, due, ""); normal.Version <= started.Version || len(normal.Records) != 1 {
		t.Fatal("原专注接口没有正常结算", normal)
	}
}

func TestHomeFocusStartWithPeekVersion(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC)
	task, err := Create(db, Task{Title: "重点事项"})
	alertCheck(t, err)
	instance, err := instanceID(db)
	alertCheck(t, err)
	q := "?peek=1&instance=" + instance
	value, err := focusCall(db, now, q, nil)
	alertCheck(t, err)
	idle := value.(focusSnapshot)
	start := focusCommand{Instance: instance, Version: &idle.Version, Action: "start", Mode: "pomodoro",
		TaskID: task.ID, RequestID: "home.focus.start"}
	for range 2 {
		_, err := focusCall(db, now, "", &start)
		alertCheck(t, err)
	}
	start.Instance = "other"
	if _, err := focusCall(db, now, "", &start); !errors.Is(err, ErrConflict) {
		t.Fatal("错误实例未拒绝", err)
	}
	start.Instance, start.RequestID = instance, "home.focus.stale"
	if _, err := focusCall(db, now, "", &start); !errors.Is(err, ErrConflict) {
		t.Fatal("过期版本未拒绝", err)
	}
	var count int
	alertCheck(t, db.QueryRow("SELECT count(*) FROM focus_sessions").Scan(&count))
	value, err = focusCall(db, now, q, nil)
	alertCheck(t, err)
	state := value.(focusSnapshot)
	if count != 1 || state.Version != idle.Version+1 || state.Active == nil || state.Active.TaskID != task.ID ||
		state.Active.Title != task.Title || state.Active.Planned != idle.Settings.Work*60 {
		t.Fatalf("错误的重点任务会话: %+v", state)
	}
}
