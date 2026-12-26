package ical

import (
	"context"
	"testing"
	"time"

	"daybook/backend/internal/records"
	"daybook/backend/internal/testutil"
)

func TestArchivedCountdownOmitted(t *testing.T) {
	db := testutil.Open(t)
	event := testutil.Save(t, db, records.Record{Kind: "count", Title: "订阅日期", Date: "2026-12-31"})
	for _, archived := range []int{0, 1, 0} {
		if _, err := db.Exec("UPDATE countdown_meta SET archived=? WHERE record_id=?", archived, event.ID); err != nil {
			t.Fatal(err)
		}
		batch, _, err := calendarBatch(context.Background(), db, 0, event.ID, time.Local)
		if err != nil || len(batch) != 1-archived {
			t.Fatalf("archived=%d events=%d err=%v", archived, len(batch), err)
		}
	}
}
