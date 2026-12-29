package reminders

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/notify"
	"daybook/backend/internal/storage"
)

type reminderBody = map[string]any

func writeCalendar(t *testing.T, a *Service, op string, p reminderBody) calendar.Receipt {
	t.Helper()
	p["instance"], p["requestId"] = storage.Pref(a.DB, "tasks.instance"), rand.Text()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	v, err := calendar.Write(t.Context(), a.DB, true, op, raw)
	if err != nil {
		t.Fatalf("%s: %v", op, err)
	}
	return v
}

func reminderFixture(t *testing.T, repeating bool, rules ...calendar.ReminderRule) (*Service, calendar.Receipt, reminderBody, time.Time) {
	t.Helper()
	a := testService(t)
	if _, err := a.DB.Exec(`INSERT INTO channels VALUES ('wecom','{}'),('email','{}')`); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2090, 1, 1, 12, 0, 0, 0, time.UTC)
	p := reminderBody{"calendarId": "1", "title": "午餐", "description": "私密备注", "location": "私密地点", "startDate": "2090-01-01", "endDate": "2090-01-01", "startTime": "12:00", "endTime": "12:30", "timezone": "UTC"}
	key := "single"
	if repeating {
		p["rule"] = reminderBody{"frequency": "daily", "count": 4}
		key = "2090-01-01"
	}
	e := writeCalendar(t, a, "events/create", p)
	r := writeCalendar(t, a, "reminders", reminderBody{"id": e.ID, "occurrenceId": key, "version": e.Version, "rules": rules})
	p["id"], p["version"] = e.ID, r.Version
	return a, r, p, start
}

func TestCalendarDispatchSeries(t *testing.T) {
	a, r, p, at := reminderFixture(t, true, calendar.ReminderRule{Value: 5, Unit: "minute", Channel: "wecom"}, calendar.ReminderRule{Unit: "minute", Channel: "email"})
	var calls []string
	check := func(now time.Time, want int) {
		t.Helper()
		err := a.Dispatch(now, func(_ context.Context, ch string, _ notify.Config, text string) error {
			if strings.Contains(text, "私密") || !strings.Contains(text, "午餐") {
				t.Fatal(text)
			}
			calls = append(calls, ch)
			return nil
		})
		if err != nil || len(calls) != want {
			t.Fatalf("%s: %v %v", now, calls, err)
		}
	}
	check(at.Add(-5*time.Minute), 1)
	if calls[0] != "wecom" {
		t.Fatal(calls)
	}
	check(at, 2)
	p["title"], p["scope"] = "午餐会", "series"
	r = writeCalendar(t, a, "events/update", p)
	check(at, 2)
	p["version"], p["scope"], p["occurrenceId"] = r.Version, "one", "2090-01-02"
	p["startDate"], p["endDate"] = "2090-01-02", "2090-01-02"
	p["startTime"], p["endTime"] = "13:00", "13:30"
	delete(p, "rule")
	r = writeCalendar(t, a, "events/update", p)
	check(at.Add(24*time.Hour), 2)
	check(at.Add(25*time.Hour), 4)
	r = writeCalendar(t, a, "events/delete", reminderBody{"id": r.ID, "version": r.Version, "scope": "one", "occurrenceId": "2090-01-03"})
	check(at.Add(48*time.Hour), 4)
	p["version"], p["scope"], p["occurrenceId"] = r.Version, "following", "2090-01-04"
	p["startDate"], p["endDate"] = "2090-01-04", "2090-01-04"
	split := writeCalendar(t, a, "events/update", p)
	if split.ID == r.ID {
		t.Fatal("expected new tail")
	}
	check(at.Add(72*time.Hour), 4)
	check(at.Add(73*time.Hour), 6)
	check(at.Add(73*time.Hour+30*time.Second), 6)
}

func TestCalendarReminderRetryAndChannel(t *testing.T) {
	for _, op := range []string{"retry", "replace", "delete", "move", "archive", "expire", "timeout"} {
		t.Run(op, func(t *testing.T) {
			a, r, p, at := reminderFixture(t, false, calendar.ReminderRule{Unit: "minute", Channel: "wecom"})
			calls := 0
			tick := func(sec int) {
				t.Helper()
				if err := a.dispatchCalendar(t.Context(), at.Add(time.Duration(sec)*time.Second), func(context.Context, string, notify.Config, string) error {
					calls++
					if op == "timeout" {
						return context.DeadlineExceeded
					}
					return errors.New("offline")
				}); err != nil {
					t.Fatal(err)
				}
			}
			tick(0)
			want := "cancelled"
			switch op {
			case "retry":
				want = "failed"
				p["title"] = "午餐会"
				writeCalendar(t, a, "events/update", p)
				tick(59)
				if calls != 1 {
					t.Fatal(calls)
				}
				tick(60)
				tick(179)
				if calls != 2 {
					t.Fatal(calls)
				}
				tick(180)
			case "replace":
				if _, err := a.DB.Exec("INSERT OR REPLACE INTO channels VALUES ('wecom','{}')"); err != nil {
					t.Fatal(err)
				}
			case "delete":
				writeCalendar(t, a, "events/delete", reminderBody{"id": r.ID, "version": r.Version})
			case "move":
				p["startTime"] = "12:10"
				writeCalendar(t, a, "events/update", p)
			case "archive":
				c := writeCalendar(t, a, "calendars/create", reminderBody{"name": "临时", "color": "#454545"})
				p["calendarId"] = c.ID
				writeCalendar(t, a, "events/update", p)
				writeCalendar(t, a, "calendars/archive", reminderBody{"id": c.ID, "eventCount": 1, "version": 1})
			case "expire":
				want = "expired"
			case "timeout":
				want = "unknown"
			}
			tick(1801)
			var state string
			if err := a.DB.QueryRow("SELECT state FROM calendar_deliveries").Scan(&state); err != nil || state != want {
				t.Fatalf("%s, want %s, %v", state, want, err)
			}
			if op == "retry" && calls != 3 || op != "retry" && calls != 1 {
				t.Fatal(calls)
			}
		})
	}
}

func TestCalendarReminderConcurrentDispatch(t *testing.T) {
	a, _, _, at := reminderFixture(t, false, calendar.ReminderRule{Unit: "hour", Channel: "wecom"})
	var calls atomic.Int32
	var group sync.WaitGroup
	for i := 0; i < 4; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			if err := a.dispatchCalendar(t.Context(), at, func(context.Context, string, notify.Config, string) error {
				calls.Add(1)
				// 外发过程中仍能占用唯一连接查询。
				var n int
				return a.DB.QueryRow("SELECT count(*) FROM channels").Scan(&n)
			}); err != nil {
				t.Error(err)
			}
		}()
	}
	group.Wait()
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}

func TestCalendarReminderWallTime(t *testing.T) {
	v := calendar.Timing{StartDate: "2028-03-12", StartTime: "09:00", EndDate: "2028-03-12", EndTime: "10:00", Timezone: "America/New_York"}
	if err := v.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		n          int
		unit, want string
	}{{1, "day", "2028-03-11 09:00"}, {24, "hour", "2028-03-11 08:00"}} {
		at, err := (calendar.ReminderRule{Value: tc.n, Unit: tc.unit}).Fire(v, "UTC")
		if err != nil || at.Format("2006-01-02 15:04") != tc.want {
			t.Fatal(at, err)
		}
	}
	at, err := (calendar.ReminderRule{Unit: "day", Clock: "02:30"}).Fire(calendar.Timing{AllDay: true, StartDate: v.StartDate}, v.Timezone)
	if err != nil || at.Format("15:04") != "03:00" {
		t.Fatal(at, err)
	}
}

func TestCalendarReminderLeaseAndRebind(t *testing.T) {
	for _, op := range []string{"lease", "rebind", "delete"} {
		t.Run(op, func(t *testing.T) {
			a, r, _, at := reminderFixture(t, false, calendar.ReminderRule{Unit: "minute", Channel: "email"})
			if err := a.enqueueCalendar(t.Context(), at); err != nil {
				t.Fatal(err)
			}
			var row int64
			if err := a.DB.QueryRow("SELECT rowid FROM calendar_deliveries").Scan(&row); err != nil {
				t.Fatal(err)
			}
			j, err := a.claimCalendar(row, at)
			if err != nil || j.lease == "" {
				t.Fatal(err)
			}
			bad := j
			bad.lease = "other"
			if err = a.finishCalendar(bad, at, "sent"); err != nil {
				t.Fatal(err)
			}
			want := "cancelled"
			switch op {
			case "lease":
				if err = a.dispatchCalendar(t.Context(), at.Add(time.Minute), func(context.Context, string, notify.Config, string) error {
					t.Fatal("lease expiry must not redeliver")
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				want = "unknown"
			case "rebind":
				if _, err = a.DB.Exec("INSERT OR REPLACE INTO channels VALUES ('email','{}')"); err != nil {
					t.Fatal(err)
				}
			case "delete":
				writeCalendar(t, a, "events/delete", reminderBody{"id": r.ID, "version": r.Version})
			}
			if err = a.finishCalendar(j, at, "queued"); err != nil {
				t.Fatal(err)
			}
			var state string
			if err = a.DB.QueryRow("SELECT state FROM calendar_deliveries").Scan(&state); err != nil || state != want {
				t.Fatal(state, err)
			}
		})
	}
}

func TestCalendarReminderAllDay(t *testing.T) {
	a, r, _, _ := reminderFixture(t, false, calendar.ReminderRule{Value: 1, Unit: "day", Channel: "email", Clock: "08:00"})
	if _, err := a.DB.Exec("UPDATE calendar_preferences SET timezone='Asia/Shanghai'"); err != nil {
		t.Fatal(err)
	}
	writeCalendar(t, a, "events/update", reminderBody{"id": r.ID, "version": r.Version, "calendarId": "1", "title": "假期", "allDay": true, "startDate": "2090-01-01", "endDate": "2090-01-04"})
	at := time.Date(2089, 12, 31, 0, 0, 0, 0, time.UTC)
	calls := 0
	for _, delta := range []int{-1, 5, 8, 1440} {
		err := a.dispatchCalendar(t.Context(), at.Add(time.Duration(delta)*time.Minute), func(_ context.Context, _ string, _ notify.Config, msg string) error {
			calls++
			if !strings.Contains(msg, "2090-01-01 全天 假期") {
				t.Fatal(msg)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if delta < 0 && calls != 0 || delta > 0 && calls != 1 {
			t.Fatal(delta, calls)
		}
	}
}
