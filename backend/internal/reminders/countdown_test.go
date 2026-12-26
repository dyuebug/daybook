package reminders

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/testutil"
)

func TestCountdownDispatch(t *testing.T) {
	a := testService(t)
	if _, err := a.DB.Exec("INSERT INTO channels VALUES ('qq','{}')"); err != nil {
		t.Fatal(err)
	}
	event := testutil.Save(t, a.DB, records.Record{Kind: "count", Title: "纪念日", Date: "2020-02-29", Time: "23:58", Remind: true})
	if _, err := a.DB.Exec("UPDATE countdown_meta SET repeat_type='yearly', reminder_days=3 WHERE record_id=?", event.ID); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2025, 2, 26, 0, 1, 0, 0, time.Local)
	calls := 0
	send := func(_ context.Context, _ string, _ notify.Config, text string) error {
		if !strings.Contains(text, "纪念日（还有 3 天）") {
			t.Fatal(text)
		}
		calls++
		if calls == 1 {
			return errors.New("mock failure")
		}
		return nil
	}
	check := func(at time.Time, expected int) {
		t.Helper()
		if err := a.Dispatch(at, send); err != nil || calls != expected {
			t.Fatalf("%v: got %d calls want %d, err=%v", at, calls, expected, err)
		}
	}
	check(now, 1)
	if detail := deliveryStatus(t, a, "queued"); detail.Planned != "2025-02-25 23:58" {
		t.Fatal(detail)
	}
	// 重试时重新校验提醒节点，撤销改期后可在窗口内重试。
	for i, change := range []struct {
		days     int
		archived bool
		want     int
	}{
		{2, false, 1}, {3, true, 1}, {3, false, 2}, {3, false, 2},
	} {
		if _, err := a.DB.Exec("UPDATE countdown_meta SET reminder_days=?,archived=? WHERE record_id=?", change.days, change.archived, event.ID); err != nil {
			t.Fatal(err)
		}
		check(now.Add(time.Duration(i+1)*time.Minute), change.want)
		if change.want == 1 {
			deliveryStatus(t, a, "ready")
		}
	}
	deliveryStatus(t, a, "sent")
	check(now.AddDate(0, 0, 3), 2)
	check(now.AddDate(1, 0, 0), 3)
	var anchor string
	if err := a.DB.QueryRow("SELECT date FROM records WHERE id=?", event.ID).Scan(&anchor); err != nil || anchor != event.Date {
		t.Fatal(anchor, err)
	}
}

func TestCountdownArchiveDuringDispatch(t *testing.T) {
	a := testService(t)
	if _, err := a.DB.Exec("INSERT INTO channels VALUES ('qq','{}'), ('wecom','{}')"); err != nil {
		t.Fatal(err)
	}
	event := testutil.Save(t, a.DB, records.Record{Kind: "count", Title: "生日", Date: "2024-02-10", Time: "09:05", Remind: true})
	if _, err := a.DB.Exec("UPDATE countdown_meta SET repeat_type='lunar' WHERE record_id=?", event.ID); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 2, 17, 9, 5, 0, 0, time.Local)
	calls := 0
	send := func(context.Context, string, notify.Config, string) error {
		calls++
		if _, err := a.DB.Exec("UPDATE countdown_meta SET archived=1 WHERE record_id=?", event.ID); err != nil {
			t.Fatal(err)
		}
		return nil
	}
	for _, delay := range []time.Duration{0, time.Minute, 31 * time.Minute} {
		if err := a.Dispatch(now.Add(delay), send); err != nil || calls != 1 {
			t.Fatalf("delay=%v calls=%d err=%v", delay, calls, err)
		}
	}
	var cancelled int
	if err := a.DB.QueryRow("SELECT count(*) FROM deliveries WHERE state='cancelled'").Scan(&cancelled); err != nil || cancelled != 1 {
		t.Fatal(cancelled, err)
	}
}
