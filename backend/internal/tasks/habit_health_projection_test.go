package tasks

import (
	"errors"
	"fmt"
	"testing"
)

func TestHealthLinkSportInputRequiresSelectedField(t *testing.T) {
	const day = "2026-01-01"
	now := habitDate(day)
	for _, tc := range []struct {
		metric, unit                 string
		distance, kcal               float64
		missingDistance, missingKcal float64
	}{
		{"sport", "分钟", 0, 0, 0, 0},
		{"distance", "km", 0.5, 0, 0, 20},
		{"kcal", "kcal", 0, 20, 0.5, 0},
	} {
		t.Run(tc.metric, func(t *testing.T) {
			db := openAlertDB(t, ":memory:")
			g := habitGoal{Kind: "daily", Target: 2, Unit: tc.unit, RecordType: "quantity"}
			h := newHabit(t, db, now, habitDef{Name: tc.metric, Icon: "bike", StartDate: day, Goal: g})
			out := habitCall(t, db, now, habitRequest{Action: "link", RequestID: "link-" + tc.metric, ID: h.ID, Version: h.Version, Metric: tc.metric, Mode: "sum", ValidFrom: day}, nil)
			tx, err := db.Begin()
			alertCheck(t, err)
			defer tx.Rollback()
			validate := func(distance, kcal float64) error {
				return ValidateHealthHabit(tx, h.ID, out.Items[0].Version, "sport", day, distance, kcal)
			}
			alertCheck(t, validate(tc.distance, tc.kcal))
			if tc.metric != "sport" {
				if err := validate(tc.missingDistance, tc.missingKcal); !errors.Is(err, ErrInvalid) {
					t.Fatalf("未填写对应运动字段时应拒绝写入，得到 %v", err)
				}
			}
		})
	}
}

// 一笔运动可同时贡献分钟与距离，血压一天多次仍只记一次。
// 直接检查兼容投影和手动事件，避免仅凭页面汇总掩盖重复来源。
func TestHealthLinkProjectionLifecycle(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2026-01-01")
	const day = "2025-12-31"
	_, err := db.Exec(`INSERT INTO records VALUES
		(101,'sport','散步','2025-12-31','07:00','','',20,1.2,80,0,0,1),
		(102,'sport','跑步','2025-12-31','18:30','','',10,1.4,45,0,0,1),
		(103,'health','血压','2025-12-31','08:30','','',116,0,0,0,0,1),
		(104,'health','血压','2025-12-31','20:30','','',118,0,0,0,0,1);
		INSERT INTO health_details(record_id,metric,secondary) VALUES
		(101,'sport',NULL),(102,'sport',NULL),(103,'bloodPressure',74),(104,'bloodPressure',78)`)
	alertCheck(t, err)

	link := func(metric, mode, icon, unit string, target float64) int64 {
		g := habitGoal{Kind: "daily", Target: target, Unit: unit, RecordType: "quantity"}
		if mode == "exists" {
			g.RecordType = "boolean"
		}
		h := newHabit(t, db, now, habitDef{Name: metric, Icon: icon, StartDate: day, Goal: g})
		req := habitRequest{Action: "link", RequestID: "link-" + metric, ID: h.ID, Version: h.Version, Metric: metric, Mode: mode, ValidFrom: day}
		habitCall(t, db, now, req, nil)
		habitCall(t, db, now, req, nil)
		return h.ID
	}
	duration := link("sport", "sum", "bike", "分钟", 30)
	distance := link("distance", "sum", "footprints", "km", 2)
	pressure := link("bloodPressure", "exists", "heart-pulse", "次", 1)
	check := func(id int64, amount float64, done bool) {
		t.Helper()
		out := habitHomeGet(t, db, now, fmt.Sprintf("&id=%d&date=%s", id, day))
		if len(out.Events) != 0 || out.Link == nil {
			t.Fatalf("错误来源 %d %+v", id, out.Events)
		}
		for _, h := range out.Items {
			if h.ID == id {
				if h.Day.Amount != amount || h.Day.Done != done || h.Day.Recorded != (amount > 0) {
					t.Fatal(h.Day)
				}
				return
			}
		}
		t.Fatalf("缺少习惯 %d", id)
	}
	check(duration, 30, true)
	check(distance, 2.6, true)
	check(pressure, 1, true)

	// 解除日是半开区间的结束点。当天起恢复手动记录，此前的原件仍可继续修正。
	current := habitGet(t, db, now, duration)
	var version int64
	for _, h := range current.Items {
		if h.ID == duration {
			version = h.Version
		}
	}
	req := habitRequest{ID: duration, Version: version, Action: "unlink", RequestID: "unlink-today", ValidFrom: "2026-01-01"}
	habitCall(t, db, now, req, nil)
	habitCall(t, db, now, req, nil)
	if out := habitGet(t, db, now, duration); out.Link != nil || len(out.Links) != 1 || out.Links[0].Until != "2026-01-01" {
		t.Fatal(out.Links)
	}

	update := func(metric, query string) {
		t.Helper()
		tx, e := db.Begin()
		alertCheck(t, e)
		defer tx.Rollback()
		_, e = tx.Exec(query)
		alertCheck(t, e)
		_, e = RefreshHealthHabits(tx, metric, day, now)
		alertCheck(t, e)
		alertCheck(t, tx.Commit())
	}
	update("sport", "UPDATE records SET amount=5,distance=0 WHERE id=101")
	check(duration, 15, false)
	check(distance, 1.4, false)
	update("bloodPressure", "UPDATE health_details SET deleted_at=1 WHERE record_id=103")
	check(pressure, 1, true)
	update("bloodPressure", "UPDATE health_details SET deleted_at=1 WHERE record_id=104")
	check(pressure, 0, false)
	update("bloodPressure", "UPDATE health_details SET deleted_at=NULL WHERE record_id=103")
	check(pressure, 1, true)
	for query, want := range map[string]int{
		"SELECT count(*) FROM habit_events":       0,
		"SELECT count(*) FROM health_details":     4,
		"SELECT count(*) FROM habit_entries":      3,
		"SELECT count(*) FROM checks":             1,
		"SELECT count(*) FROM habit_health_links": 3,
	} {
		var n int
		alertCheck(t, db.QueryRow(query).Scan(&n))
		if n != want {
			t.Fatalf("%s = %d, want %d", query, n, want)
		}
	}
}
