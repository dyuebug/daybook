package calendar

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"daybook/backend/internal/storage"
)

func openTestDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestReceiptAtomicAndDurable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daybook.db")
	db := openTestDB(t, path)
	ctx := context.Background()
	instance := storage.Pref(db, "tasks.instance")
	payload := []byte(fmt.Sprintf(`{"instance":%q,"requestId":"lost","calendarId":"1","title":"私密会议","allDay":true,"startDate":"2026-07-15","endDate":"2026-07-17"}`, instance))
	if _, err := db.Exec(`CREATE TEMP TRIGGER fail_receipt BEFORE INSERT ON calendar_requests BEGIN SELECT RAISE(ABORT,'interrupted'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(ctx, db, false, "events/create", payload); err == nil {
		t.Fatal("receipt failure ignored")
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM calendar_events").Scan(&n); err != nil || n != 0 {
		t.Fatal("event without receipt", n, err)
	}
	if _, err := db.Exec("DROP TRIGGER fail_receipt"); err != nil {
		t.Fatal(err)
	}
	first, err := Write(ctx, db, false, "events/create", payload)
	if err != nil || first.Replayed || first.Version != 1 {
		t.Fatal(first, err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openTestDB(t, path)
	second, err := Write(ctx, db, false, "events/create", payload)
	if err != nil || !second.Replayed || second.RefreshRequired || second.ID != first.ID {
		t.Fatal(second, err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM calendar_events e JOIN calendar_requests r ON e.id=r.result_id
 WHERE e.version=r.result_version AND e.title='私密会议' AND r.receipt NOT LIKE '%私密会议%'`).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err = Write(ctx, db, false, "calendars/create", payload); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}

func TestConcurrentEventWrites(t *testing.T) {
	db := openTestDB(t, filepath.Join(t.TempDir(), "daybook.db"))
	instance := storage.Pref(db, "tasks.instance")
	body := func(key, title string, update bool) []byte {
		m := map[string]any{"instance": instance, "requestId": key, "calendarId": "1", "title": title, "allDay": true, "startDate": "2026-07-15", "endDate": "2026-07-16"}
		if update {
			m["id"] = "1"
			m["version"] = 1
		}
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	ctx := context.Background()
	original := body("same", "会议", false)
	var wg sync.WaitGroup
	var receipts [2]Receipt
	var failures [2]error
	for i := range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); receipts[i], failures[i] = Write(ctx, db, true, "events/create", original) }()
	}
	wg.Wait()
	if failures[0] != nil || failures[1] != nil || receipts[0].ID != "1" || receipts[1].ID != "1" || receipts[0].Replayed == receipts[1].Replayed {
		t.Fatal(receipts, failures)
	}
	for i, key := range []string{"A", "B"} {
		data := body(key, key, true)
		wg.Add(1)
		go func() { defer wg.Done(); _, failures[i] = Write(ctx, db, true, "events/update", data) }()
	}
	wg.Wait()
	if (failures[0] == nil) == (failures[1] == nil) || !errors.Is(errors.Join(failures[:]...), ErrVersion) {
		t.Fatal(failures)
	}
	replay, err := Write(ctx, db, true, "events/create", original)
	if err != nil || !replay.RefreshRequired || !replay.Replayed || replay.Version != 1 {
		t.Fatal(replay, err)
	}
	var title string
	if err = db.QueryRow("SELECT title FROM calendar_events WHERE version=2").Scan(&title); err != nil || (title == "A") != (failures[0] == nil) {
		t.Fatal(title, err)
	}
}
