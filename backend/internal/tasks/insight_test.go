package tasks

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestInsightPeriods(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	alertCheck(t, err)
	now := time.Date(2025, 1, 1, 13, 0, 0, 0, loc)
	for _, test := range []struct{ period, from, to string }{
		{"today", "2025-01-01", "2025-01-01"},
		{"yesterday", "2024-12-31", "2024-12-31"},
		{"week", "2024-12-30", "2025-01-01"},
		{"lastWeek", "2024-12-23", "2024-12-29"},
		{"seven", "2024-12-26", "2025-01-01"},
		{"thirty", "2024-12-03", "2025-01-01"},
		{"month", "2025-01-01", "2025-01-01"},
		{"lastMonth", "2024-12-01", "2024-12-31"},
	} {
		w, err := insightPeriod(now, test.period, "", "")
		if err != nil || habitISO(w.Start) != test.from || habitISO(w.End.Add(-time.Second)) != test.to || w.Start.Location() != loc || w.End.Hour() != 0 {
			t.Fatal(test, w, err)
		}
	}
	for date, hours := range map[string]int{"2024-02-29": 24, "2024-03-10": 23, "2024-11-03": 25} {
		w, err := insightPeriod(now, "custom", date, date)
		if err != nil || w.End.Sub(w.Start) != time.Duration(hours)*time.Hour {
			t.Fatal(w, err)
		}
	}
}

func TestInsightReadOnlyAfterReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reopen.db")
	db := openAlertDB(t, path)
	alertCheck(t, SetTimezone(db, "UTC"))
	start := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	task, err := Create(db, Task{Title: "归属检查"})
	alertCheck(t, err)
	f := focusRead(t, db, start, "")
	f = focusWrite(t, db, start, f, focusCommand{Action: "start", Mode: "countup", TaskID: task.ID})
	now := start.Add(90 * time.Second)
	focusWrite(t, db, now, f, focusCommand{Action: "finish"})
	h := newHabit(t, db, now, habitDef{Icon: "book", Name: "阅读", StartDate: habitISO(start), Goal: habitGoal{Kind: "daily", Target: 1}})
	habitHit(t, db, now, h, habitISO(start), 1)
	_, err = db.Exec("UPDATE task_meta SET created_at=?,completed_at=?,status='done' WHERE record_id=?", start.Unix(), now.Unix(), task.ID)
	alertCheck(t, err)
	alertCheck(t, db.Close())

	db = openAlertDB(t, path)
	changes := func() int64 {
		var count int64
		alertCheck(t, db.QueryRow("SELECT total_changes()").Scan(&count))
		return count
	}
	before := changes()
	read := func(section string) any {
		return taskStatsData(t, db, now, "range=today&section="+section)
	}
	summary := read("overview").(map[string]any)
	tasks := read("tasks").(taskReport)
	focus := read("focus").(focusReport)
	habits := read("habits").(habitReport)
	if tasks.Created != 1 || tasks.Completed != 1 || summary["tasks"].(taskOverview).taskTotals != tasks.taskTotals ||
		focus.Seconds != 90 || summary["focus"] != focus.focusTotals ||
		habits.Planned != 1 || habits.Done != 1 || summary["habits"] != habits.habitOverview {
		t.Fatal(summary, tasks, focus, habits)
	}
	items := read("taskRows&kind=completed").(taskInsightPage).Items
	sessions := read("focusRows").(focusPage).Items
	if len(items) != 1 || len(sessions) != 1 || items[0].ID != task.ID || sessions[0].TaskID != task.ID || sessions[0].Seconds != 90 {
		t.Fatal(items, sessions)
	}
	if after := changes(); after != before {
		t.Fatalf("统计请求产生了写入，变更计数 %d 到 %d", before, after)
	}
}

func TestInsightHTTP(t *testing.T) {
	db := openAlertDB(t, filepath.Join(t.TempDir(), "insight.db"))
	alertCheck(t, SetTimezone(db, "Asia/Shanghai"))
	now := time.Date(2024, 2, 29, 16, 0, 0, 0, time.UTC)
	res, err := insightGet(db, "range=lastMonth", now)
	alertCheck(t, err)
	m := res.(map[string]any)
	if m["from"] != "2024-02-01" || m["to"] != "2024-02-29" || m["today"] != "2024-03-01" {
		t.Fatal(m)
	}
	request := func(method, q string, code int) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		ServeHTTP(db, w, httptest.NewRequest(method, "/api/tasks/insights?"+q, nil))
		if w.Code != code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(q, w.Code, w.Body.String())
		}
		var v map[string]any
		alertCheck(t, json.Unmarshal(w.Body.Bytes(), &v))
		return v
	}
	for _, q := range []string{"", "section=tasks", "section=focus", "section=habits", "section=focusRows&offset=40", "section=taskRows&kind=priority&id=0", "section=taskRows&kind=list&id=1"} {
		r := request("GET", q, 200)
		if r["instance"] == "" || r["timezone"] != "Asia/Shanghai" || r["data"] == nil {
			t.Fatal(r)
		}
		if q == "" {
			d := r["data"].(map[string]any)
			for key, field := range map[string]string{"tasks": "completed", "focus": "seconds", "habits": "planned"} {
				if d[key].(map[string]any)[field] != float64(0) {
					t.Fatal(d)
				}
			}
		}
	}
	for _, q := range []string{"range=seven&range=today", "range=yesterday&from=2000-01-01", "section=test", "section=taskRows", "kind=today", "section=taskRows&kind=priority", "section=taskRows&kind=list&id=-1", "section=taskRows&kind=priority&id=4", "section=focusRows&offset=-2", "section=focus&offset=1", "from=bad", "range=custom&from=2021-02-29&to=2021-03-01", "range=custom&from=2024-02-29&to=2024-01-01", "range=custom&from=2000-01-01&to=2024-01-01", "range=custom&from=9998-01-01&to=9998-02-01"} {
		request("GET", q, 400)
	}
	request("GET", "instance=other", 409)
	request("POST", "", 404)
}
