package tasks

import (
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestHabitExportConsentAndLimit(t *testing.T) {
	db := openAlertDB(t, filepath.Join(t.TempDir(), "daybook.db"))
	alertCheck(t, SetTimezone(db, "UTC"))
	const day = "2025-01-01"
	now := habitDate(day)
	h := newHabit(t, db, now, habitDef{Name: "阅读", Icon: "book-open", StartDate: day,
		Goal: habitGoal{Kind: "quantity", Target: 10, Unit: "页"}})
	instance := testHabitReport(t, db, now, "range=today").Instance
	const route = "/api/tasks/habit-export?range=today"
	path := route + "&instance=" + instance
	_, err := db.Exec("INSERT INTO habit_events(record_id,date,action,amount,note) VALUES(?,?,'legacy_daily',1500,'私人备注')", h.ID, day)
	alertCheck(t, err)
	_, err = db.Exec("UPDATE health_metrics SET hidden=1 WHERE code='weight'")
	alertCheck(t, err)
	for _, q := range []string{route, path + "&id=0", path + "&view=streak", path + "&events=0", path + "&notes=1",
		path + "&events=1&events=1", path + "&metric=weight", path + "&metric=unknown", path + "&metric=water&metric=med"} {
		if _, err := habitReportAt(db, httptest.NewRequest("GET", q, nil), now); !errors.Is(err, ErrInvalid) {
			t.Fatal(q, err)
		}
	}
	if _, err = habitReportAt(db, httptest.NewRequest("GET", route+"&instance=another", nil), now); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if v := testReportResponse(t, db, now, path).Export; v == nil || len(v.Events)+len(v.Measurements) != 0 {
		t.Fatal(v)
	}
	events := testReportResponse(t, db, now, path+"&events=1").Export.Events
	if len(events) != 1 || events[0].Amount != 1.5 || events[0].Note != "" || events[0].Unit != "页" || events[0].At != nil {
		t.Fatal(events)
	}
	withNotes, err := habitReportAt(db, httptest.NewRequest("GET", path+"&events=1&notes=1", nil), now)
	alertCheck(t, err)
	if withNotes.Export.Events[0].Note != "私人备注" {
		t.Fatal("未导出已选备注")
	}
	// 直接构造上限数量，避免上万次写入请求。所有原件都在临时数据库中。
	_, err = db.Exec("WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<?) "+
		"INSERT INTO habit_events(record_id,date,action,amount) SELECT ?,?,'check',1000 FROM seq", exportLimit-1, h.ID, day)
	alertCheck(t, err)
	if got := len(testReportResponse(t, db, now, path+"&events=1").Export.Events); got != exportLimit {
		t.Fatal(got)
	}
	_, err = db.Exec("INSERT INTO habit_events(record_id,date,action,amount) VALUES(?,?,'check',1000)", h.ID, day)
	alertCheck(t, err)
	if _, err = habitReportAt(db, httptest.NewRequest("GET", path+"&events=1", nil), now); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}
