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

func habitHomeGet(t *testing.T, db *sql.DB, now time.Time, extra string) habitResult {
	t.Helper()
	path := "/api/tasks/habits?view=home&compact=1" + extra
	v, err := habitHTTP(db, httptest.NewRecorder(), httptest.NewRequest("GET", path, nil), now)
	alertCheck(t, err)
	raw, err := json.Marshal(v)
	alertCheck(t, err)
	var result habitResult
	alertCheck(t, json.Unmarshal(raw, &result))
	if result.Home == nil {
		t.Fatal("首页响应未带批量数据")
	}
	t.Logf("首页 %d 张卡，响应 %d 字节", len(result.Items), len(raw))
	return result
}

func TestHabitHomeSnapshot(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2025-01-01").Add(13 * time.Hour)
	empty := habitHomeGet(t, db, now, "").Home
	if empty.DayEnd != habitDate("2025-01-02").Unix() {
		t.Fatal("计时截止时间未使用下一次本地午夜", empty.DayEnd)
	}
	if empty.Hour != 13 || empty.Clock != "13:00" || empty.Rate != nil || len(empty.Cards) != 0 || empty.Health.WaterGoal != 2000 || empty.Health.Water != nil || empty.Health.Hidden == nil {
		t.Fatal(empty)
	}
	week := newHabit(t, db, now, habitDef{Name: "运动", Icon: "bike", StartDate: "2024-12-30", Goal: habitGoal{Kind: "weekly", Target: 2}})
	habitHit(t, db, now, week, "2024-12-31", 2)
	newHabit(t, db, now, habitDef{Name: "周末做饭", Icon: "apple", StartDate: "2024-12-31", Goal: habitGoal{Kind: "weekdays", Weekdays: []int{6, 7}, Target: 1}})
	h := newHabit(t, db, now, habitDef{Name: "喝水", Category: "健康", Icon: "glass-water", Description: "保留详情", StartDate: "2024-12-31", Step: 250, Goal: habitGoal{Kind: "quantity", Target: 500, Unit: "mL"}})
	date := habitISO(now)
	summary := habitHomeGet(t, db, now, "").Home
	if summary.Planned != 2 || summary.Done != 1 || summary.Remaining != 1 || *summary.Rate != 50 {
		t.Fatal(summary)
	}
	card := summary.Cards[week.ID]
	if card.Streak != 1 || card.StreakUnit != "周" || len(card.Days) != 24*7 || card.Days[0].Date != "2024-07-22" {
		t.Fatal(card)
	}
	for i, want := range []string{"before_start", "unrecorded", "contributed", "unrecorded", "future", "future", "future", "future"} {
		if actual := card.Days[160+i].State; actual != want {
			t.Fatal(i, actual, want)
		}
	}
	if card.Days[162].Completion != 1 || card.Days[163].Completion != 0 || card.Days[163].Recorded {
		t.Fatal(card.Days[162:164])
	}
	note := "餐后"
	var zero int64
	r := habitRequest{Action: "check", Date: date, ID: h.ID, Version: h.Version, RequestID: "home-first", Note: &note, DetailID: &zero}
	old := habitCall(t, db, now, r, nil)
	if old.Home != nil {
		t.Fatal("旧客户端收到额外首页数据")
	}
	// 重放只改变响应视图，旧客户端与首页共用凭证。
	r.Home = true
	first := habitCall(t, db, now, r, nil)
	firstCard := first.Home.Cards[h.ID]
	d := firstCard.Days[163]
	if d.Date != date || d.Amount != 250 || d.Completion != 0.5 || d.Unit != "mL" || d.State != "partial" || !d.Recorded || firstCard.LastEventID == 0 {
		t.Fatal(d)
	}
	if first.Items[2].Day.Note != note || first.Items[2].Description != "" || len(first.Events) != 0 {
		t.Fatal(first.Items[2])
	}
	r.RequestID = "home-second"
	r.Version = first.Items[2].Version
	r.DetailID = &h.ID
	full := habitCall(t, db, now, r, nil)
	active := full.Home.Cards[h.ID]
	if active.LastEventID == firstCard.LastEventID || active.Streak != 1 || active.Days[163].State != "done" || *full.Home.Rate != 100 || full.Home.Remaining != 0 {
		t.Fatal(active)
	}
	if full.Items[2].Description != "保留详情" || len(full.Events) != 2 || len(full.History) != 1 || len(full.Month) != 31 || len(full.GoalVersions) != 1 {
		t.Fatal("选中详情数据不全")
	}
	undo := habitCall(t, db, now, habitRequest{Action: "revokeEvent", RequestID: "home-undo", ID: h.ID, Version: full.Items[2].Version, Date: date, Home: true, EventID: active.LastEventID}, nil)
	if undo.Home.Cards[h.ID].LastEventID != firstCard.LastEventID || undo.Home.Remaining != 1 || *undo.Home.Rate != 50 || undo.Home.Cards[h.ID].Days[163].Amount != 250 {
		t.Fatal(undo.Home)
	}
	filtered := habitHomeGet(t, db, now, fmt.Sprintf("&category=健康&id=%d", h.ID))
	if len(filtered.Home.Cards) != 1 || len(filtered.Items) != 1 || filtered.Home.Planned != 1 || filtered.Home.Done != 0 || len(filtered.Events) != 1 || filtered.Items[0].Description != "保留详情" {
		t.Fatal(filtered)
	}
}

func TestHabitHomeExplicitZeroSkipAndArchive(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-02-29")
	date := habitISO(now)
	h := newHabit(t, db, now, habitDef{Name: "戒烟", StartDate: date, Goal: habitGoal{Kind: "daily", RecordType: "quit", Unit: "支"}})
	call := func(action string) *habitHome {
		t.Helper()
		out := habitCall(t, db, now, habitRequest{Action: action, RequestID: "zero-" + action, ID: h.ID, Version: h.Version, Date: date, Home: true}, nil)
		h = out.Items[0]
		return out.Home
	}
	confirmed := call("confirm")
	day := confirmed.Cards[h.ID].Days[164]
	if confirmed.Done != 1 || *confirmed.Rate != 100 || day.Date != date || day.State != "done" || day.Amount != 0 || !day.Recorded || day.Completion != 1 {
		t.Fatal(confirmed, day)
	}
	cancelled := call("cancel")
	if cancelled.Remaining != 1 || *cancelled.Rate != 0 || cancelled.Cards[h.ID].LastEventID != 0 {
		t.Fatal(cancelled)
	}
	skipped := call("skip")
	if skipped.Planned != 0 || skipped.Rate != nil || skipped.Cards[h.ID].Days[164].State != "skipped" {
		t.Fatal(skipped)
	}
	archived := call("archive")
	if len(archived.Cards) != 1 || archived.Planned != 0 || archived.Rate != nil {
		t.Fatal(archived)
	}
}

func TestHabitHomeHealthAndLink(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-02-29")
	h := newHabit(t, db, now, habitDef{Name: "饮水", StartDate: "2024-02-01", Goal: habitGoal{Kind: "quantity", Target: 1000, Unit: "mL"}})
	_, err := db.Exec(`UPDATE prefs SET value='1800' WHERE key='goal';
 INSERT INTO records VALUES
 (501,'water','喝水','2024-02-29','10:00','','',250,0,0,0,0,1),
 (502,'water','喝水','2024-02-29','11:00','','',150,0,0,0,0,1),
 (503,'water','喝水','2024-02-29','12:00','','',999,0,0,0,0,1),
 (504,'water','喝水','2024-02-28','10:00','','',600,0,0,0,0,1),
 (505,'weight','体重','2024-02-29','20:00','','',61,0,0,0,0,1),
 (506,'weight','体重','2024-02-29','12:00','','',60,0,0,0,0,1),
 (507,'health','步数','2024-02-29','17:00','','',0,0,0,0,0,1),
 (508,'health','睡眠','2024-02-29','07:00','','',480,0,0,0,0,1),
 (509,'sport','运动','2024-02-29','12:00','','',30,0,0,0,0,1);
 INSERT INTO health_details(record_id,metric) SELECT id,kind FROM records WHERE kind IN ('weight','water','sport');
 UPDATE health_details SET deleted_at=1 WHERE record_id=503;
 UPDATE health_details SET measured_at=unixepoch('2024-02-29 04:00'),timezone='Asia/Shanghai' WHERE record_id=506;
 INSERT INTO health_details(record_id,metric,measured_at,end_at) VALUES
 (507,'steps',NULL,NULL),(508,'sleep',unixepoch('2024-02-28 23:00'),unixepoch('2024-02-29 07:00'))`)
	alertCheck(t, err)
	out := habitCall(t, db, now, habitRequest{Action: "link", RequestID: "home-link", ID: h.ID, Version: h.Version, Metric: "water", Mode: "sum", ValidFrom: "2024-02-29", Home: true}, nil)
	m := out.Home.Health
	if m.WaterGoal != 1800 || *m.Water != 400 || *m.Weight != 61 || *m.Steps != 0 || *m.Sleep != 480 || *m.Sport != 30 {
		t.Fatal(m)
	}
	card := out.Home.Cards[h.ID]
	if card.Link == nil || card.Link.Metric != "water" || card.Link.Mode != "sum" || card.LastEventID != 0 || out.Items[0].Day.Amount != 400 {
		t.Fatal(card.Link)
	}
	before := habitHomeGet(t, db, now, "&date=2024-02-28")
	if *before.Home.Health.Water != 600 || before.Home.Health.Steps != nil || before.Home.Cards[h.ID].Link != nil {
		t.Fatal(before.Home)
	}
	_, err = db.Exec("UPDATE health_metrics SET hidden=1 WHERE code IN ('steps','weight')")
	alertCheck(t, err)
	m = habitHomeGet(t, db, now, "").Home.Health
	if m.Steps != nil || m.Weight != nil || strings.Join(m.Hidden, ",") != "steps,weight" {
		t.Fatal("已隐藏指标仍然显示")
	}
}

func TestHabitHomeMood(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2025-01-01")
	_, err := db.Exec(`INSERT INTO records VALUES
		(501,'health','心情','2024-12-31','20:00','','',5,0,0,0,0,1),
		(502,'health','心情','2024-12-31','20:00','','',4,0,0,0,0,1),
		(503,'health','心情','2024-12-31','08:00','','',3,0,0,0,0,1),
		(504,'health','心情','2024-12-31','22:00','','',1,0,0,0,0,1);
		INSERT INTO health_details(record_id,metric,measured_at)
			SELECT id,'mood',unixepoch(date||' '||time) FROM records WHERE kind='health';
		UPDATE health_details SET deleted_at=1 WHERE record_id=504`)
	alertCheck(t, err)
	if m := habitHomeGet(t, db, now, "").Home.Health; m.Mood != nil || m.MoodMetric != "mood" {
		t.Fatal(m)
	}
	const yesterday = "&date=2024-12-31"
	if m := habitHomeGet(t, db, now, yesterday).Home.Health; m.Mood == nil || *m.Mood != 4 {
		t.Fatal(m)
	}
	_, err = db.Exec("UPDATE health_metrics SET hidden=1 WHERE code='mood'")
	alertCheck(t, err)
	if m := habitHomeGet(t, db, now, yesterday).Home.Health; m.Mood != nil || strings.Join(m.Hidden, ",") != "mood" {
		t.Fatal(m)
	}
}

func TestHabitHomeQueryPlan(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	for _, query := range []string{habitHomeHealthSQL, habitHomeCardsSQL} {
		plan, err := storage.Query(db, "EXPLAIN QUERY PLAN "+query, planStep, "2024-02-29")
		alertCheck(t, err)
		steps := strings.Join(plan, " | ")
		t.Log(steps)
		for _, bad := range []string{"SCAN r", "SCAN w", "SCAN d", "SCAN x", "SCAN e"} {
			if strings.Contains(steps, bad) {
				t.Fatal(steps)
			}
		}
	}
}
