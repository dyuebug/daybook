package reminders

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/testutil"
)

func milestoneExec(t *testing.T, a *Service, query string, args ...any) {
	t.Helper()
	if _, err := a.DB.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func TestMilestoneDispatch(t *testing.T) {
	const special = "已满 365 天 · 第 1 周年"
	for _, tt := range []struct {
		name, ordinaryTime string
		disabled           bool
		want               []string
	}{
		{"仅里程碑", "", false, []string{"09:00 倒数日 · 纪念日 · " + special}},
		{"同时合并", "09:00", false, []string{"09:00 倒数日 · 纪念日（就是今天） · " + special}},
		{"分开发送", "09:01", false, []string{"09:00 倒数日 · 纪念日 · " + special, "09:01 倒数日 · 纪念日"}},
		{"全局关闭保留普通提醒", "09:00", true, []string{"09:00 倒数日 · 纪念日"}},
		{"全局关闭", "", true, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := testService(t)
			milestoneExec(t, a, "INSERT INTO channels VALUES ('qq','{}')")
			event := testutil.Save(t, a.DB, records.Record{Kind: "count", Date: "2024-02-29", Title: "纪念日", Time: tt.ordinaryTime, Remind: tt.ordinaryTime != ""})
			milestoneExec(t, a, "UPDATE countdown_meta SET repeat_type='yearly',include_start_day=1 WHERE record_id=?", event.ID)
			key := records.MilestonePrefix + strconv.FormatInt(event.ID, 10)
			milestoneExec(t, a, "INSERT INTO prefs VALUES(?,?)", key, `{"enabled":true,"days":[365],"annual":true,"mode":"elapsed","remind":true,"time":"09:00"}`)
			if tt.disabled {
				milestoneExec(t, a, "INSERT INTO prefs VALUES(?,'0')", records.MilestoneSwitch)
			}
			calls := 0
			send := func(_ context.Context, _ string, _ notify.Config, text string) error {
				if calls >= len(tt.want) || text != "日序提醒 | "+tt.want[calls] {
					t.Fatalf("call %d: %q, want %v", calls, text, tt.want)
				}
				calls++
				return nil
			}
			now := time.Date(2025, 2, 28, 9, 2, 0, 0, time.Local)
			for _, at := range []time.Time{now.AddDate(0, 0, -1), now, now.Add(time.Minute)} {
				if err := a.Dispatch(at, send); err != nil {
					t.Fatal(err)
				}
			}
			var deliveries, count int
			if err := a.DB.QueryRow("SELECT count(*),(SELECT count(*) FROM records) FROM deliveries").Scan(&deliveries, &count); err != nil {
				t.Fatal(err)
			}
			if calls != len(tt.want) || deliveries != len(tt.want) || count != 1 {
				t.Fatalf("calls=%d deliveries=%d records=%d want=%v", calls, deliveries, count, tt.want)
			}
		})
	}
}

func TestMilestoneRetryEligibility(t *testing.T) {
	a := testService(t)
	milestoneExec(t, a, "INSERT INTO channels VALUES ('qq','{}')")
	event := testutil.Save(t, a.DB, records.Record{Kind: "count", Date: "2026-01-01", Title: "在一起"})
	key := records.MilestonePrefix + strconv.FormatInt(event.ID, 10)
	const opts = `{"enabled":true,"days":[100],"annual":false,"mode":"ordinal","remind":true,"time":"23:58"}`
	milestoneExec(t, a, "INSERT INTO prefs VALUES (?,?)", key, opts)
	now := time.Date(2026, 4, 11, 0, 1, 0, 0, time.Local)
	calls := 0
	send := func(_ context.Context, _ string, _ notify.Config, text string) error {
		calls++
		if !strings.HasSuffix(text, "在一起 · 第 100 天") {
			t.Fatal(text)
		}
		if calls == 1 {
			return errors.New("mock failure")
		}
		return nil
	}
	check := func(want int, state string) {
		t.Helper()
		if err := a.Dispatch(now, send); err != nil || calls != want {
			t.Fatalf("err=%v calls=%d want=%d", err, calls, want)
		}
		deliveryStatus(t, a, state)
		now = now.Add(time.Minute)
	}
	check(1, "queued")
	milestoneExec(t, a, "INSERT INTO prefs VALUES (?,'0')", records.MilestoneSwitch)
	check(1, "ready")
	milestoneExec(t, a, "UPDATE prefs SET value='1' WHERE key=?", records.MilestoneSwitch)
	milestoneExec(t, a, "UPDATE countdown_meta SET archived=1 WHERE record_id=?", event.ID)
	check(1, "ready")
	milestoneExec(t, a, "UPDATE countdown_meta SET archived=0 WHERE record_id=?", event.ID)
	milestoneExec(t, a, "UPDATE records SET date='2026-01-02' WHERE id=?", event.ID)
	check(1, "ready")
	milestoneExec(t, a, "UPDATE records SET date=? WHERE id=?", event.Date, event.ID)
	for _, raw := range []string{
		strings.Replace(opts, "ordinal", "elapsed", 1),
		strings.Replace(opts, "23:58", "15:00", 1),
		strings.Replace(opts, `"enabled":true`, `"enabled":false`, 1),
		strings.Replace(opts, `"remind":true`, `"remind":false`, 1),
		strings.Replace(opts, "[100]", "[100,100]", 1),
		"broken",
	} {
		milestoneExec(t, a, "UPDATE prefs SET value=? WHERE key=?", raw, key)
		check(1, "ready")
	}
	milestoneExec(t, a, "UPDATE prefs SET value=? WHERE key=?", opts, key)
	check(2, "sent")
}

func TestMilestoneSwitchDuringDispatch(t *testing.T) {
	a := testService(t)
	milestoneExec(t, a, "INSERT INTO channels VALUES ('qq','{}'), ('wecom','{}')")
	event := testutil.Save(t, a.DB, records.Record{Kind: "count", Date: "2026-01-01", Title: "在一起"})
	key := records.MilestonePrefix + strconv.FormatInt(event.ID, 10)
	milestoneExec(t, a, "INSERT INTO prefs VALUES (?,?)", key, `{"enabled":true,"days":[123],"annual":false,"mode":"elapsed","remind":true,"time":"09:00"}`)
	now := time.Date(2026, 5, 4, 9, 0, 0, 0, time.Local)
	calls := 0
	send := func(_ context.Context, _ string, _ notify.Config, text string) error {
		calls++
		milestoneExec(t, a, "INSERT INTO prefs VALUES (?,'0')", records.MilestoneSwitch)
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
