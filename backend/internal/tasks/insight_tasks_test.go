package tasks

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/storage"
)

func taskStatsData(t *testing.T, db *sql.DB, now time.Time, query string) any {
	t.Helper()
	result, err := insightGet(db, query, now)
	alertCheck(t, err)
	return result.(map[string]any)["data"]
}

func TestInsightTaskFactsAndRows(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "Asia/Shanghai"))
	loc, err := Location(db)
	alertCheck(t, err)
	now := time.Date(2025, 1, 2, 10, 0, 59, 0, loc)
	const span = "range=custom&from=2024-12-31&to=2025-01-01"
	report := func() taskReport {
		return taskStatsData(t, db, now, span+"&section=tasks").(taskReport)
	}
	empty := report()
	if empty.Created != 0 || empty.Completed != 0 || len(empty.Daily) != 2 || empty.Recent == nil || empty.Stale == nil || empty.Lists == nil || empty.Priorities == nil {
		t.Fatal(empty)
	}
	_, err = db.Exec("INSERT INTO task_lists(id,name) VALUES(2,'日常')")
	alertCheck(t, err)
	stamp := func(s string) any {
		if s == "" {
			return nil
		}
		instant, e := time.ParseInLocation(time.DateTime, s, loc)
		alertCheck(t, e)
		return instant.Unix()
	}
	var id int64
	add := func(name, created, completed, due, clock, status string) {
		t.Helper()
		task, e := Create(db, Task{Title: name})
		alertCheck(t, e)
		id = task.ID
		_, e = db.Exec("UPDATE task_meta SET created_at=?,completed_at=?,due_date=?,due_time=?,status=? WHERE record_id=?", stamp(created), stamp(completed), due, clock, status, id)
		alertCheck(t, e)
	}
	add("按时", "2024-12-31 00:00:00", "2024-12-31 23:59:59", "2024-12-31", "", Done)
	add("子任务", "2025-01-01 00:00:00", "2025-01-01 09:10:59", "2025-01-01", "09:10", Done)
	_, err = db.Exec("UPDATE task_meta SET parent_id=1,priority=3 WHERE record_id=?", id)
	alertCheck(t, err)
	add("归档历史", "2024-12-30 23:59:59", "2025-01-01 09:11:00", "2025-01-01", "09:10", Done)
	_, err = db.Exec("UPDATE task_meta SET archived_at=1 WHERE record_id=?", id)
	alertCheck(t, err)
	add("缺创建", "", "2025-01-01 23:59:59", "", "", Done)
	add("缺完成", "", "", "2025-01-01", "", Done)
	add("删除", "2024-12-31 11:00:00", "2025-01-01 08:00:00", "", "", Done)
	_, err = db.Exec("UPDATE task_meta SET deleted_at=1 WHERE record_id=?", id)
	alertCheck(t, err)
	add("区间后完成", "2025-01-01 23:59:59", "2025-01-02 00:00:00", "", "", Done)
	add("截止分钟", "2025-01-01 11:00:00", "", "2025-01-02", "10:00", Doing)
	_, err = db.Exec("UPDATE task_meta SET list_id=2 WHERE record_id=?", id)
	alertCheck(t, err)
	add("满30自然日", "2024-12-03 23:59:59", "", "2025-01-01", "", Todo)
	add("29自然日", "2024-12-04 00:00:00", "", "2025-01-02", "", Todo)
	add("失效时间", "2025-01-02 10:01:00", "2025-01-02 11:00:00", "", "", Done)
	add("已归档待办", "2024-11-30 01:00:00", "", "2024-11-30", "", Todo)
	_, err = db.Exec("UPDATE task_meta SET archived_at=1 WHERE record_id=?", id)
	alertCheck(t, err)
	out := report()
	expected := []taskTrendDay{{"2024-12-31", 1, 1}, {"2025-01-01", 3, 3}}
	if out.Pending != 3 || out.Overdue != 1 || out.All != 5 || out.Today != 1 || out.Week != 5 || out.Completed != 4 || out.Created != 4 || out.CohortDone != 3 || out.OnTime != 2 || out.Late != 1 || out.Undated != 1 || out.UnknownCreated != 3 || out.UnknownCompleted != 2 || !slices.Equal(out.Daily, expected) {
		t.Fatalf("日期与任务指标 %+v", out)
	}
	if len(out.Lists) != 2 || out.Lists[0].Count != 3 || out.Lists[1].Name != "日常" || len(out.Priorities) != 2 || out.Priorities[0].ID != 3 || out.Priorities[0].Count != 1 || len(out.Recent) != 4 || !out.Recent[1].Archived || out.Recent[0].CreatedDate != "" || len(out.Stale) != 1 || out.Stale[0].Title != "满30自然日" {
		t.Fatal(out)
	}
	total := taskStatsData(t, db, now, span).(map[string]any)["tasks"].(taskOverview)
	raw, err := json.Marshal(total.Daily)
	alertCheck(t, err)
	if strings.Contains(string(raw), "created") {
		t.Fatal("总览不应填充未查询的新增数", string(raw))
	}
	if total.Completed != out.Completed || total.Overdue != out.Overdue || total.Daily[1].Completed != 3 {
		t.Fatal(total)
	}
	for kind, n := range map[string]int{"created": 4, "completed": 4, "week": 5, "all": 5, "today": 1, "overdue": 1, "pending": 3, "stale": 1, "priority&id=3": 1, "priority&id=0": 3, "list&id=2": 1, "list&id=1": 3} {
		page := taskStatsData(t, db, now, span+"&section=taskRows&kind="+kind).(taskInsightPage)
		if len(page.Items) != n || page.More {
			t.Fatal(kind, page)
		}
	}
	todo := Todo
	_, err = Update(db, 1, 1, Patch{Status: &todo})
	alertCheck(t, err)
	if got := report(); got.Completed != 3 || got.All != 4 || got.Pending != 4 || got.CohortDone != 2 || got.Daily[0].Completed != 0 {
		t.Fatal(got)
	}
}

func TestInsightTaskOccurrences(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	task, err := Create(db, Task{Title: "每日阅读", Schedule: Schedule{DueDate: "2028-02-28"}})
	alertCheck(t, err)
	task = calendarChange(t, db, task, "set", &repeatRule{Unit: "day", Mode: "plan", Interval: 1, Count: 4})
	done := Done
	_, err = Update(db, task.ID, task.Version, Patch{Status: &done})
	alertCheck(t, err)
	second, err := Get(db, task.ID+1)
	alertCheck(t, err)
	calendarChange(t, db, second, "skip", nil)
	third, err := Get(db, task.ID+2)
	alertCheck(t, err)
	_, err = Update(db, third.ID, third.Version, Patch{Status: &done})
	alertCheck(t, err)
	// 覆盖实际物化的四次实例时间，以固定闰日跨月边界。
	now := time.Date(2028, 3, 2, 12, 0, 0, 0, time.UTC)
	_, err = db.Exec(`UPDATE task_meta SET created_at=unixepoch('2028-02-28')+86400*(record_id-1),
 completed_at=CASE WHEN status='done' THEN unixepoch('2028-02-28 12:00:00')+86400*(record_id-1) END`)
	alertCheck(t, err)
	out := taskStatsData(t, db, now, "section=tasks&range=custom&from=2028-02-28&to=2028-03-02").(taskReport)
	if out.Created != 3 || out.Completed != 2 || out.Pending != 1 || out.Daily[1].Created != 0 || out.Daily[2].Completed != 1 || out.Recent[0].ID != third.ID {
		t.Fatal(out)
	}
}

func TestInsightTaskPagingAndFold(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "America/New_York"))
	_, err := db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<43)
 INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
 SELECT 'task','折返'||i,'2026-11-01',CASE WHEN i<=41 THEN '01:30' ELSE '' END,'','',0,0,0,0,0,1 FROM seq`)
	alertCheck(t, err)
	for utc, n := range map[string]int{"2026-11-01T05:30:59Z": 0, "2026-11-01T05:31:00Z": 41, "2026-11-01T06:10:00Z": 41, "2026-11-02T05:00:00Z": 43} {
		now, err := time.Parse(time.RFC3339, utc)
		alertCheck(t, err)
		out := taskStatsData(t, db, now, "section=tasks&range=today").(taskReport)
		if out.Overdue != n {
			t.Fatal(utc, out)
		}
		for _, offset := range []int{0, 40} {
			page := taskStatsData(t, db, now, fmt.Sprintf("section=taskRows&kind=overdue&offset=%d", offset)).(taskInsightPage)
			if len(page.Items) != min(max(n-offset, 0), 40) || page.More != (n > offset+40) {
				t.Fatal(utc, page)
			}
		}
	}
	plan, err := storage.Query(db, "EXPLAIN QUERY PLAN "+taskCompletionTrend, planStep, 1, 100)
	alertCheck(t, err)
	if !strings.Contains(strings.Join(plan, " "), "task_by_completed") {
		t.Fatal(plan)
	}
}
