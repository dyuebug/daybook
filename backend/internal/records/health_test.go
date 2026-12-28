package records_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

type healthItem struct {
	Body                                                  string
	ID, Version                                           int64
	Metric, Date, Time, Timezone, MeasuredAt, EndAt, Unit string
	Amount, Secondary, BMI                                float64
}
type healthResponse struct {
	MoodMetric                     string
	ID, Version                    int64
	Instance                       string
	Today, Clock, Metric, From, To string
	More                           bool
	Overview                       map[string]struct {
		Amount, Secondary *float64
		Count             int
		Time              string
	}
	LinkedHabits []struct {
		ID         int64
		Name, Mode string
		Day        struct {
			Amount        float64
			Planned, Done bool
		}
	}
	Summary struct {
		Latest, Change, Average, Minimum, Maximum          *float64
		LatestSecondary, ChangeSecondary, AverageSecondary *float64
		Count, Days                                        int
		Points                                             []struct {
			Date      string
			Amount    float64
			Secondary *float64
			Count     int
		}
	}
	Item    healthItem
	Items   []healthItem
	Metrics []struct {
		Code             string
		Trend            string
		Minimum, Maximum *float64
		Hidden           bool
		Version          int64
	}
	Replayed       bool
	AffectedDates  []string
	AffectedHabits []int64
}

type healthAPI struct {
	t        *testing.T
	db       *sql.DB
	instance string
}

func newHealthAPI(t *testing.T) healthAPI {
	t.Helper()
	db := testutil.Open(t)
	if err := tasks.SetTimezone(db, "Asia/Shanghai"); err != nil {
		t.Fatal(err)
	}
	return healthAPI{t, db, storage.Pref(db, "tasks.instance")}
}

func (a healthAPI) call(status int, path, body string) healthResponse {
	a.t.Helper()
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	records.ServeHTTP(a.db, w, r)
	if w.Code != status {
		a.t.Fatalf("%s %s: status %d want %d: %s", method, path, w.Code, status, w.Body.String())
	}
	var out healthResponse
	if status == 200 && strings.HasPrefix(path, "/api/health") {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			a.t.Fatal(err)
		}
		if out.Instance != a.instance {
			a.t.Fatal("missing instance")
		}
	}
	return out
}

func (a healthAPI) post(status int, key, fields string) healthResponse {
	a.t.Helper()
	return a.call(status, "/api/health", fmt.Sprintf(`{"requestId":%q,"instance":%q,%s}`, key, a.instance, fields))
}

func (a healthAPI) number(want int64, query string, args ...any) {
	a.t.Helper()
	var n int64
	if err := a.db.QueryRow(query, args...).Scan(&n); err != nil || n != want {
		a.t.Fatalf("%s: got %d want %d err=%v", query, n, want, err)
	}
}

func TestHealthMeasurementHistory(t *testing.T) {
	a := newHealthAPI(t)
	a.post(200, "height", `"action":"create","metric":"height","amount":180,"measuredAt":"2024-02-28T16:00:00Z"`)
	weight := a.post(200, "morning", `"action":"create","metric":"weight","amount":81,"date":"2024-02-29","time":"07:30"`)
	if weight.Item.BMI != 25 || weight.Item.MeasuredAt != "2024-02-28T23:30:00Z" || weight.Item.Timezone != "Asia/Shanghai" {
		t.Fatalf("weight %+v", weight)
	}
	a.post(200, "night", `"action":"create","metric":"weight","amount":79,"date":"2024-02-29","time":"20:00"`)
	got := a.call(200, "/api/health?metric=weight&from=2024-02-29", "")
	if len(got.Items) != 2 || got.Items[0].Amount != 79 || got.Items[1].ID != weight.ID {
		t.Fatalf("measurements %+v", got)
	}
	a.post(400, "bp", `"action":"create","metric":"bloodPressure","amount":120,"date":"2024-03-01","time":"10:30"`)
	bp := a.post(200, "bp", `"action":"create","metric":"bloodPressure","amount":120,"secondary":80,"date":"2024-03-01","time":"10:30"`)
	if bp.Item.Secondary != 80 || bp.Item.Amount != 120 || bp.Item.Unit != "mmHg" {
		t.Fatalf("paired values %+v", bp)
	}
	a.call(409, "/api/delete", fmt.Sprintf(`{"id":%d}`, bp.ID))
	a.number(1, "SELECT count(*) FROM health_details WHERE record_id=? AND deleted_at IS NULL", bp.ID)
	a.post(400, "bad", `"action":"create","metric":"steps","amount":1.1,"date":"2024-03-01","time":"10:30"`)
	a.post(400, "missing", `"action":"create","metric":"weight","amount":81,"date":"2024-02-29"`)
	a.call(400, "/api/health?from=2024-02-30", "")
	a.call(409, "/api/health?instance=other", "")
	a.call(409, "/api/health", `{"action":"delete","id":1,"version":1,"instance":"other","requestId":"unknown"}`)
	a.call(400, "/api/health", `{"action":"create"}`)
}

func TestHealthMoodHistoryAndHabit(t *testing.T) {
	a := newHealthAPI(t)
	const target = `"action":"metric","version":1,"definition":{"code":"mood","name":"心情","unit":"分","aggregation":"measurement","trend":"range","minimum":2,"maximum":`
	a.post(400, "mood-range", target+"6}")
	a.post(200, "mood-range", target+"5}")
	h := testutil.Save(t, a.db, records.Record{Kind: "habit", Title: "记录心情", Date: "2024-02-01"})
	if _, err := a.db.Exec(`INSERT INTO habit_health_links(record_id,valid_from,metric,mode)
		VALUES(?,'2024-02-01','mood','exists')`, h.ID); err != nil {
		t.Fatal(err)
	}
	base := `"action":"create","metric":"mood","date":"2024-02-29","time":"09:00","body":"慢慢来","amount":`
	for _, amount := range []string{"0", "-1", "1.5", "6"} {
		a.post(400, "morning", base+amount)
	}
	first := a.post(200, "morning", base+"1")
	again := a.post(200, "morning", base+"1")
	if first.Item.Unit != "分" || first.Item.Body != "慢慢来" || !again.Replayed || again.ID != first.ID ||
		len(first.AffectedHabits) != 1 || first.AffectedHabits[0] != h.ID {
		t.Fatal(first, again)
	}
	a.post(409, "morning", base+"2")
	last := a.post(200, "evening", strings.Replace(base, "09:00", "20:00", 1)+"5")
	history := a.call(200, "/api/health?view=summary&metric=mood&from=2024-02-29", "")
	if history.MoodMetric != "mood" || len(history.Items) != 2 || history.Items[0].ID != last.ID ||
		*history.Summary.Latest != 5 || *history.Summary.Average != 3 || history.Summary.Days != 1 {
		t.Fatal(history)
	}
	a.number(1000, "SELECT amount FROM habit_entries WHERE record_id=?", h.ID)
	a.number(0, "SELECT count(*) FROM habit_events WHERE record_id=?", h.ID)
	change := fmt.Sprintf(`"action":"update","id":%d,"version":1,"amount":`, last.ID)
	a.post(400, "adjust", change+"7")
	a.post(200, "adjust", change+"4")
	a.post(409, "stale", change+"2")
	a.post(200, "delete-last", fmt.Sprintf(`"action":"delete","id":%d,"version":2`, last.ID))
	a.number(1000, "SELECT amount FROM habit_entries WHERE record_id=?", h.ID)
	a.post(200, "delete-first", fmt.Sprintf(`"action":"delete","id":%d,"version":1`, first.ID))
	a.number(0, "SELECT count(*) FROM habit_entries WHERE record_id=?", h.ID)
	restored := a.post(200, "restore", fmt.Sprintf(`"action":"restore","id":%d,"version":3`, last.ID))
	if restored.Item.Amount != 4 || restored.Item.Date != "2024-02-29" {
		t.Fatal(restored)
	}
	a.number(1000, "SELECT amount FROM habit_entries WHERE record_id=?", h.ID)
}

func TestHealthMoodCustomCode(t *testing.T) {
	a := newHealthAPI(t)
	if _, err := a.db.Exec(`UPDATE health_metrics SET code='mood_1' WHERE code='mood';
		UPDATE prefs SET value='mood_1' WHERE key='health.moodMetric';
		INSERT INTO health_metrics(code,name,unit,aggregation) VALUES('mood','其他','分','measurement')`); err != nil {
		t.Fatal(err)
	}
	if got := a.call(200, "/api/health", "").MoodMetric; got != "mood_1" {
		t.Fatal(got)
	}
	body := `"action":"create","date":"2024-03-01","time":"12:00","amount":8,"metric":`
	a.post(200, "custom", body+`"mood"`)
	a.post(400, "mood", body+`"mood_1"`)
}

func TestHealthDistanceAndKcalHistoryExcludeUnmeasuredSport(t *testing.T) {
	a := newHealthAPI(t)
	a.post(200, "plain-sport", `"action":"create","metric":"sport","amount":30,"date":"2024-03-01","time":"09:00"`)
	measured := a.post(200, "measured-sport", `"action":"create","metric":"sport","amount":20,"distance":2.5,"kcal":105,"date":"2024-03-01","time":"10:00"`)
	for _, metric := range []string{"distance", "kcal"} {
		got := a.call(200, "/api/health?metric="+metric+"&from=2024-03-01", "")
		if len(got.Items) != 1 || got.Items[0].ID != measured.ID {
			t.Fatalf("%s history included an unmeasured sport: %+v", metric, got.Items)
		}
	}
}

func TestHealthSleepMidnightAndDST(t *testing.T) {
	a := newHealthAPI(t)
	x := a.post(200, "s", `"action":"create","metric":"sleep","measuredAt":"2023-12-31T23:00:00+08:00","endAt":"2024-01-01T07:00:00+08:00"`)
	if x.Item.Date != "2024-01-01" || x.Item.Time != "07:00" || x.Item.Amount != 480 {
		t.Fatalf("sleep %+v", x)
	}
	a.post(400, "overlap", `"action":"create","metric":"sleep","measuredAt":"2024-01-01T06:30:00+08:00","endAt":"2024-01-01T08:30:00+08:00"`)
	a.post(400, "negative", `"action":"create","metric":"sleep","measuredAt":"2024-01-02T06:30:00+08:00","endAt":"2024-01-01T08:30:00+08:00"`)
	if err := tasks.SetTimezone(a.db, "America/New_York"); err != nil {
		t.Fatal(err)
	}
	y := a.post(200, "dst", `"action":"create","metric":"sleep","measuredAt":"2024-03-09T23:00:00-05:00","endAt":"2024-03-10T07:00:00-04:00"`)
	if y.Item.Amount != 420 || y.Item.Date != "2024-03-10" {
		t.Fatalf("DST %+v", y)
	}
	a.post(400, "gap", `"action":"create","metric":"water","amount":250,"date":"2024-03-10","time":"02:30"`)
	a.post(400, "repeat", `"action":"create","metric":"water","amount":250,"date":"2024-11-03","time":"01:30"`)
	a.post(200, "repeat", `"action":"create","metric":"water","amount":250,"measuredAt":"2024-11-03T01:30:00-05:00"`)
	item := a.call(200, fmt.Sprintf("/api/health?id=%d", x.ID), "").Items[0]
	if item.Date != "2024-01-01" || item.Timezone != "Asia/Shanghai" {
		t.Fatalf("date moved %+v", item)
	}
}

func TestHealthEditPreservesOriginalInstant(t *testing.T) {
	a := newHealthAPI(t)
	old := testutil.Save(t, a.db, records.Record{Kind: "weight", Title: "体重", Date: "2024-01-01", Amount: 66})
	// 模拟迁移后只有钟面时间、原时区未知的记录。这个时分在新时区不存在。
	wall := testutil.Save(t, a.db, records.Record{Kind: "weight", Title: "体重", Date: "2024-03-10", Time: "02:30", Amount: 67})
	if _, err := a.db.Exec("UPDATE health_details SET measured_at=NULL,timezone='' WHERE record_id=?", wall.ID); err != nil {
		t.Fatal(err)
	}
	x := a.post(200, "measured", `"action":"create","metric":"weight","amount":72,"date":"2024-02-01","time":"01:15"`)
	if err := tasks.SetTimezone(a.db, "America/New_York"); err != nil {
		t.Fatal(err)
	}
	update := func(key string, id int64) healthItem {
		return a.post(200, key, fmt.Sprintf(`"action":"update","id":%d,"version":1,"amount":71`, id)).Item
	}
	item := update("change", x.ID)
	if item.Date != x.Item.Date || item.Timezone != x.Item.Timezone || item.MeasuredAt != x.Item.MeasuredAt || item.Amount != 71 {
		t.Fatalf("changed timestamp %+v", item)
	}
	legacy := update("legacy", old.ID)
	if legacy.MeasuredAt != "" || legacy.Time != "" || legacy.Date != old.Date {
		t.Fatalf("invented timestamp %+v", legacy)
	}
	unknown := update("wall", wall.ID)
	if unknown.MeasuredAt != "" || unknown.Timezone != "" || unknown.Date != wall.Date || unknown.Time != wall.Time {
		t.Fatalf("changed historical clock label %+v", unknown)
	}
}

func TestHealthRepeatedWallTime(t *testing.T) {
	for _, c := range []struct{ zone, date, clock, first, second string }{
		{"Europe/Berlin", "2024-10-27", "02:30", "+02:00", "+01:00"},
		{"Australia/Lord_Howe", "2024-04-07", "01:45", "+11:00", "+10:30"},
	} {
		t.Run(c.zone, func(t *testing.T) {
			a := newHealthAPI(t)
			if err := tasks.SetTimezone(a.db, c.zone); err != nil {
				t.Fatal(err)
			}
			base := `"action":"create","metric":"water","amount":250`
			a.post(400, "ambiguous", base+fmt.Sprintf(`,"date":%q,"time":%q`, c.date, c.clock))
			for i, offset := range []string{c.second, c.first} {
				a.post(200, fmt.Sprintf("explicit-%d", i), base+fmt.Sprintf(`,"measuredAt":"%sT%s:00%s"`, c.date, c.clock, offset))
			}
			got := a.call(200, "/api/health?metric=water&from="+c.date, "").Items
			if len(got) != 2 || got[0].MeasuredAt <= got[1].MeasuredAt || got[0].ID >= got[1].ID ||
				got[0].Time != c.clock || got[1].Time != c.clock {
				t.Fatalf("repeated time sorted by id or lost offset: %+v", got)
			}
		})
	}
}

func TestHealthSleepLocalStartAndFallBack(t *testing.T) {
	a := newHealthAPI(t)
	if err := tasks.SetTimezone(a.db, "Europe/Berlin"); err != nil {
		t.Fatal(err)
	}
	x := a.post(200, "local-start", `"action":"create","metric":"sleep","date":"2024-10-26","time":"23:00","endAt":"2024-10-27T07:00:00+01:00"`)
	if x.Item.Date != "2024-10-27" || x.Item.Time != "07:00" || x.Item.Amount != 540 ||
		x.Item.MeasuredAt != "2024-10-26T21:00:00Z" || x.Item.EndAt != "2024-10-27T06:00:00Z" {
		t.Fatalf("local start sleep %+v", x)
	}
	// 相接边界可以再睡一段，重叠修改必须完整回滚。
	y := a.post(200, "second", `"action":"create","metric":"sleep","measuredAt":"2024-10-27T07:00:00+01:00","endAt":"2024-10-27T07:45:00+01:00"`)
	a.post(400, "edit-overlap", fmt.Sprintf(`"action":"update","id":%d,"version":1,"measuredAt":"2024-10-27T06:59:00+01:00","endAt":"2024-10-27T07:45:00+01:00"`, y.ID))
	got := a.call(200, fmt.Sprintf("/api/health?id=%d", y.ID), "").Items[0]
	if got.Version != 1 || got.Amount != 45 || got.MeasuredAt != x.Item.EndAt {
		t.Fatalf("failed edit changed second interval: %+v", got)
	}
}

func TestHealthLegacyAndProjectionRollback(t *testing.T) {
	a := newHealthAPI(t)
	h := testutil.Save(t, a.db, records.Record{Kind: "habit", Title: "喝水", Date: "2024-02-01"})
	if _, err := a.db.Exec(`UPDATE habit_goals SET kind='quantity',unit='mL',target=2000000 WHERE record_id=?;
        INSERT INTO habit_health_links(record_id,valid_from,metric,mode) VALUES(?,'2024-02-01','water','sum')`, h.ID, h.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`CREATE TEMP TRIGGER block_projection BEFORE INSERT ON habit_entries BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	fields := fmt.Sprintf(`"action":"create","metric":"water","amount":250,"date":"2024-02-29","time":"09:00","habitId":%d,"habitVersion":1`, h.ID)
	a.post(500, "glass", fields)
	a.number(0, "SELECT count(*) FROM records WHERE kind='water'")
	a.number(0, "SELECT count(*) FROM task_requests WHERE request_id='glass'")
	if _, err := a.db.Exec("DROP TRIGGER block_projection"); err != nil {
		t.Fatal(err)
	}
	first := a.post(200, "glass", fields)
	if first.Version != 1 || len(first.AffectedHabits) != 1 || first.AffectedHabits[0] != h.ID {
		t.Fatalf("result %+v", first)
	}
	retry := a.post(200, "glass", fields)
	if retry.ID != first.ID || !retry.Replayed {
		t.Fatalf("replay %+v", retry)
	}
	a.post(409, "glass", strings.Replace(fields, "250", "300", 1))
	a.post(409, "stale", fields)
	a.number(1, "SELECT count(*) FROM records WHERE kind='water'")
	a.number(0, "SELECT count(*) FROM habit_events WHERE record_id=?", h.ID)
	a.call(200, "/api/save", `{"kind":"water","title":"喝水","date":"2024-02-29","amount":250,"time":"11:00"}`)
	a.number(500000, "SELECT amount FROM habit_entries WHERE record_id=? AND date='2024-02-29'", h.ID)
	edit := fmt.Sprintf(`"action":"update","id":%d,"version":1,"amount":200,"date":"2024-03-01","time":"12:00"`, first.ID)
	a.post(200, "change", edit)
	replay := a.post(200, "change", edit)
	if !replay.Replayed || len(replay.AffectedHabits) != 1 || replay.AffectedHabits[0] != h.ID || strings.Join(replay.AffectedDates, ",") != "2024-02-29,2024-03-01" {
		t.Fatal(replay)
	}
	a.post(409, "stale-edit", edit)
	a.number(250000, "SELECT amount FROM habit_entries WHERE record_id=? AND date='2024-02-29'", h.ID)
	a.number(200000, "SELECT amount FROM habit_entries WHERE record_id=? AND date='2024-03-01'", h.ID)
	del := fmt.Sprintf(`"action":"delete","id":%d,"version":2`, first.ID)
	a.post(200, "del", del)
	a.post(200, "del", del)
	a.call(404, fmt.Sprintf("/api/health?id=%d", first.ID), "")
	a.number(0, "SELECT count(*) FROM habit_entries WHERE record_id=? AND date='2024-03-01'", h.ID)
	a.number(1, "SELECT count(*) FROM health_details WHERE record_id=? AND deleted_at IS NOT NULL", first.ID)
	other := a.call(200, "/api/health?from=2024-02-29&metric=water", "").Items[0]
	a.call(200, "/api/delete", fmt.Sprintf(`{"id":%d}`, other.ID))
	a.number(0, "SELECT count(*) FROM habit_entries WHERE record_id=?", h.ID)
}

func TestHealthMetricAndMedicine(t *testing.T) {
	a := newHealthAPI(t)
	d := `"action":"metric","definition":{"code":"reading","unit":"V","name":"读数","aggregation":"measurement","minimum":10,"maximum":20}`
	a.post(200, "custom", d)
	a.post(409, "duplicate", d)
	a.post(400, "range", strings.Replace(d, "20", "3", 1))
	a.post(200, "record", `"action":"create","metric":"reading","amount":11,"date":"2024-03-01","time":"10:00"`)
	a.post(409, "unit", strings.Replace(d, `"V"`, `"mV"`, 1)+`,"version":1`)
	a.post(200, "hide", strings.Replace(d, `"maximum"`, `"hidden":true,"maximum"`, 1)+`,"version":1`)
	x := a.call(200, "/api/health?from=2024-03-01&metric=reading", "")
	if len(x.Items) != 1 || x.Items[0].Unit != "V" {
		t.Fatal("historical custom metric missing")
	}
	a.number(1, "SELECT count(*) FROM health_metrics WHERE code='reading' AND version=2 AND hidden")
	m := testutil.Save(t, a.db, records.Record{Kind: "med", Title: "药品", Tag: "每次一片", Date: "2024-03-01", Time: "09:00", Remind: true})
	if err := records.Mark(a.db, m.ID, m.Date, true); err != nil {
		t.Fatal(err)
	}
	a.number(1, "SELECT count(*) FROM records JOIN health_details d ON d.record_id=records.id WHERE id=? AND done AND NOT remind AND version=2", m.ID)
	a.call(200, "/api/delete", fmt.Sprintf(`{"id":%d}`, m.ID))
	if records.Mark(a.db, m.ID, m.Date, false) == nil {
		t.Fatal("changed deleted medicine")
	}
}

func TestHealthWaterGoalValidation(t *testing.T) {
	a := newHealthAPI(t)
	const def = `"action":"metric","version":1,"definition":{"code":"water","name":"饮水","unit":"mL","aggregation":"sum","hidden":true,`
	for _, goal := range []string{
		`"trend":"lower","maximum":10`,
		`"trend":"lower"`,
		`"trend":"range","minimum":1000,"maximum":2000`,
		`"trend":"higher","maximum":2000`,
		`"trend":"observe","minimum":1000`,
	} {
		a.post(400, "water-edit", def+goal+"}")
	}
	a.number(1, "SELECT count(*) FROM health_metrics WHERE code='water' AND version=1 AND NOT hidden")
	a.post(200, "water-edit", def+`"trend":"observe"}`)
	a.number(1, "SELECT count(*) FROM health_metrics WHERE code='water' AND version=2 AND hidden")
	a.number(2000, "SELECT value FROM prefs WHERE key='goal'")
}

func TestHealthQuickWaterAndTrend(t *testing.T) {
	a := newHealthAPI(t)
	body := `"action":"drink","amount":250,"date":"2024-02-29"`
	w := a.post(200, "quick", body)
	if w.Item.Amount != 250 || w.Item.MeasuredAt != "" || w.Item.Time != "" {
		t.Fatal(w)
	}
	again := a.post(200, "quick", body)
	if !again.Replayed || again.ID != w.ID {
		t.Fatal(again)
	}
	a.post(409, "quick", strings.Replace(body, "250", "500", 1))
	a.post(400, "future", strings.Replace(body, "2024-02-29", "9998-01-01", 1))
	a.number(1, "SELECT count(*) FROM records WHERE kind='water'")
	m := `"action":"metric","definition":{"code":"pace","name":"配速","unit":"秒","aggregation":"measurement","sortOrder":3,"trend":"lower"}`
	a.post(200, "trend", m)
	a.number(1, "SELECT count(*) FROM health_metrics WHERE trend='lower' AND sort_order=3")
	a.post(400, "range", strings.Replace(m, "lower", "range", 1))
}

func TestHealthLocalSleepInterval(t *testing.T) {
	a := newHealthAPI(t)
	if err := tasks.SetTimezone(a.db, "America/New_York"); err != nil {
		t.Fatal(err)
	}
	start := `"action":"create","metric":"sleep","date":"2024-03-09","time":"23:00"`
	end := `,"endDate":"2024-03-10","endTime":"07:00"`
	for i, fields := range []string{
		start + `,"endDate":"2024-03-10"`,
		start + `,"endTime":"07:00"`,
		start + end + `,"endAt":"2024-03-10T07:00:00-04:00"`,
		start + `,"endDate":"2024-03-10","endTime":"02:15"`,
		`"action":"create","metric":"sleep","date":"2024-11-02","time":"23:00","endDate":"2024-11-03","endTime":"01:30"`,
		`"action":"create","metric":"sleep","date":"2024-03-09"` + end,
		`"action":"create","metric":"steps","amount":100,"date":"2024-03-09","time":"23:00"` + end,
	} {
		a.post(400, fmt.Sprintf("invalid-%d", i), fields)
	}
	a.number(0, "SELECT count(*) FROM health_details")
	x := a.post(200, "interval", start+end)
	if x.Item.Date != "2024-03-10" || x.Item.Time != "07:00" || x.Item.Amount != 420 ||
		x.Item.MeasuredAt != "2024-03-10T04:00:00Z" || x.Item.EndAt != "2024-03-10T11:00:00Z" {
		t.Fatalf("spring interval %+v", x)
	}
	if !a.post(200, "interval", start+end).Replayed {
		t.Fatal("interval was not replayed")
	}
	a.post(409, "interval", start+strings.Replace(end, "07:00", "08:00", 1))
	edit := fmt.Sprintf(`"action":"update","id":%d,"version":1`, x.ID)
	a.post(400, "empty", edit+`,"date":"2024-03-10","time":"07:00"`+end)
	y := a.post(200, "edit", edit+`,"date":"2024-11-02","time":"23:00","endDate":"2024-11-03","endTime":"07:00"`)
	if y.Item.Amount != 540 || y.Item.Version != 2 || strings.Join(y.AffectedDates, ",") != "2024-03-10,2024-11-03" {
		t.Fatalf("fall interval %+v", y)
	}
}

func TestHealthLinkedQuickWater(t *testing.T) {
	a := newHealthAPI(t)
	h := testutil.Save(t, a.db, records.Record{Kind: "habit", Title: "饮水", Date: "2024-02-01"})
	if _, err := a.db.Exec(`UPDATE habit_goals SET kind='quantity',unit='mL',target=2000000 WHERE record_id=?;
		INSERT INTO habit_health_links(record_id,valid_from,valid_until,metric,mode) VALUES(?,'2024-02-10','2024-03-01','water','sum')`, h.ID, h.ID); err != nil {
		t.Fatal(err)
	}
	base := `"action":"drink","amount":250,"date":"2024-02-29"`
	fields := base + fmt.Sprintf(`,"habitId":%d,"habitVersion":1`, h.ID)
	a.post(400, "no-version", base+fmt.Sprintf(`,"habitId":%d`, h.ID))
	a.post(400, "no-id", base+`,"habitVersion":1`)
	a.post(400, "expired", strings.Replace(fields, "2024-02-29", "2024-03-01", 1))
	a.post(400, "before", strings.Replace(fields, "2024-02-29", "2024-02-09", 1))
	a.post(400, "extra", fields+`,"time":"10:00"`)
	w := a.post(200, "cup", fields)
	if w.Item.MeasuredAt != "" || w.Item.Time != "" || w.Item.Date != "2024-02-29" || len(w.AffectedHabits) != 1 || w.AffectedHabits[0] != h.ID {
		t.Fatalf("historical linked water %+v", w)
	}
	if retry := a.post(200, "cup", fields); !retry.Replayed || retry.ID != w.ID {
		t.Fatal(retry)
	}
	a.post(409, "stale", fields)
	a.number(1, "SELECT count(*) FROM health_details WHERE metric='water'")
	a.number(250000, "SELECT amount FROM habit_entries WHERE record_id=? AND date='2024-02-29'", h.ID)
	a.number(0, "SELECT count(*) FROM habit_events WHERE record_id=?", h.ID)
}

func TestHealthLinkedQuickSum(t *testing.T) {
	a := newHealthAPI(t)
	// 选择远离午夜的个人时区，避免测试横跨两天。
	zone := "Asia/Shanghai"
	if hour := time.Now().UTC().Hour(); hour == 15 || hour == 16 {
		zone = "UTC"
		if err := tasks.SetTimezone(a.db, zone); err != nil {
			t.Fatal(err)
		}
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(loc)
	today, yesterday := now.Format(time.DateOnly), now.AddDate(0, 0, -1).Format(time.DateOnly)
	h := testutil.Save(t, a.db, records.Record{Kind: "habit", Title: "步数", Date: yesterday})
	if _, err := a.db.Exec(`UPDATE habit_goals SET kind='quantity',unit='步',target=1000000 WHERE record_id=?;
		INSERT INTO habit_health_links(record_id,valid_from,metric,mode) VALUES(?,?,'steps','sum')`, h.ID, h.ID, yesterday); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf(`"action":"create","metric":"steps","date":%q,"amount":150`, today)
	fields := base + fmt.Sprintf(`,"habitId":%d,"habitVersion":1`, h.ID)
	a.post(400, "unlinked", base)
	a.post(400, "wrong-metric", strings.Replace(fields, "steps", "sport", 1))
	a.post(400, "history", strings.Replace(fields, today, yesterday, 1))
	a.post(400, "wrong-drink", fmt.Sprintf(`"action":"drink","amount":250,"date":%q,"habitId":%d,"habitVersion":1`, today, h.ID))
	x := a.post(200, "walk", fields)
	at, err := time.Parse(time.RFC3339, x.Item.MeasuredAt)
	if err != nil || at.Unix() < now.Unix() || at.After(time.Now()) || x.Item.Date != today || x.Item.Time != at.In(loc).Format("15:04") || x.Item.Timezone != zone {
		t.Fatalf("current stamp %+v, %v", x, err)
	}
	if !a.post(200, "walk", fields).Replayed {
		t.Fatal("quick action was not replayed")
	}
	a.post(409, "stale", fields)
	a.number(150000, "SELECT amount FROM habit_entries WHERE record_id=? AND date=?", h.ID, today)
	a.number(1, "SELECT count(*) FROM health_details")
}
