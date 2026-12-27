package tasks

import (
	"database/sql"
	"reflect"
	"testing"
	"time"
)

// 同一快照下，总览、详情和独立查询的第一页必须一致。
func checkInsightFocus(t *testing.T, db *sql.DB, now time.Time, from, to string) focusReport {
	t.Helper()
	w, err := insightPeriod(now, "custom", from, to)
	alertCheck(t, err)
	tx, err := db.Begin()
	alertCheck(t, err)
	defer tx.Rollback()
	summary, err := insightFocusOverview(tx, w)
	alertCheck(t, err)
	data, err := insightFocus(tx, w)
	alertCheck(t, err)
	report := data.(focusReport)
	if report.focusTotals != summary.(focusTotals) {
		t.Fatalf("总览 %+v 与详情 %+v 不一致", summary, report.focusTotals)
	}
	page, err := insightFocusRows(tx, w, 0)
	alertCheck(t, err)
	if !reflect.DeepEqual(page, report.History) {
		t.Fatalf("首屏与分页不一致: %+v %+v", page, report.History)
	}
	return report
}

func TestInsightFocusYearBoundaryAndPause(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	loc, err := time.LoadLocation("Asia/Shanghai")
	alertCheck(t, err)
	task, err := Create(db, Task{Title: "跨年复盘"})
	alertCheck(t, err)
	at := func(m int) time.Time { return time.Date(2024, 1, 1, 0, m, 0, 0, loc) }
	f := focusRead(t, db, at(-10), "")
	f = focusWrite(t, db, at(-10), f, focusCommand{Action: "start", Mode: "countup", TaskID: task.ID})
	f = focusWrite(t, db, at(10), f, focusCommand{Action: "pause"})
	const dec, jan = "2023-12-31", "2024-01-01"
	paused := checkInsightFocus(t, db, at(18), dec, jan)
	if paused.Seconds != 1200 || paused.Today != 600 || paused.Count != 1 || paused.History.Items[0].State != "paused" {
		t.Fatal(paused)
	}
	f = focusWrite(t, db, at(20), f, focusCommand{Action: "resume"})
	f = focusWrite(t, db, at(30), f, focusCommand{Action: "finish", Note: "已完成"})
	f = focusWrite(t, db, at(40), f, focusCommand{Action: "start", Mode: "countup"})
	all := checkInsightFocus(t, db, at(42), dec, jan)
	if all.focusTotals != (focusTotals{1320, 1320, 1320, 1920}) || all.Count != 2 || *all.Average != 960 || all.Hours[23] != 600 || all.Hours[0] != 1320 {
		t.Fatal(all)
	}
	if len(all.Daily) != 2 || len(all.Weekly) != 2 || all.Daily[0].Seconds != 600 || all.Weekly[1] != (focusPoint{jan, 1320}) {
		t.Fatal(all)
	}
	if len(all.Tasks) != 2 || all.Tasks[0].ID != task.ID || all.Tasks[0].Seconds != 1800 || !all.Tasks[0].Available || all.Lists[0].ID != 1 || all.Lists[0].Seconds != 1800 || all.Lists[1].Seconds != 120 {
		t.Fatal(all)
	}
	past := checkInsightFocus(t, db, at(42), dec, dec)
	if past.Count != 1 || past.Seconds != 600 || past.Today != 1320 || past.History.Items[0].Seconds != 600 || past.History.Items[0].Note != "已完成" {
		t.Fatal(past)
	}
	f = focusWrite(t, db, at(43), f, focusCommand{Action: "discard"})
	_, err = db.Exec("UPDATE task_meta SET archived_at=? WHERE record_id=?", at(44).Unix(), task.ID)
	alertCheck(t, err)
	archived := checkInsightFocus(t, db, at(45), jan, jan)
	if archived.History.Items[0].Available || archived.Tasks[0].Available || archived.Seconds != 1200 {
		t.Fatal(archived)
	}
	_, err = db.Exec("DELETE FROM records WHERE id=?", task.ID)
	alertCheck(t, err)
	removed := checkInsightFocus(t, db, at(46), jan, jan)
	if removed.History.Items[0].Title != task.Title || removed.History.Items[0].Available || removed.Tasks[0].Name != "已移除任务" || removed.Lists[0].ID != 0 {
		t.Fatal(removed)
	}
	focusWrite(t, db, at(47), f, focusCommand{Action: "delete", ID: removed.History.Items[0].ID})
	empty := checkInsightFocus(t, db, at(48), dec, jan)
	if empty.Average != nil || empty.Count != 0 || empty.Seconds != 0 || len(empty.History.Items) != 0 {
		t.Fatal(empty)
	}
}

func TestInsightFocusNoValidSecondsAndCappedTimer(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := time.Date(2026, 5, 17, 10, 0, 0, 0, time.UTC)
	day := habitISO(now)
	empty := checkInsightFocus(t, db, now, day, day)
	if empty.Count != 0 || empty.Average != nil || len(empty.Daily) != 1 || empty.Daily[0].Seconds != 0 {
		t.Fatal(empty)
	}
	f := focusRead(t, db, now, "")
	f = focusWrite(t, db, now, f, focusCommand{Action: "start", Mode: "countup"})
	f = focusWrite(t, db, now, f, focusCommand{Action: "finish"})
	f = focusWrite(t, db, now, f, focusCommand{Action: "start", Mode: "short"})
	f = focusWrite(t, db, now.Add(time.Minute), f, focusCommand{Action: "skip"})
	empty = checkInsightFocus(t, db, now.Add(time.Minute), day, day)
	if empty.Count != 0 || empty.Average != nil || len(empty.History.Items) != 0 {
		t.Fatal(empty)
	}
	focusWrite(t, db, now.Add(2*time.Minute), f, focusCommand{Action: "start", Mode: "pomodoro", Minutes: 1})
	// 故意不触发调度器。只读报表最多计到目标时间，不落库也不提前结束会话。
	capped := checkInsightFocus(t, db, now.Add(time.Hour), day, day)
	if capped.Seconds != 60 || capped.Count != 1 || capped.Hours[10] != 60 || capped.History.Items[0].State != "running" {
		t.Fatal(capped)
	}
}

func TestInsightFocusDST(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	alertCheck(t, err)
	for _, tc := range []struct {
		date            string
		hours, one, two int64
	}{{"2024-03-10", 23, 1, 0}, {"2024-11-03", 25, 2, 1}} {
		t.Run(tc.date, func(t *testing.T) {
			db := openAlertDB(t, ":memory:")
			day := dayStart(habitDate(tc.date), loc)
			end := day.AddDate(0, 0, 1)
			f := focusRead(t, db, day, "")
			f = focusWrite(t, db, day, f, focusCommand{Action: "start", Mode: "countup"})
			focusWrite(t, db, end, f, focusCommand{Action: "finish"})
			r := checkInsightFocus(t, db, end, tc.date, tc.date)
			if r.Seconds != tc.hours*3600 || r.Today != 0 || r.Count != 1 || r.Hours[1] != tc.one*3600 || r.Hours[2] != tc.two*3600 {
				t.Fatal(r)
			}
		})
	}
}

func TestInsightFocusPagination(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	now := time.Date(2024, 2, 29, 9, 0, 0, 0, time.UTC)
	day := habitISO(now)
	f := focusRead(t, db, now, "")
	for i := 0; i < 41; i++ {
		f = focusWrite(t, db, now, f, focusCommand{Action: "start", Mode: "countup"})
		now = now.Add(time.Second)
		f = focusWrite(t, db, now, f, focusCommand{Action: "finish"})
	}
	report := checkInsightFocus(t, db, now, day, day)
	if report.Count != 41 || report.Seconds != 41 || len(report.History.Items) != 40 || !report.History.More {
		t.Fatal(report)
	}
	result, err := insightGet(db, "section=focusRows&range=custom&from="+day+"&to="+day+"&offset=40", now)
	alertCheck(t, err)
	last := result.(map[string]any)["data"].(focusPage)
	if last.More || len(last.Items) != 1 || last.Items[0].ID != 1 {
		t.Fatal(last)
	}
}
