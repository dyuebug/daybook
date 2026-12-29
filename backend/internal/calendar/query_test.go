package calendar

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCalendarRangePlan(t *testing.T) {
	db := openTestDB(t, filepath.Join(t.TempDir(), "plan.db"))
	w, err := NewWindow("2026-01-10", "2026-01-17", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	for _, ids := range [][]string{nil, {"1", "2"}} {
		query, args, err := candidateQuery(w, ids)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatal(err)
		}
		var steps []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			steps = append(steps, detail)
		}
		if err = rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
		plan := strings.Join(steps, " | ")
		t.Log(plan)
		if !strings.Contains(plan, "calendar_events_dates") || !strings.Contains(plan, "calendar_events_series") ||
			(!strings.Contains(plan, "calendar_events_start") && !strings.Contains(plan, "calendar_events_end")) {
			t.Fatal("缺少日期、时段或系列索引", plan)
		}
	}
}

func TestCalendarCandidateLimit(t *testing.T) {
	db := openTestDB(t, filepath.Join(t.TempDir(), "limit.db"))
	_, err := db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<10001)
 INSERT INTO calendar_events(uid,calendar_id,title,busy,all_day,start_date,end_date,created_at,updated_at)
 SELECT 'fixture-'||i,1,'密集日程',1,1,'2026-01-10','2026-01-11',1,1 FROM seq`)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWindow("2026-01-10", "2026-01-11", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if items, err := Candidates(t.Context(), tx, w, nil); err != ErrLimit || len(items) != 0 {
		t.Fatal("候选超限必须明确拒绝", len(items), err)
	}
}
