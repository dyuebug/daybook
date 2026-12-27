package tasks

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func focusCall(db *sql.DB, now time.Time, query string, cmd *focusCommand) (any, error) {
	method := "GET"
	if cmd != nil {
		method = "POST"
	}
	data, err := json.Marshal(cmd)
	if err != nil {
		return nil, err
	}
	return focusHTTP(db, httptest.NewRecorder(), httptest.NewRequest(method, "/api/tasks/focus"+query, bytes.NewReader(data)), now)
}

func focusRead(t *testing.T, db *sql.DB, now time.Time, query string) focusResult {
	t.Helper()
	out, err := focusCall(db, now, query, nil)
	alertCheck(t, err)
	return out.(focusResult)
}

func focusWrite(t *testing.T, db *sql.DB, now time.Time, prev focusResult, c focusCommand) focusResult {
	t.Helper()
	c.Instance, c.Version, c.RequestID = prev.Instance, &prev.Version, fmt.Sprintf("focus.%d", prev.Version)
	if c.ID == 0 && prev.Active != nil && c.Action != "settings" {
		c.ID = prev.Active.ID
	}
	out, err := focusCall(db, now, "", &c)
	alertCheck(t, err)
	return out.(focusResult)
}

func TestFocusClockPauseAndTaskHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "focus.db")
	db := openAlertDB(t, path)
	loc, err := time.LoadLocation("Asia/Shanghai")
	alertCheck(t, err)
	now := time.Date(2028, 2, 29, 23, 59, 40, 0, loc)
	task, err := Create(db, Task{Title: "复习"})
	alertCheck(t, err)
	state := focusRead(t, db, now, "")
	if state.Active != nil || state.Version != 0 || state.Settings != (focusConfig{25, 5, 15, 4, false}) {
		t.Fatal(state)
	}
	state = focusWrite(t, db, now, state, focusCommand{Action: "start", Mode: "countup", TaskID: task.ID})
	id := state.Active.ID
	state = focusWrite(t, db, now.Add(10*time.Second), state, focusCommand{Action: "pause"})
	if state.TodaySeconds != 10 || state.Active.PausedAt != now.Unix()+10 {
		t.Fatal(state)
	}
	alertCheck(t, db.Close())
	db = openAlertDB(t, path)
	now = now.Add(time.Hour)
	state = focusRead(t, db, now, "")
	if state.TodaySeconds != 0 || state.Active.Elapsed != 10 || state.Active.ID != id || state.Active.State != "paused" {
		t.Fatal(state)
	}
	state = focusWrite(t, db, now, state, focusCommand{Action: "resume"})
	state = focusWrite(t, db, now.Add(70*time.Second), state, focusCommand{Action: "finish", Note: "已完成"})
	if state.Active != nil || state.TodaySeconds != 70 || len(state.Records) != 1 || state.Records[0].Elapsed != 80 ||
		state.Records[0].Note != "已完成" || state.Records[0].Day != "2028-03-01" || state.Recent[0] != task.ID {
		t.Fatal(state)
	}
	totals := func(seconds, count int64) {
		out, err := focusCall(db, now, fmt.Sprintf("?taskId=%d", task.ID), nil)
		alertCheck(t, err)
		stats := out.(map[string]any)
		if stats["totalSeconds"] != seconds || stats["count"] != count {
			t.Fatal(stats)
		}
	}
	totals(80, 1)
	now = now.AddDate(0, 0, 1)
	if len(focusRead(t, db, now, "").Records) != 0 || len(focusRead(t, db, now, "?history=1").Records) != 1 {
		t.Fatal("记录日期范围错误")
	}
	state = focusWrite(t, db, now, state, focusCommand{Action: "note", ID: id, Note: "更新备注"})
	_, err = db.Exec("DELETE FROM records WHERE id=?", task.ID)
	alertCheck(t, err)
	item := focusRead(t, db, now, "?history=1").Records[0]
	if item.TaskID != 0 || item.Title != "复习" || item.Note != "更新备注" {
		t.Fatal(item)
	}
	focusWrite(t, db, now, state, focusCommand{Action: "delete", ID: id})
	if len(focusRead(t, db, now, "?history=1").Records) != 0 {
		t.Fatal("删除后仍可见")
	}
	totals(0, 0)
}

func TestFocusRoundsAndOfflineExpiry(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2028, 2, 29, 10, 0, 0, 0, time.UTC)
	state := focusRead(t, db, now, "")
	for i := 1; i <= 4; i++ {
		state = focusWrite(t, db, now, state, focusCommand{Action: "start", Mode: "pomodoro", Minutes: 1})
		state = focusWrite(t, db, now.Add(10*time.Second), state, focusCommand{Action: "pause"})
		state = focusWrite(t, db, now.Add(30*time.Second), state, focusCommand{Action: "resume"})
		if state.Active.TargetAt != now.Unix()+80 {
			t.Fatal(state)
		}
		now = now.Add(80 * time.Second)
		var wg sync.WaitGroup
		for n := 0; n < 5; n++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := DispatchFocus(db, now); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		state = focusRead(t, db, now, "")
		expected := "short"
		if i == 4 {
			expected = "long"
		}
		if state.Active.Mode != expected || state.Cycle != int64(i%4) || len(state.Records) != i || state.TodaySeconds != int64(60*i) {
			t.Fatal(state)
		}
		state = focusWrite(t, db, now, state, focusCommand{Action: "skip"})
	}
	state = focusWrite(t, db, now, state, focusCommand{Action: "start", Mode: "pomodoro"})
	state = focusRead(t, db, now.Add(5*time.Hour), "")
	if state.Active != nil || state.TodaySeconds != 1740 || len(state.Records) != 5 || state.Records[0].EndedAt != now.Unix()+1500 {
		t.Fatal(state)
	}
	var n int
	alertCheck(t, db.QueryRow("SELECT count(*) FROM focus_sessions").Scan(&n))
	if n != 10 {
		t.Fatal("离线恢复产生多余会话", n)
	}
}

func TestFocusConcurrentAndReplay(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2030, 2, 1, 9, 0, 0, 0, time.UTC)
	state := focusRead(t, db, now, "")
	submit := func(cmd focusCommand, same bool) {
		cmd.Instance, cmd.Version = state.Instance, &state.Version
		results := make(chan error, 6)
		for i := range 6 {
			c := cmd
			if !same {
				c.RequestID += fmt.Sprint(i)
			}
			go func() { _, err := focusCall(db, now, "", &c); results <- err }()
		}
		success := 0
		for range 6 {
			err := <-results
			if err == nil {
				success++
			} else if !errors.Is(err, ErrConflict) {
				t.Fatal(err)
			}
		}
		if (same && success != 6) || (!same && success != 1) {
			t.Fatalf("成功数 %d", success)
		}
	}
	submit(focusCommand{RequestID: "start", Action: "start", Mode: "countup"}, false)
	state = focusRead(t, db, now, "")
	now = now.Add(3 * time.Minute)
	submit(focusCommand{RequestID: "stop", Action: "finish", ID: state.Active.ID}, true)
	state = focusRead(t, db, now, "")
	if state.Version != 2 || len(state.Records) != 1 || state.TodaySeconds != 180 || state.Records[0].Elapsed != 180 {
		t.Fatal(state)
	}
	_, err := focusCall(db, now, "", &focusCommand{Instance: state.Instance, Version: &state.Version, RequestID: "stop", Action: "delete", ID: state.Records[0].ID})
	if !errors.Is(err, ErrConflict) {
		t.Fatal("同号不同参数未拒绝", err)
	}
}

func TestFocusRestartDiscardAndNotice(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Now().Add(-2 * time.Minute)
	state := focusRead(t, db, now, "")
	state = focusWrite(t, db, now, state, focusCommand{Action: "settings", Settings: &focusConfig{1, 2, 3, 1, true}})
	state = focusWrite(t, db, now, state, focusCommand{Action: "start", Mode: "pomodoro"})
	first := state.Active.ID
	now = now.Add(20 * time.Second)
	state = focusWrite(t, db, now, state, focusCommand{Action: "restart"})
	if state.Active.ID == first || state.Active.Elapsed != 0 || state.TodaySeconds != 0 {
		t.Fatal(state)
	}
	now = now.Add(time.Minute)
	state = focusRead(t, db, now, "")
	a, err := FocusNotice(db)
	alertCheck(t, err)
	if a == nil || a.ID != state.Records[0].ID || a.Mode != "pomodoro" || state.Active.Mode != "long" || state.Active.Planned != 180 {
		t.Fatal(a, state)
	}
	state = focusWrite(t, db, now, state, focusCommand{Action: "skip"})
	state = focusWrite(t, db, now, state, focusCommand{Action: "start", Mode: "countup"})
	state = focusWrite(t, db, now.Add(time.Second), state, focusCommand{Action: "discard"})
	if state.Active != nil || len(focusRead(t, db, now.Add(time.Second), "?history=1").Records) != 1 {
		t.Fatal(state)
	}
}

func TestFocusRunningRestartDST(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dst.db")
	db := openAlertDB(t, path)
	loc, err := time.LoadLocation("America/New_York")
	alertCheck(t, err)
	now := time.Date(2028, 3, 12, 1, 50, 0, 0, loc)
	state := focusRead(t, db, now, "")
	if state.DayEnd-state.DayStart != 23*3600 {
		t.Fatal("夏令时自然日长度不正确")
	}
	state = focusWrite(t, db, now, state, focusCommand{Action: "start", Mode: "pomodoro"})
	started := state.Active
	alertCheck(t, db.Close())
	db = openAlertDB(t, path)
	state = focusRead(t, db, now.Add(15*time.Minute), "")
	if *state.Active != *started || state.Active.TargetAt != now.Unix()+1500 {
		t.Fatal(state)
	}
	state = focusRead(t, db, now.Add(25*time.Minute), "")
	if state.TodaySeconds != 1500 || state.Records[0].Clock != "03:15" || state.Active.Mode != "short" {
		t.Fatal(state)
	}
}

func TestFocusRollbackAndClockBoundary(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2030, 1, 1, 23, 59, 45, 0, time.UTC)
	state := focusRead(t, db, now, "")
	for _, cmd := range []focusCommand{
		{Action: "start", Mode: "unknown"}, {Action: "start", Mode: "pomodoro", Minutes: 1441}, {Action: "start", Mode: "countup", TaskID: 888},
		{Action: "start", Mode: "short", TaskID: 1}, {Action: "settings", Settings: &focusConfig{}},
	} {
		cmd.Instance, cmd.RequestID, cmd.Version = state.Instance, "invalid", &state.Version
		_, err := focusCall(db, now, "", &cmd)
		if !errors.Is(err, ErrInvalid) {
			t.Fatal(cmd, err)
		}
	}
	state = focusWrite(t, db, now, state, focusCommand{Action: "start", Mode: "pomodoro", Minutes: 1})
	now = now.Add(time.Minute)
	_, err := db.Exec(`CREATE TRIGGER rollback_test BEFORE INSERT ON focus_sessions BEGIN SELECT raise(ABORT,'fail'); END;`)
	alertCheck(t, err)
	if DispatchFocus(db, now) == nil {
		t.Fatal("意外提交")
	}
	var n int
	alertCheck(t, db.QueryRow("SELECT count(*) FROM focus_segments").Scan(&n))
	if n != 0 {
		t.Fatal("部分写入", n)
	}
	_, err = db.Exec("DROP TRIGGER rollback_test")
	alertCheck(t, err)
	state = focusRead(t, db, now, "")
	if state.TodaySeconds != 45 || state.Active.Mode != "short" || state.Version != 2 || state.Records[0].Elapsed != 60 {
		t.Fatal(state)
	}
}
