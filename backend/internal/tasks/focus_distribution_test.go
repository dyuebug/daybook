package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestTaskFocusRecentSessions(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2030, 1, 1, 9, 0, 0, 0, time.UTC)
	a, err := Create(db, Task{Title: "仅本任务"})
	alertCheck(t, err)
	b, err := Create(db, Task{Title: "其他任务"})
	alertCheck(t, err)
	query := fmt.Sprintf("?taskId=%d&instance=%s", a.ID, focusRead(t, db, now, "").Instance)
	read := func(suffix string) map[string]any {
		t.Helper()
		got, err := focusCall(db, now, query+suffix, nil)
		alertCheck(t, err)
		return got.(map[string]any)
	}
	if _, ok := read("")["sessions"]; ok {
		t.Fatal("旧请求不得扩展响应")
	}
	if items := read("&sessions=1")["sessions"].([]taskFocusSession); items == nil || len(items) != 0 {
		t.Fatal(items)
	}
	add := func(task int64, stamp, elapsed int, state string, deleted any) {
		t.Helper()
		_, err := db.Exec(`INSERT INTO focus_sessions(task_id,title,mode,state,planned,elapsed,started_at,ended_at,note,deleted_at)
 VALUES(?,'不返回标题','countup',?,0,?,?,?,'不返回备注',?)`, task, state, elapsed, stamp, stamp+elapsed, deleted)
		alertCheck(t, err)
	}
	for i := 1; i <= 22; i++ {
		add(a.ID, i*100, 30, "finished", nil)
	}
	add(b.ID, 2300, 30, "finished", nil)
	add(a.ID, 2400, 30, "finished", 2500)
	add(a.ID, 2600, 30, "discarded", nil)
	add(a.ID, 2700, 0, "finished", nil)
	got := read("&sessions=1")
	items := got["sessions"].([]taskFocusSession)
	if got["totalSeconds"] != int64(660) || got["count"] != int64(23) || len(items) != 20 {
		t.Fatal(got)
	}
	for i, item := range items {
		id := int64(22 - i)
		if item != (taskFocusSession{id, id * 100, id*100 + 30, 30, "countup"}) {
			t.Fatal(item)
		}
	}
	raw, err := json.Marshal(items[0])
	alertCheck(t, err)
	if string(raw) != `{"id":22,"startedAt":2200,"endedAt":2230,"elapsed":30,"mode":"countup"}` {
		t.Fatal(string(raw))
	}
	for _, q := range []string{"?sessions=1", query + "&sessions=2", query + "&sessions=1&sessions=1", query + "&sessions=1&history=1"} {
		if _, err = focusCall(db, now, q, nil); !errors.Is(err, ErrInvalid) {
			t.Fatal(q, err)
		}
	}
	if _, err = focusCall(db, now, fmt.Sprintf("?taskId=%d&instance=wrong&sessions=1", a.ID), nil); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	_, err = db.Exec("UPDATE task_meta SET deleted_at=3000 WHERE record_id=?", a.ID)
	alertCheck(t, err)
	if _, err = focusCall(db, now, query+"&sessions=1", nil); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestFocusSwitchPreservesSegmentsAndReplays(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2030, 3, 2, 23, 59, 30, 0, time.UTC)
	a, err := Create(db, Task{Title: "整理", EstimateMinutes: 13})
	alertCheck(t, err)
	b, err := Create(db, Task{Title: "讨论", EstimateMinutes: 5})
	alertCheck(t, err)
	state := focusRead(t, db, now, "")
	state = focusWrite(t, db, now, state, focusCommand{Action: "start", Mode: "pomodoro", Minutes: 17, TaskID: a.ID})
	state = focusWrite(t, db, now.Add(20*time.Second), state, focusCommand{Action: "pause"})
	state = focusWrite(t, db, now.Add(50*time.Second), state, focusCommand{Action: "resume"})
	now = now.Add(65 * time.Second)
	cmd := focusCommand{Action: "switch", ID: state.Active.ID, Version: &state.Version, RequestID: "switch-valid", Instance: state.Instance, TaskID: b.ID}
	for _, id := range []int64{0, a.ID, b.ID + 99} {
		bad := cmd
		bad.TaskID = id
		if _, err = focusCall(db, now, "", &bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("切换到无效任务 %d: %v", id, err)
		}
		s := focusRead(t, db, now, "")
		if s.Version != state.Version || *s.Active != *state.Active || len(s.Records) != 0 {
			t.Fatal("切换失败没有回滚", s)
		}
	}
	results := make(chan error, 5)
	for range 5 {
		go func() { _, err := focusCall(db, now, "", &cmd); results <- err }()
	}
	for range 5 {
		alertCheck(t, <-results)
	}
	s := focusRead(t, db, now, "")
	if s.Version != state.Version+1 || s.Active.TaskID != b.ID || s.Active.Planned != 17*60 || s.Active.State != "running" ||
		len(s.Records) != 1 || s.Records[0].Elapsed != 35 || s.Records[0].TaskID != a.ID || s.TodaySeconds != 15 {
		t.Fatal("切换结果错误", s)
	}
	if s.TaskTotals[a.ID] != (focusTaskTotal{13, 35}) || s.TaskTotals[b.ID] != (focusTaskTotal{5, 0}) {
		t.Fatal(s.TaskTotals)
	}
	interrupt := s.Interruptions[cmd.ID]
	if interrupt.Count != 1 || interrupt.Seconds != 30 || len(interrupt.Gaps) != 1 || interrupt.Gaps[0].Seconds != 30 {
		t.Fatal(interrupt)
	}
	var sessions, segments int
	alertCheck(t, db.QueryRow("SELECT (SELECT count(*) FROM focus_sessions),(SELECT count(*) FROM focus_segments)").Scan(&sessions, &segments))
	if sessions != 2 || segments != 2 {
		t.Fatal("重放产生重复计时", sessions, segments)
	}
	prior := focusRead(t, db, now, "?day=2030-03-02")
	if prior.Distribution.Hours[23] != 20 || prior.Distribution.Seconds != 20 || prior.TodaySeconds != 15 || len(prior.Records) != 0 {
		t.Fatal(prior)
	}
	running := focusRead(t, db, now.Add(10*time.Second), "")
	if running.TodaySeconds != 15 || running.Distribution.Hours[0] != 25 || running.Distribution.Seconds != 25 {
		t.Fatal("活动段重复计算", running)
	}
	for _, q := range []string{"?day=2030-03-04", "?day=2030-02-31", "?day=2030-03-02&history=1", "?day=2030-03-02&taskId=1"} {
		if _, err := focusCall(db, now, q, nil); !errors.Is(err, ErrInvalid) {
			t.Fatal(q, err)
		}
	}
}

func TestFocusSwitchPausedCompetingRequests(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2030, 3, 2, 9, 0, 0, 0, time.UTC)
	task, err := Create(db, Task{Title: "记录"})
	alertCheck(t, err)
	s := focusRead(t, db, now, "")
	s = focusWrite(t, db, now, s, focusCommand{Action: "start", Mode: "countup"})
	s = focusWrite(t, db, now.Add(time.Minute), s, focusCommand{Action: "pause"})
	now = now.Add(2 * time.Minute)
	results := make(chan error, 5)
	for i := range 5 {
		c := focusCommand{Action: "switch", ID: s.Active.ID, Version: &s.Version, RequestID: fmt.Sprintf("switch%d", i), Instance: s.Instance, TaskID: task.ID}
		go func() { _, err := focusCall(db, now, "", &c); results <- err }()
	}
	success := 0
	for range 5 {
		if err := <-results; err == nil {
			success++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	got := focusRead(t, db, now, "")
	if success != 1 || got.Active.Mode != "countup" || got.Active.State != "running" || got.Active.Elapsed != 0 ||
		len(got.Records) != 1 || got.Records[0].Elapsed != 60 || got.Interruptions[s.Active.ID].Seconds != 60 || got.TodaySeconds != 60 {
		t.Fatal("暂停切换结果错误", success, got)
	}
}

func TestFocusDistributionDST(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	alertCheck(t, err)
	for _, test := range []struct {
		start      string
		h1, h2, h3 int64
	}{
		{"2028-03-12T01:30:00-05:00", 1800, 0, 3600},
		{"2028-11-05T01:30:00-04:00", 5400, 0, 0},
	} {
		t.Run(test.start, func(t *testing.T) {
			db := openAlertDB(t, ":memory:")
			start, err := time.Parse(time.RFC3339, test.start)
			alertCheck(t, err)
			start = start.In(loc)
			s := focusRead(t, db, start, "")
			s = focusWrite(t, db, start, s, focusCommand{Action: "start", Mode: "countup"})
			s = focusWrite(t, db, start.Add(90*time.Minute), s, focusCommand{Action: "finish"})
			h := s.Distribution.Hours
			if s.TodaySeconds != 5400 || s.Distribution.Seconds != 5400 || h[1] != test.h1 || h[2] != test.h2 || h[3] != test.h3 {
				t.Fatal(s)
			}
			s = focusWrite(t, db, start.Add(91*time.Minute), s, focusCommand{Action: "delete", ID: s.Records[0].ID})
			if s.TodaySeconds != 0 || s.Distribution.Seconds != 0 {
				t.Fatal("删除后分布未扣除", s)
			}
		})
	}
}
