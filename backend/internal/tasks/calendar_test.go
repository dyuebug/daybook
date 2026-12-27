package tasks

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/storage"
)

func calendarRequest(t *testing.T, db *sql.DB, method, query string, want int) calendarPage {
	t.Helper()
	w := httptest.NewRecorder()
	ServeHTTP(db, w, httptest.NewRequest(method, "/api/tasks/calendar?"+query, nil))
	if w.Code != want {
		t.Fatalf("%s %s want %d got %d %s", method, query, want, w.Code, w.Body.String())
	}
	var page calendarPage
	if want == 200 {
		alertCheck(t, json.Unmarshal(w.Body.Bytes(), &page))
		if page.Items == nil || page.Previews == nil || page.Instance == "" || page.Now == "" || page.NowUnix == 0 {
			t.Fatal(page)
		}
	}
	return page
}

func calendarChange(t *testing.T, db *sql.DB, task Task, action string, rule *repeatRule) Task {
	t.Helper()
	instance, err := instanceID(db)
	alertCheck(t, err)
	result, err := mutate(db, "repeat", task.ID, mutation{
		RequestID: fmt.Sprintf("calendar-%d-%d", task.ID, task.Version), Instance: instance, Version: task.Version,
		Repeat: &repeatChange{Action: action, Rule: rule},
	})
	alertCheck(t, err)
	return result.task
}

func TestCalendarRangeAPI(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	for _, q := range []string{"", "from=2028-02-29", "from=2028-02-01&until=2028-03-15", "from=2027-02-29&until=2027-03-01", "from=2026-01-02&until=2026-01-02", "from=2026-01-01&from=2026-01-02&until=2026-01-03", "from=2026-01-02&until=2026-01-03&extra=x"} {
		calendarRequest(t, db, "GET", q, 400)
	}
	const q = "from=2028-01-01&until=2028-02-12"
	calendarRequest(t, db, "POST", q, 404)
	calendarRequest(t, db, "GET", q+"&instance=other", 409)
	empty := calendarRequest(t, db, "GET", q, 200)
	if len(empty.Items) != 0 || len(empty.Previews) != 0 {
		t.Fatal(empty)
	}
	calendarRequest(t, db, "GET", "from=9998-12-31&until=9999-01-01", 200)
	alertCheck(t, SetTimezone(db, "Asia/Shanghai"))
	for i, s := range []Schedule{
		{StartDate: "2027-12-29", DueDate: "2028-02-12"},
		{StartDate: "2028-02-11", StartTime: "12:05"},
		{DueDate: "2028-01-01", DueTime: "00:10"},
		{DueDate: "2027-12-31"},
		{StartDate: "2028-02-12"},
		{}, {DueDate: "2028-01-02"}, {DueDate: "2028-01-03"},
	} {
		value, err := Create(db, Task{Title: fmt.Sprint(i), Schedule: s})
		alertCheck(t, err)
		switch i {
		case 2:
			done := Done
			_, err = Update(db, value.ID, 1, Patch{Status: &done})
		case 6:
			_, err = SoftDelete(db, value.ID, 1)
		case 7:
			_, err = db.Exec("UPDATE task_meta SET archived_at=1 WHERE record_id=?", value.ID)
		}
		alertCheck(t, err)
	}
	page := calendarRequest(t, db, "GET", q+"&instance="+empty.Instance, 200)
	if len(page.Items) != 3 || !page.Items[0].AllDay || page.Items[1].StartTime != "12:05" ||
		page.Items[2].Status != Done || page.Items[2].DueUnix == nil ||
		*page.Items[2].DueUnix != time.Date(2027, 12, 31, 16, 10, 0, 0, time.UTC).Unix() ||
		page.Timezone != "Asia/Shanghai" {
		t.Fatal(page)
	}
}

func TestCalendarPreviewReadOnly(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	l, err := CreateList(db, TaskList{Name: "日历清单"})
	alertCheck(t, err)
	g, err := CreateSection(db, Section{Name: "分组", ListID: l.ID})
	alertCheck(t, err)
	tag, err := CreateTag(db, Tag{Name: "标签"})
	alertCheck(t, err)
	task, err := Create(db, Task{Title: "月末跨天", Priority: 3, ListID: l.ID, SectionID: g.ID, TagIDs: []int64{tag.ID},
		Schedule: Schedule{StartDate: "2028-01-30", StartTime: "22:30", DueDate: "2028-01-31", DueTime: "01:00"}})
	alertCheck(t, err)
	task = calendarChange(t, db, task, "set", &repeatRule{Unit: "month", Mode: "plan", Interval: 1, Count: 3})
	one := "仅本次"
	task, err = Update(db, task.ID, task.Version, Patch{Title: &one})
	alertCheck(t, err)
	var before, after int
	alertCheck(t, db.QueryRow("SELECT total_changes()").Scan(&before))
	for i := 0; i < 2; i++ {
		page := calendarRequest(t, db, "GET", "from=2028-02-28&until=2028-02-29", 200)
		if len(page.Items) != 0 || len(page.Previews) != 1 {
			t.Fatal(page)
		}
		p := page.Previews[0]
		if p.ID != 0 || !p.Preview || p.Ordinal != 2 || p.SourceID != task.ID || p.SeriesID != task.SeriesID ||
			p.DueDate != "2028-02-29" || p.StartDate != "2028-02-28" || p.StartTime != "22:30" || p.DueTime != "01:00" ||
			p.Title != "月末跨天" || p.Priority != 3 || p.ListID != l.ID || p.SectionID != g.ID ||
			len(p.TagIDs) != 1 || p.TagIDs[0] != tag.ID {
			t.Fatal(p)
		}
	}
	alertCheck(t, db.QueryRow("SELECT total_changes()").Scan(&after))
	if before != after {
		t.Fatalf("浏览日历产生了 %d 次写入", after-before)
	}
	done := Done
	_, err = Update(db, task.ID, task.Version, Patch{Status: &done})
	alertCheck(t, err)
	page := calendarRequest(t, db, "GET", "from=2028-02-28&until=2028-04-01", 200)
	if len(page.Items) != 1 || len(page.Previews) != 1 || page.Items[0].DueDate != "2028-02-29" ||
		page.Previews[0].Ordinal != 3 || page.Previews[0].DueDate != "2028-03-31" || page.Previews[0].SourceID != page.Items[0].ID {
		t.Fatal(page)
	}
	_, err = db.Exec("DELETE FROM task_tags WHERE id=?", tag.ID)
	alertCheck(t, err)
	_, err = db.Exec("UPDATE task_lists SET archived_at=1 WHERE id=?", l.ID)
	alertCheck(t, err)
	page = calendarRequest(t, db, "GET", "from=2028-03-31&until=2028-05-01", 200)
	if len(page.Previews) != 1 || len(page.Previews[0].TagIDs) != 0 || page.Previews[0].ListID != InboxID || page.Previews[0].SectionID != 0 {
		t.Fatal(page)
	}
}

func TestCalendarLargeRangePlan(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	_, err := db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<1000)
 INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
 SELECT 'task','示例',CASE WHEN i<=300 THEN '2028-02-29' ELSE '2027-01-01' END,
 '','','',0,0,0,i%2,0,i FROM seq`)
	alertCheck(t, err)
	steps, err := storage.Query(db, "EXPLAIN QUERY PLAN "+calendarScheduled, planStep, "2028-02-29", "2028-03-01")
	alertCheck(t, err)
	plan := strings.Join(steps, " | ")
	if strings.Count(plan, "SEARCH task_meta USING INDEX task_by_due") != 2 || strings.Contains(plan, "SCAN r ") {
		t.Fatal(plan)
	}
	steps, err = storage.Query(db, "EXPLAIN QUERY PLAN "+calendarHeads, planStep, "2028-02-29")
	alertCheck(t, err)
	plan = strings.Join(steps, " | ")
	if !strings.Contains(plan, "SEARCH prev USING") || strings.Contains(plan, "SCAN prev") {
		t.Fatalf("历史实例应通过系列索引查询 %s", plan)
	}
	page := calendarRequest(t, db, "GET", "from=2028-02-29&until=2028-03-01", 200)
	if len(page.Items) != 300 {
		t.Fatalf("期望 300 条真实任务，实际 %d", len(page.Items))
	}
}

func TestCalendarSeriesLifecycle(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	task, err := Create(db, Task{Title: "单次移动", Schedule: Schedule{DueDate: "2027-12-31"}})
	alertCheck(t, err)
	task = calendarChange(t, db, task, "set", &repeatRule{Unit: "day", Interval: 1, Mode: "plan", Until: "2028-01-04"})
	task, err = Update(db, task.ID, task.Version, Patch{Schedule: &Schedule{DueDate: "2028-01-01"}})
	alertCheck(t, err)
	const q = "from=2027-12-31&until=2028-01-11"
	check := func(date string, n int) Task {
		t.Helper()
		page := calendarRequest(t, db, "GET", q, 200)
		if len(page.Items) != 1 || page.Items[0].DueDate != date || len(page.Previews) != n {
			t.Fatal(page)
		}
		for _, p := range page.Previews {
			if p.DueDate <= date || p.DueDate > "2028-01-04" {
				t.Fatal(p)
			}
		}
		return page.Items[0].Task
	}
	check("2028-01-01", 3)
	calendarChange(t, db, task, "skip", nil)
	task = check("2028-01-01", 3)
	calendarChange(t, db, task, "delete", nil)
	task = check("2028-01-02", 2)
	task = calendarChange(t, db, task, "stop", nil)
	check("2028-01-02", 0)
	_, err = SoftDelete(db, task.ID, task.Version)
	alertCheck(t, err)
	page := calendarRequest(t, db, "GET", q, 200)
	if len(page.Items) != 0 || len(page.Previews) != 0 {
		t.Fatal(page)
	}
}

func TestCalendarCompletionMode(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "America/New_York"))
	task, err := Create(db, Task{Title: "按完成日", Schedule: Schedule{StartDate: "2020-01-01", StartTime: "02:30"}})
	alertCheck(t, err)
	calendarChange(t, db, task, "set", &repeatRule{Interval: 1, Unit: "day", Mode: "completion", Count: 3})
	now := time.Date(2028, 3, 12, 2, 0, 0, 0, time.UTC)
	page, err := calendarGet(db, "from=2028-03-10&until=2028-03-20", now)
	alertCheck(t, err)
	if page.Today != "2028-03-11" || page.Now != "21:00" || len(page.Previews) != 2 ||
		page.Previews[0].StartDate != "2028-03-12" || page.Previews[0].StartTime != "03:00" ||
		page.Previews[1].StartDate != "2028-03-13" || page.Previews[1].StartTime != "02:30" {
		t.Fatal(page)
	}
}

func TestCalendarMidnightRange(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	task, err := Create(db, Task{Title: "跨年午夜结束", Schedule: Schedule{
		StartDate: "2027-12-31", StartTime: "23:00", DueDate: "2028-01-01", DueTime: "00:00",
	}})
	alertCheck(t, err)
	calendarChange(t, db, task, "set", &repeatRule{Interval: 1, Unit: "day", Mode: "plan", Count: 2})
	point, err := Create(db, Task{Title: "零点单时刻", Schedule: Schedule{DueDate: "2028-01-01", DueTime: "00:00"}})
	alertCheck(t, err)
	page := calendarRequest(t, db, "GET", "from=2028-01-01&until=2028-01-02", 200)
	if len(page.Items) != 1 || page.Items[0].ID != point.ID || len(page.Previews) != 1 || page.Previews[0].StartDate != "2028-01-01" {
		t.Errorf("跨天任务不应在结束日零点后继续占用。真实项 %d，预览 %d", len(page.Items), len(page.Previews))
	}
	page = calendarRequest(t, db, "GET", "from=2028-01-02&until=2028-01-03", 200)
	if len(page.Previews) != 0 {
		t.Errorf("预览在结束日重复出现 %d 次", len(page.Previews))
	}
}

func TestCalendarCrossDayPreviewDedup(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	task, err := Create(db, Task{Title: "月底跨天", Schedule: Schedule{StartDate: "2028-01-30", DueDate: "2028-01-31"}})
	alertCheck(t, err)
	task = calendarChange(t, db, task, "set", &repeatRule{Interval: 1, Unit: "month", Mode: "plan", Count: 4})
	// 单独将当前实例移到下一次截止日。不同窗口应给出一致的去重结果。
	check := func(day string) {
		for _, offset := range []int{0, 1} {
			from := naturalDate(day).AddDate(0, 0, -1).Format(time.DateOnly)
			end := naturalDate(day).AddDate(0, 0, offset).Format(time.DateOnly)
			page := calendarRequest(t, db, "GET", "from="+from+"&until="+end, 200)
			if len(page.Previews) != 0 {
				t.Errorf("直到 %s 的窗口仍显示与真实实例同日的跨天预览", end)
			}
		}
	}
	task, err = Update(db, task.ID, task.Version, Patch{Schedule: &Schedule{DueDate: "2028-02-29"}})
	alertCheck(t, err)
	check("2028-02-29")
	done := Done
	_, err = Update(db, task.ID, task.Version, Patch{Schedule: &Schedule{DueDate: "2028-03-31"}, Status: &done})
	alertCheck(t, err)
	check("2028-03-31")
}

func TestCalendarJumpMatchesRepeat(t *testing.T) {
	for _, r := range []repeatRule{
		{Unit: "day", Interval: 3}, {Unit: "weekday", Interval: 1},
		{Unit: "week", Interval: 2}, {Unit: "week", Interval: 3, Weekdays: []int{5, 2, 4}},
		{Unit: "month", Interval: 1, MonthDay: 31}, {Unit: "month", Interval: 3}, {Unit: "year", Interval: 1},
	} {
		p := repeatPlan{rule: r, planned: "2024-02-29", index: 4, anchor: 29}
		for _, s := range []string{"2024-03-01", "2024-03-28", "2024-04-16", "2026-02-28", "2031-01-01", "2060-11-10"} {
			from := naturalDate(s)
			want, n := naturalDate(p.planned), p.index
			for want.Before(from) {
				want = r.nextDate(want, p.anchor)
				n++
			}
			got, i := firstPreview(p, from)
			for got.Before(from) {
				got = r.nextDate(got, p.anchor)
				i++
			}
			if !got.Equal(want) || i != n {
				t.Fatalf("%+v %s got %s #%d, want %s #%d", r, s, got, i, want, n)
			}
		}
	}
}
