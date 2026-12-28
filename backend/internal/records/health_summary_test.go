package records_test

import (
	"fmt"
	"testing"

	"daybook/backend/internal/records"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

func TestHealthReportTrends(t *testing.T) {
	a := newHealthAPI(t)
	const path = "/api/health?view=trends"
	for _, query := range []string{"&id=1", "&offset=0", "&metric=%20", "&from=2023-01-01&to=2024-01-03", "&view=summary"} {
		a.call(400, path+query, "")
	}
	a.call(409, path+"&instance=other", "")
	a.post(200, "water", `"action":"drink","amount":250,"date":"2024-02-29"`)
	got := a.call(200, path+"&from=2024-02-29&metric=water", "")
	if got.Metric != "water" || got.Summary.Count != 1 || *got.Summary.Latest != 250 || got.Items != nil || got.Overview != nil {
		t.Fatal(got)
	}
	if _, err := a.db.Exec("UPDATE health_metrics SET hidden=1 WHERE code!='weight'"); err != nil {
		t.Fatal(err)
	}
	got = a.call(200, path+"&metric=water", "")
	if got.Metric != "weight" || len(got.Metrics) != 1 || got.Metrics[0].Version == 0 || got.Summary.Count != 0 {
		t.Fatal(got)
	}
	if _, err := a.db.Exec("UPDATE health_metrics SET hidden=1"); err != nil {
		t.Fatal(err)
	}
	if got := a.call(200, path, ""); got.Metric != "" || len(got.Metrics) != 0 || got.Summary.Latest != nil {
		t.Fatal(got)
	}
}

func TestHealthSummaryReadings(t *testing.T) {
	a := newHealthAPI(t)
	const path = "/api/health?view=summary"
	for _, query := range []string{"&id=1", "&metric=unknown", "&from=2023-01-01&to=2024-01-03", "&view=summary"} {
		a.call(400, path+query, "")
	}
	empty := a.call(200, path, "")
	if empty.Metric != "water" || empty.Today == "" || empty.Clock == "" || empty.From != empty.Today || empty.To != empty.Today ||
		empty.Summary.Latest != nil || empty.Summary.Average != nil || empty.Summary.Points == nil || len(empty.Overview) != len(empty.Metrics) {
		t.Fatal(empty)
	}
	for _, m := range empty.Metrics {
		if m.Code == "water" && (m.Trend != "higher" || m.Minimum == nil || *m.Minimum != 2000 || m.Maximum != nil) {
			t.Fatal(m)
		}
	}
	for i, v := range []int{66, 60, 63} {
		day, clock := "2024-02-29", "09:00"
		if i == 0 {
			day = "2024-03-02"
		}
		if i == 2 {
			clock = "12:00"
		}
		a.post(200, fmt.Sprintf("w%d", i), fmt.Sprintf(`"action":"create","metric":"weight","amount":%d,"date":%q,"time":%q`, v, day, clock))
	}
	a.post(200, "zero", fmt.Sprintf(`"action":"create","metric":"steps","amount":0,"date":%q,"time":"00:00"`, empty.Today))
	for i := 0; i < 2; i++ {
		a.post(200, fmt.Sprintf("bp%d", i), fmt.Sprintf(`"action":"create","metric":"bloodPressure","amount":%d,"secondary":%d,"date":%q,"time":"00:00"`, 120-i*2, 80+i*2, empty.Today))
	}
	weight := a.call(200, path+"&from=2024-02-29&to=2024-03-02&metric=weight", "")
	s := weight.Summary
	if s.Count != 3 || s.Days != 2 || len(s.Points) != 2 || s.Points[0].Amount != 61.5 || s.Points[0].Count != 2 || s.Points[1].Date != "2024-03-02" ||
		*s.Latest != 66 || *s.Change != 3 || *s.Average != 63 || *s.Minimum != 60 || *s.Maximum != 66 || s.LatestSecondary != nil {
		t.Fatal(s)
	}
	if o := weight.Overview["steps"]; o.Count != 1 || o.Amount == nil || *o.Amount != 0 || weight.Overview["weight"].Amount != nil {
		t.Fatal(weight.Overview)
	}
	if o := weight.Overview["bloodPressure"]; o.Count != 2 || *o.Amount != 118 || *o.Secondary != 82 || o.Time != "00:00" {
		t.Fatal(o)
	}
	bp := a.call(200, path+"&metric=bloodPressure", "").Summary
	if bp.Count != 2 || bp.Days != 1 || *bp.Change != -2 || *bp.ChangeSecondary != 2 || *bp.LatestSecondary != 82 ||
		*bp.Average != 119 || *bp.AverageSecondary != 81 || *bp.Points[0].Secondary != 81 {
		t.Fatal(bp)
	}
}

func TestHealthSummaryLegacyClockAndRepeatedHour(t *testing.T) {
	a := newHealthAPI(t)
	const path = "/api/health?view=summary&metric=weight"
	day := a.call(200, path, "").Today
	// 旧测量只有时分。新测量即使在 UTC 的前一天也应按本地日期排序。
	old := testutil.Save(t, a.db, records.Record{Kind: "weight", Title: "体重", Date: day, Time: "21:00", Amount: 66})
	if _, err := a.db.Exec("UPDATE health_details SET measured_at=NULL,timezone='' WHERE record_id=?", old.ID); err != nil {
		t.Fatal(err)
	}
	a.post(200, "midnight", fmt.Sprintf(`"action":"create","metric":"weight","amount":60,"date":%q,"time":"00:00"`, day))
	got := a.call(200, path, "")
	if len(got.Items) != 2 || got.Items[0].ID != old.ID || got.Items[0].MeasuredAt != "" ||
		*got.Summary.Latest != 66 || *got.Summary.Change != 6 || *got.Overview["weight"].Amount != 66 {
		t.Fatalf("mixed precision: %+v", got)
	}
	if err := tasks.SetTimezone(a.db, "America/New_York"); err != nil {
		t.Fatal(err)
	}
	a.post(200, "later", `"action":"create","metric":"weight","amount":61,"measuredAt":"2024-11-03T01:10:01-05:00"`)
	a.post(200, "earlier", `"action":"create","metric":"weight","amount":62,"measuredAt":"2024-11-03T01:50:02-04:00"`)
	got = a.call(200, path+"&from=2024-11-03", "")
	if len(got.Items) != 2 || got.Items[0].Amount != 61 || *got.Summary.Change != -1 {
		t.Fatalf("repeated hour: %+v", got)
	}
}

func TestHealthSummaryTotals(t *testing.T) {
	a := newHealthAPI(t)
	read := func(metric string) healthResponse {
		t.Helper()
		return a.call(200, "/api/health?view=summary&from=2024-01-01&to=2024-01-03&metric="+metric, "")
	}
	a.post(200, "run", `"action":"create","metric":"sport","amount":20,"date":"2024-01-01","time":"09:00","distance":3.5,"kcal":100`)
	a.post(200, "swim", `"action":"create","metric":"sport","amount":10,"date":"2024-01-01","time":"10:00"`)
	a.post(200, "run2", `"action":"create","metric":"sport","amount":20,"date":"2024-01-03","time":"09:00","distance":1`)
	if s := read("sport").Summary; s.Count != 3 || s.Days != 2 || *s.Latest != 20 || *s.Change != -10 || *s.Average != 25 {
		t.Fatal(s)
	}
	if d := read("distance"); len(d.Items) != 2 || *d.Summary.Average != 2.25 || d.Items[0].Metric != "sport" {
		t.Fatal(d)
	}
	if k := read("kcal"); len(k.Items) != 1 || *k.Summary.Average != 100 || k.Summary.Change != nil {
		t.Fatal(k)
	}
	a.post(200, "taken", `"action":"create","metric":"med","title":"甲","date":"2024-01-01","time":"09:00","done":true`)
	a.post(200, "pending", `"action":"create","metric":"med","title":"乙","date":"2024-01-01","time":"10:00"`)
	if s := read("med").Summary; s.Count != 2 || *s.Latest != 1 || s.Points[0].Amount != 1 {
		t.Fatal(s)
	}
	for i := 0; i < 51; i++ {
		a.post(200, fmt.Sprintf("glass%d", i), `"action":"drink","amount":10,"date":"2024-01-01"`)
	}
	for _, offset := range []string{"", "&offset=50"} {
		w := read("water" + offset)
		if w.More != (offset == "") || len(w.Items) != map[string]int{"": 50, "&offset=50": 1}[offset] ||
			w.Summary.Count != 51 || *w.Summary.Latest != 510 || *w.Summary.Average != 510 || w.Summary.Change != nil {
			t.Fatal(w.Summary)
		}
	}
}

func TestHealthRestoreOriginalAndProjection(t *testing.T) {
	a := newHealthAPI(t)
	h := testutil.Save(t, a.db, records.Record{Kind: "habit", Title: "饮水", Date: "2024-02-01"})
	if _, err := a.db.Exec(`UPDATE habit_goals SET kind='quantity',unit='mL',target=2000000 WHERE record_id=?;
		INSERT INTO habit_health_links(record_id,valid_from,metric,mode) VALUES(?,'2024-02-10','water','sum')`, h.ID, h.ID); err != nil {
		t.Fatal(err)
	}
	x := a.post(200, "drink", `"action":"drink","amount":250,"date":"2024-02-29"`)
	d := a.post(200, "del", fmt.Sprintf(`"action":"delete","id":%d,"version":1`, x.ID))
	fields := fmt.Sprintf(`"action":"restore","id":%d,"version":%d`, x.ID, d.Version)
	a.post(400, "modified", fields+`,"amount":500`)
	a.post(409, "old", fmt.Sprintf(`"action":"restore","id":%d,"version":1`, x.ID))
	if _, err := a.db.Exec(`CREATE TEMP TRIGGER no_restore BEFORE INSERT ON habit_entries BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	a.post(500, "undo", fields)
	a.number(1, "SELECT count(*) FROM health_details WHERE record_id=? AND deleted_at IS NOT NULL AND version=2", x.ID)
	a.number(0, "SELECT count(*) FROM task_requests WHERE request_id='undo'")
	a.number(0, "SELECT count(*) FROM habit_entries WHERE record_id=?", h.ID)
	if _, err := a.db.Exec("DROP TRIGGER no_restore"); err != nil {
		t.Fatal(err)
	}
	for _, repeated := range []bool{false, true} {
		r := a.post(200, "undo", fields)
		if r.ID != x.ID || r.Item.ID != x.ID || r.Version != 3 || r.Replayed != repeated || r.Item.Amount != 250 ||
			len(r.AffectedHabits) != 1 || r.AffectedHabits[0] != h.ID || len(r.AffectedDates) != 1 || r.AffectedDates[0] != "2024-02-29" {
			t.Fatal(r)
		}
	}
	a.post(409, "duplicate", fields)
	a.number(250000, "SELECT amount FROM habit_entries WHERE record_id=? AND date='2024-02-29'", h.ID)
	a.number(0, "SELECT count(*) FROM habit_events WHERE record_id=?", h.ID)
	a.number(1, "SELECT count(*) FROM records WHERE kind='water'")
}

func TestHealthRestoreSleepOverlap(t *testing.T) {
	a := newHealthAPI(t)
	x := a.post(200, "sleep", `"action":"create","metric":"sleep","date":"2023-12-31","time":"23:00","endDate":"2024-01-01","endTime":"07:00"`)
	if s := a.call(200, "/api/health?view=summary&from=2024-01-01&metric=sleep", "").Summary; s.Count != 1 || *s.Latest != 480 {
		t.Fatal(s)
	}
	a.post(200, "del", fmt.Sprintf(`"action":"delete","id":%d,"version":1`, x.ID))
	a.post(200, "sleep2", `"action":"create","metric":"sleep","date":"2024-01-01","time":"06:00","endDate":"2024-01-01","endTime":"08:00"`)
	a.post(400, "undo", fmt.Sprintf(`"action":"restore","id":%d,"version":2`, x.ID))
	a.number(1, "SELECT count(*) FROM health_details WHERE record_id=? AND deleted_at IS NOT NULL AND version=2", x.ID)
	a.number(0, "SELECT count(*) FROM task_requests WHERE request_id='undo'")
}

func TestHealthSummaryLinkedToday(t *testing.T) {
	a := newHealthAPI(t)
	const path = "/api/health?view=summary&from=2024-01-01&to=2024-01-02&metric="
	today := a.call(200, path+"water", "").Today
	h := testutil.Save(t, a.db, records.Record{Kind: "habit", Title: "喝水", Date: "2024-01-01"})
	if _, err := a.db.Exec(`UPDATE habit_goals SET kind='quantity',unit='mL',target=250000 WHERE record_id=?;
		INSERT INTO habit_health_links(record_id,valid_from,metric,mode) VALUES(?,'2024-01-01','water','sum')`, h.ID, h.ID); err != nil {
		t.Fatal(err)
	}
	check := func(amount float64, done bool) {
		t.Helper()
		s := a.call(200, path+"water", "")
		if s.Summary.Count != 0 || len(s.LinkedHabits) != 1 {
			t.Fatal(s)
		}
		v := s.LinkedHabits[0]
		if v.ID != h.ID || v.Name != "喝水" || v.Mode != "sum" || !v.Day.Planned || v.Day.Done != done || v.Day.Amount != amount {
			t.Fatal(v)
		}
	}
	check(0, false)
	r := a.post(200, "glass", fmt.Sprintf(`"action":"drink","amount":250,"date":%q`, today))
	check(250, true)
	if len(a.call(200, path+"sport", "").LinkedHabits) != 0 {
		t.Fatal("其他指标混入饮水习惯")
	}
	a.post(200, "delete", fmt.Sprintf(`"action":"delete","id":%d,"version":%d`, r.ID, r.Version))
	check(0, false)
}
