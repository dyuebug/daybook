package tasks

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"daybook/backend/internal/storage"
)

func awardFixture(t *testing.T, db *sql.DB, now time.Time, q awardRead, want error) awardResult {
	t.Helper()
	if q.Instance == "" {
		instance, err := instanceID(db)
		alertCheck(t, err)
		q.Instance = instance
	}
	v, err := transaction(db, func(tx *sql.Tx) (any, error) {
		return awardsInTx(tx, q, false, now)
	})
	if !errors.Is(err, want) {
		t.Fatalf("expected %v, got %v", want, err)
	}
	if err != nil {
		return awardResult{}
	}
	return v.(awardResult)
}
func mustAward(t *testing.T, result awardResult, code string) habitAward {
	t.Helper()
	for _, a := range result.Awards {
		if a.Code == code {
			return a
		}
	}
	t.Fatalf("缺少勋章 %s，结果 %+v", code, result)
	return habitAward{}
}

func TestHabitAwardsBackfillAndReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "awards.db")
	db := openAlertDB(t, path)
	alertCheck(t, SetTimezone(db, "UTC"))
	now := habitDate("2025-01-02")
	h := newHabit(t, db, now, habitDef{Name: "阅读", StartDate: "2024-12-30", Goal: habitGoal{Kind: "quantity", Target: 20, Unit: "分钟"}})
	get := func() awardResult { return awardFixture(t, db, now, awardRead{}, nil) }
	out := get()
	if len(out.Pending) != 1 || out.Unread != 1 || len(out.Awards) != 0 {
		t.Fatal(out)
	}
	q := awardRead{RequestID: "pending", Action: "read", HabitID: h.ID, Date: "2025-01-02"}
	for range 2 {
		out = awardFixture(t, db, now, q, nil)
		if !out.Pending[0].Read || out.Unread != 0 {
			t.Fatal(out)
		}
	}
	q.Date = "2025-01-01"
	awardFixture(t, db, now, q, ErrConflict)
	q.RequestID = "stale"
	awardFixture(t, db, now, q, ErrConflict)

	h = habitHit(t, db, now, h, "2025-01-01", 20)
	h = habitHit(t, db, now, h, "2024-12-30", 20)
	out = get()
	first := mustAward(t, out, "first")
	if first.Date != "2024-12-30" || len(out.Awards) != 2 || out.Unread != 2 {
		t.Fatal(out)
	}
	all := awardRead{Action: "readAll", RequestID: "all", Date: out.Today}
	if result := awardFixture(t, db, now, all, nil); result.Unread != 0 {
		t.Fatal(result)
	}
	// 补上跨年断点。重放旧的全部已读不能把这两枚新勋章标为已读。
	h = habitHit(t, db, now, h, "2024-12-31", 20)
	out = awardFixture(t, db, now, all, nil)
	streak := mustAward(t, out, "streak_3")
	if streak.Date != "2025-01-01" || len(out.Awards) != 4 || out.Unread != 2 {
		t.Fatal(out)
	}
	if mustAward(t, out, "streak_2").Date != "2024-12-31" {
		t.Fatal(out)
	}
	out = awardFixture(t, db, now, awardRead{RequestID: "one", Action: "read", ID: streak.ID}, nil)
	if !mustAward(t, out, "streak_3").Read || out.Unread != 1 {
		t.Fatal(out)
	}
	// 历史更正导致两个连续成就失效。再次满足仍沿用原行，无新通知。
	set := func(date string, n float64) {
		r := habitRequest{ID: h.ID, Version: h.Version, Date: date, Amount: &n, Action: "set", RequestID: fmt.Sprintf("set-%d", h.Version)}
		h = habitCall(t, db, now, r, nil).Items[0]
	}
	set("2024-12-31", 10)
	if out = get(); len(out.Awards) != 2 || out.Unread != 0 {
		t.Fatal(out)
	}
	set("2024-12-31", 20)
	out = get()
	if mustAward(t, out, "streak_3").ID != streak.ID || out.Unread != 0 {
		t.Fatal(out)
	}
	set("2024-12-30", 10)
	if a := mustAward(t, get(), "first"); a.ID != first.ID || a.Date != "2024-12-31" || !a.Read {
		t.Fatal(a)
	}
	set("2024-12-30", 20)
	if a := mustAward(t, get(), "first"); a.Date != "2024-12-30" || !a.Read {
		t.Fatal(a)
	}
	h = habitCall(t, db, now, habitRequest{ID: h.ID, Version: h.Version, Date: "2024-12-31", Action: "cancel", RequestID: "cancel-current"}, nil).Items[0]
	if out = get(); len(out.Awards) != 2 {
		t.Fatal(out)
	}
	h = habitHit(t, db, now, h, "2024-12-31", 20)
	alertCheck(t, db.Close())
	db = openAlertDB(t, path)
	alertCheck(t, InitHabitAwards(db))
	if out = get(); len(out.Awards) != 4 || !out.Pending[0].Read || out.Unread != 0 || mustAward(t, out, "streak_3").ID != streak.ID {
		t.Fatal(out)
	}
	var rows int
	alertCheck(t, db.QueryRow("SELECT count(*) FROM habit_achievements").Scan(&rows))
	if rows != 4 {
		t.Fatal(rows)
	}
	now = now.AddDate(0, 0, 1)
	if out = get(); out.Unread != 1 || out.Pending[0].Read {
		t.Fatal(out)
	}
}

func TestHabitAwardsWeekAndFullDay(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	now := habitDate("2025-01-05")
	h := newHabit(t, db, now, habitDef{Name: "运动", StartDate: "2024-12-30", Goal: habitGoal{Kind: "weekly", Target: 2, Unit: "次"}})
	h = habitHit(t, db, now, h, "2024-12-31", 1)
	h = habitHit(t, db, now, h, "2025-01-02", 1)
	out := awardFixture(t, db, now, awardRead{}, nil)
	if len(out.Awards) != 1 || mustAward(t, out, "week_first").Date != "2025-01-02" {
		t.Fatal(out)
	}
	now = habitDate("2025-01-10")
	h = habitHit(t, db, now, h, "2025-01-06", 1)
	habitHit(t, db, now, h, "2025-01-09", 1)
	out = awardFixture(t, db, now, awardRead{}, nil)
	if len(out.Awards) != 3 || mustAward(t, out, "week_streak_2").Date != "2025-01-09" || mustAward(t, out, "full_day").Date != "2025-01-05" {
		t.Fatal(out)
	}
}
func TestHabitAwardsAllMilestones(t *testing.T) {
	h := &habit{ID: 1, today: "2025-01-01", habitDef: habitDef{StartDate: "2024-01-01"},
		goals:   []habitPlan{{since: firstHabitGoal, habitGoal: habitGoal{Kind: "daily", RecordType: "quit", Target: 0}}},
		entries: map[string]habitEntry{}}
	for i := range 365 {
		h.entries[habitISO(habitDate(h.StartDate).AddDate(0, 0, i))] = habitEntry{}
	}
	earned := computeAwards([]*habit{h}, h.today)
	if len(earned) != 12 || earned[awardKey{1, "total_100"}].Date != "2024-04-09" || earned[awardKey{1, "streak_365"}].Date != "2024-12-30" {
		t.Fatal(earned)
	}
	h.entries["2024-02-29"] = habitEntry{skipped: true}
	earned = computeAwards([]*habit{h}, h.today)
	if earned[awardKey{1, "streak_100"}].Date != "2024-04-10" || earned[awardKey{1, "total_100"}].Date != "2024-04-10" {
		t.Fatal(earned)
	}
	h.entries["2024-02-29"] = habitEntry{amount: 1000}
	earned = computeAwards([]*habit{h}, h.today)
	if earned[awardKey{1, "streak_100"}].Date != "2024-06-08" {
		t.Fatal(earned)
	}
}

func TestHabitAwardsLegacyAndHTTP(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	old, err := sql.Open("sqlite", path)
	alertCheck(t, err)
	_, err = old.Exec(`CREATE TABLE records(id INTEGER PRIMARY KEY AUTOINCREMENT,kind TEXT,title TEXT,date TEXT,time TEXT,body TEXT,tag TEXT,
	amount REAL,distance REAL,kcal REAL,done INTEGER,remind INTEGER,updated INTEGER);
	CREATE TABLE checks(record INTEGER REFERENCES records(id) ON DELETE CASCADE, date TEXT NOT NULL, PRIMARY KEY(record,date));
	INSERT INTO records VALUES(88,'habit','旧打卡','2024-02-29','','','',0,0,0,0,0,123);
	INSERT INTO checks VALUES(88,'2024-02-29');`)
	alertCheck(t, err)
	alertCheck(t, old.Close())
	db := openAlertDB(t, path)
	if storage.Pref(db, "tasks.awards.snapshot") != "legacy" {
		t.Fatal("历史标记丢失")
	}
	_, err = db.Exec("CREATE TEMP TRIGGER reject_award BEFORE INSERT ON habit_achievements BEGIN SELECT RAISE(ABORT,'fail'); END")
	alertCheck(t, err)
	if InitHabitAwards(db) == nil || storage.Pref(db, "tasks.awards.snapshot") != "legacy" {
		t.Fatal("历史回填应回滚")
	}
	_, err = db.Exec("DROP TRIGGER reject_award")
	alertCheck(t, err)
	alertCheck(t, InitHabitAwards(db))
	alertCheck(t, InitHabitAwards(db))
	const pathAPI = "/api/tasks/awards"
	call := func(method, path, body string, want int) awardResult {
		t.Helper()
		w := httptest.NewRecorder()
		ServeHTTP(db, w, httptest.NewRequest(method, path, bytes.NewBufferString(body)))
		if w.Code != want {
			t.Fatalf("status %d / %s", w.Code, w.Body.String())
		}
		var result awardResult
		if want == 200 {
			alertCheck(t, json.Unmarshal(w.Body.Bytes(), &result))
		}
		return result
	}
	out := call("GET", pathAPI, "", 200)
	if len(out.Awards) != 2 || out.Unread != 1 || !mustAward(t, out, "first").Read || !mustAward(t, out, "full_day").Read || out.Pending[0].Read {
		t.Fatal(out)
	}
	if c := call("GET", pathAPI+"?compact=1", "", 200); c.Unread != out.Unread || c.Pending != nil || c.Awards != nil {
		t.Fatal(c)
	}
	call("GET", pathAPI+"?compact=1&compact=1", "", 400)
	call("GET", pathAPI+"?instance=wrong", "", 409)
	call("POST", pathAPI, `{"action":"readAll"}`, 400)
	body := fmt.Sprintf(`{"action":"readAll","instance":%q,"requestId":"all","date":%q}`, out.Instance, out.Today)
	if result := call("POST", pathAPI, body, 200); result.Unread != 0 {
		t.Fatal(result)
	}
}

func TestHabitAwardsHealthProjectionAndTimezone(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "Asia/Shanghai"))
	now := time.Date(2026, 1, 1, 0, 10, 0, 0, time.FixedZone("UTC+8", 8*3600))
	const day = "2026-01-01"
	h := newHabit(t, db, now, habitDef{Name: "健康饮水", Icon: "glass-water", StartDate: day, Goal: habitGoal{Kind: "daily", Target: 250, Unit: "mL", RecordType: "quantity"}})
	habitCall(t, db, now, habitRequest{Action: "link", RequestID: "water-link", ID: h.ID, Version: h.Version, Metric: "water", Mode: "sum", ValidFrom: day}, nil)
	_, err := db.Exec(`INSERT INTO records VALUES(101,'water','饮水','2026-01-01','00:03','','',250,0,0,0,0,1);
		INSERT INTO health_details(record_id,metric) VALUES(101,'water')`)
	alertCheck(t, err)
	update := func(amount int, deleted any) awardResult {
		t.Helper()
		_, err := transaction(db, func(tx *sql.Tx) ([]int64, error) {
			if _, err := tx.Exec("UPDATE records SET amount=? WHERE id=101", amount); err != nil {
				return nil, err
			}
			if _, err := tx.Exec("UPDATE health_details SET deleted_at=? WHERE record_id=101", deleted); err != nil {
				return nil, err
			}
			return RefreshHealthHabits(tx, "water", day, now)
		})
		alertCheck(t, err)
		return awardFixture(t, db, now, awardRead{}, nil)
	}
	got := update(250, nil)
	first := mustAward(t, got, "first")
	if first.Read || first.Date != day || got.Unread != 1 || len(got.Pending) != 0 {
		t.Fatal(got)
	}
	got = update(150, nil)
	if len(got.Awards) != 0 || len(got.Pending) != 1 || got.Pending[0].Day.Progress != 150 {
		t.Fatal(got)
	}
	got = update(250, nil)
	if a := mustAward(t, got, "first"); a.ID != first.ID || !a.Read {
		t.Fatal(got)
	}
	if got = update(250, 123); len(got.Awards) != 0 || len(got.Pending) != 1 {
		t.Fatal(got)
	}
	if got = update(250, nil); got.Unread != 0 || mustAward(t, got, "first").ID != first.ID {
		t.Fatal(got)
	}
	alertCheck(t, SetTimezone(db, "UTC"))
	got = awardFixture(t, db, now, awardRead{}, nil)
	if got.Today != "2025-12-31" || got.Unread != 0 || len(got.Awards) != 0 || len(got.Pending) != 0 {
		t.Fatal(got)
	}
	alertCheck(t, SetTimezone(db, "Asia/Shanghai"))
	got = awardFixture(t, db, now, awardRead{}, nil)
	if got.Unread != 0 || mustAward(t, got, "first").ID != first.ID {
		t.Fatal(got)
	}
}
