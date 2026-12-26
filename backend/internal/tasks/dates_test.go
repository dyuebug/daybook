package tasks

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestTaskLocation(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("CREATE TABLE prefs(key TEXT PRIMARY KEY, value TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if loc, err := Location(db); err != nil || loc != time.Local {
		t.Fatalf("default: %v %v", loc, err)
	}
	for _, name := range []string{"UTC", "Asia/Shanghai"} {
		if err := SetTimezone(db, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"", "Invalid/Timezone"} {
		if err := SetTimezone(db, name); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted %q: %v", name, err)
		}
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if loc, err := Location(tx); err != nil || loc.String() != "Asia/Shanghai" {
		t.Fatalf("transaction: %v %v", loc, err)
	}
}

func TestScheduleNormalization(t *testing.T) {
	const day = "2024-02-29"
	for _, tc := range []struct {
		s           Schedule
		date, clock string
		allDay      bool
	}{
		{Schedule{AllDay: true}, "", "", false},
		{Schedule{DueDate: day}, day, "", true},
		{Schedule{StartDate: day}, day, "", true},
		{Schedule{StartDate: day, StartTime: "12:30"}, day, "12:30", false},
		{Schedule{StartDate: day, StartTime: "23:00", DueDate: "2024-03-01", DueTime: "01:00"}, "2024-03-01", "01:00", false},
		{Schedule{StartDate: day, StartTime: "23:00", DueDate: day}, day, "", false},
		{Schedule{StartDate: day, DueDate: day, DueTime: "00:01"}, day, "00:01", false},
	} {
		if err := tc.s.Normalize(time.UTC); err != nil {
			t.Fatal(err)
		}
		date, clock := tc.s.Legacy()
		if date != tc.date || clock != tc.clock || tc.s.AllDay != tc.allDay {
			t.Fatalf("schedule %+v, legacy %s %s", tc.s, date, clock)
		}
	}
	for _, s := range []Schedule{
		{StartDate: "1899-12-31"}, {DueDate: "9999-01-01"}, {DueDate: "2023-02-29"},
		{DueTime: "12:00"}, {StartTime: "12:00"}, {DueDate: day, DueTime: "1:00"},
		{DueDate: day, DueTime: "24:00"}, {StartDate: day, DueDate: "2024-02-28"},
		{StartDate: day, StartTime: "10:00", DueDate: day, DueTime: "09:59"},
	} {
		if err := s.Normalize(time.UTC); !errors.Is(err, ErrInvalid) {
			t.Errorf("invalid schedule %+v: %v", s, err)
		}
	}
}

func TestTaskDueBoundaries(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	gap := Schedule{DueDate: "2024-03-10", DueTime: "02:15"}
	if err := gap.Normalize(ny); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nonexistent local time: %v", err)
	}
	check := func(s Schedule, now string, want bool) {
		t.Helper()
		instant, err := time.Parse(time.RFC3339, now)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := s.IsOverdue(instant, ny); err != nil || got != want {
			t.Fatalf("%+v at %s: %v %v", s, now, got, err)
		}
	}
	check(Schedule{}, "2024-03-11T04:00:00Z", false)
	check(Schedule{StartDate: "2024-03-10"}, "2024-03-11T04:00:00Z", false)
	check(Schedule{DueDate: "2024-03-10"}, "2024-03-11T03:59:59Z", false)
	check(Schedule{DueDate: "2024-03-10"}, "2024-03-11T04:00:00Z", true)
	fold := Schedule{DueDate: "2024-11-03", DueTime: "01:30"}
	check(fold, "2024-11-03T05:30:00Z", false)
	check(fold, "2024-11-03T05:30:01Z", true)
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	ambiguous, err := endpoint("2024-10-27", "02:30", berlin)
	if err != nil || ambiguous.UTC().Format(time.RFC3339) != "2024-10-27T00:30:00Z" {
		t.Fatalf("ambiguous hour: %v %v", ambiguous, err)
	}
}

func TestTaskDayRanges(t *testing.T) {
	for _, tc := range []struct {
		zone, now     string
		offset, count int
		first, until  string
		hours         int
	}{
		{"Asia/Shanghai", "2024-12-31T17:01:00Z", 0, 1, "2025-01-01", "2025-01-02", 24},
		{"Asia/Shanghai", "2024-02-28T10:00:00Z", 1, 1, "2024-02-29", "2024-03-01", 24},
		{"America/New_York", "2024-03-10T08:00:00Z", 0, 1, "2024-03-10", "2024-03-11", 23},
		{"America/New_York", "2024-11-03T08:00:00Z", 0, 1, "2024-11-03", "2024-11-04", 25},
		{"America/New_York", "2024-11-01T10:00:00Z", 0, 7, "2024-11-01", "2024-11-08", 169},
		{"America/Sao_Paulo", "2018-11-04T08:00:00Z", 0, 1, "2018-11-04", "2018-11-05", 23},
	} {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		now, err := time.Parse(time.RFC3339, tc.now)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Days(now, loc, tc.offset, tc.count)
		if err != nil || got.Start.Format(time.DateOnly) != tc.first || got.End.Format(time.DateOnly) != tc.until || got.End.Sub(got.Start) != time.Duration(tc.hours)*time.Hour {
			t.Errorf("%+v: %+v %v", tc, got, err)
		}
	}
	if _, err := CalendarRange("2024-01-02", "2024-01-01", time.UTC); !errors.Is(err, ErrInvalid) {
		t.Fatal("accepted reversed range")
	}
	if _, err := CalendarRange("9998-12-31", "9999-01-01", time.UTC); err != nil {
		t.Fatal(err)
	}
	if !validUntil("9999-01-01") || validUntil("9999-01-02") || ValidDate("9999-01-01") {
		t.Fatal("exclusive date boundary")
	}
}
