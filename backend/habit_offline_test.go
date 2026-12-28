package backend

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func TestHabitOfflineDrinkReplayAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "offline.db")
	open := func() *App {
		t.Helper()
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return newApp(db, true)
	}
	app := open()
	request := linkedRequest(t, app)
	id := request(habits, "new", `"action":"create","habit":{"name":"喝水","startDate":"2024-02-29","step":250,"goal":{"kind":"daily","recordType":"quantity","target":2000,"unit":"mL"}}`, 200).ID
	request(habits, "link", fmt.Sprintf(`"action":"link","id":%d,"version":1,"metric":"water","mode":"sum","validFrom":"2024-02-29"`, id), 200)
	cup := func(key string, version int64, amount int) string {
		return fmt.Sprintf(`{"action":"drink","date":"2024-02-29","amount":%d,"habitId":%d,"habitVersion":%d,"instance":%q,"requestId":%q}`,
			amount, id, version, storage.Pref(app.db, "tasks.instance"), key)
	}
	day := fmt.Sprintf("%s?view=day&id=%d&date=2024-02-29", habits, id)
	check := func(want float64) int64 {
		t.Helper()
		out := linkedRequest(t, app)(day, "", "", 200)
		if len(out.Items) != 1 || out.Items[0].Day.Amount != want || out.Items[0].Day.Completion != want/2000 {
			t.Fatal(out)
		}
		return out.Items[0].Version
	}
	testutil.Request(t, app.routes(), health, cup("online", check(0), 250), 200)
	version := check(250)
	packet := cup("offline", version, 250)
	// 模拟原件已提交、客户端没有拿到响应。重启后只能使用之前持久化的原包重试。
	testutil.Request(t, app.routes(), health, packet, 200)
	if err := app.db.Close(); err != nil {
		t.Fatal(err)
	}
	app = open()
	mux := app.routes()
	resp := testutil.Request(t, mux, health, packet, 200)
	var replay struct {
		linkedResult
		AffectedHabits []int64
		AffectedDates  []string
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &replay); err != nil || !replay.Replayed || replay.ID == 0 ||
		len(replay.AffectedHabits) != 1 || replay.AffectedHabits[0] != id ||
		len(replay.AffectedDates) != 1 || replay.AffectedDates[0] != "2024-02-29" {
		t.Fatal(replay, err)
	}
	testutil.Request(t, mux, health, cup("offline", version, 500), 409)
	testutil.Request(t, mux, health, cup("stale", version, 250), 409)
	if got := check(500); got != version+1 {
		t.Fatalf("重放或冲突修改了习惯版本 %d → %d", version, got)
	}
	var count, total, manual, receipts int
	var originalID int64
	err := app.db.QueryRow(`SELECT count(*),sum(r.amount),
		(SELECT count(*) FROM habit_events WHERE record_id=?),
		(SELECT count(*) FROM task_requests WHERE request_id IN ('online','offline','stale')),
		(SELECT result_id FROM task_requests WHERE request_id='offline')
		FROM records r JOIN health_details d ON d.record_id=r.id
		WHERE d.metric='water' AND r.date='2024-02-29' AND d.deleted_at IS NULL`, id).Scan(&count, &total, &manual, &receipts, &originalID)
	if err != nil || count != 2 || total != 500 || manual != 0 || receipts != 2 || replay.ID != originalID {
		t.Fatal(err, count, total, manual, receipts, originalID, replay.ID)
	}
}
