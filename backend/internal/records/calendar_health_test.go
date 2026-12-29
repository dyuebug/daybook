package records_test

import (
	"context"
	"fmt"
	"testing"

	"daybook/backend/internal/records"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

func calendarHealthRows(t *testing.T, a healthAPI, from, until string) map[string]records.CalendarHealthRow {
	t.Helper()
	tx, err := a.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	out := map[string]records.CalendarHealthRow{}
	err = records.ReadCalendarHealth(context.Background(), tx, from, until, func(r records.CalendarHealthRow) error {
		key := r.Metric + ":" + r.Date
		if _, ok := out[key]; ok {
			t.Fatalf("重复日摘要 %s", key)
		}
		out[key] = r
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCalendarHealthPrecision(t *testing.T) {
	a := newHealthAPI(t)
	old := testutil.Save(t, a.db, records.Record{Kind: "weight", Title: "原体重", Date: "2024-02-29", Time: "21:00", Amount: 66})
	if _, err := a.db.Exec("UPDATE health_details SET measured_at=NULL,timezone='' WHERE record_id=?", old.ID); err != nil {
		t.Fatal(err)
	}
	a.post(200, "midnight", `"action":"create","metric":"weight","amount":60,"date":"2024-02-29","time":"00:00"`)
	a.post(200, "zero", `"action":"create","metric":"steps","amount":0,"date":"2024-02-29","time":"10:00"`)
	a.post(200, "sleep", `"action":"create","metric":"sleep","date":"2024-02-28","time":"23:00","endDate":"2024-02-29","endTime":"07:00"`)
	a.post(200, "bp", `"action":"create","metric":"bloodPressure","amount":120,"secondary":80,"date":"2024-02-29","time":"10:30"`)
	if err := tasks.SetTimezone(a.db, "America/New_York"); err != nil {
		t.Fatal(err)
	}
	a.post(200, "later", `"action":"create","metric":"weight","amount":61,"measuredAt":"2024-11-03T01:10:01-05:00"`)
	a.post(200, "earlier", `"action":"create","metric":"weight","amount":62,"measuredAt":"2024-11-03T01:50:02-04:00"`)
	got := calendarHealthRows(t, a, "2024-02-28", "2024-11-04")
	if len(got) != 5 {
		t.Fatal(got)
	}
	for key, want := range map[string]float64{"weight:2024-02-29": 66, "weight:2024-11-03": 61, "steps:2024-02-29": 0, "sleep:2024-02-29": 480, "bloodPressure:2024-02-29": 120} {
		row := got[key]
		if row.Value == nil || *row.Value != want {
			t.Fatal(key, row)
		}
	}
	bp := got["bloodPressure:2024-02-29"]
	if bp.Secondary == nil || *bp.Secondary != 80 || got["weight:2024-11-03"].Clock != "01:10" || got["weight:2024-02-29"].Clock != "21:00" {
		t.Fatal(got)
	}
}

func TestCalendarHealthAggregate(t *testing.T) {
	a := newHealthAPI(t)
	for i := range 51 {
		a.post(200, fmt.Sprintf("glass%d", i), `"action":"drink","amount":10,"date":"2024-02-29"`)
	}
	a.post(200, "second", `"action":"drink","amount":100,"date":"2024-03-01"`)
	a.post(200, "swim", `"action":"create","metric":"sport","amount":20,"date":"2024-02-29","time":"10:30","distance":2.5,"kcal":100`)
	a.post(200, "run", `"action":"create","metric":"sport","amount":15,"date":"2024-02-29","time":"11:00"`)
	got := calendarHealthRows(t, a, "2024-02-29", "2024-03-01")
	water, sport := got["water:2024-02-29"], got["sport:2024-02-29"]
	if len(got) != 2 || water.Count != 51 || water.Value == nil || *water.Value != 510 || water.Unit != "mL" || sport.Count != 2 || sport.Value == nil || *sport.Value != 35 || sport.Unit != "分钟" || sport.Clock != "" {
		t.Fatal(got)
	}
}
