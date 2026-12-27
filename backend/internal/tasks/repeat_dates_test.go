package tasks

import (
	"testing"
	"time"
)

func TestRepeatDates(t *testing.T) {
	for _, test := range []struct {
		unit, start, end           string
		interval, anchor, monthDay int
		weekdays                   []int
	}{
		{"day", "2026-12-31", "2027-01-02", 2, 31, 0, nil},
		{"weekday", "2026-12-25", "2026-12-28", 1, 25, 0, nil},
		{"week", "2026-12-23", "2027-01-06", 2, 23, 0, nil},
		{"week", "2026-12-23", "2026-12-27", 2, 23, 0, []int{1, 3, 7}},
		{"week", "2026-12-27", "2027-01-04", 2, 23, 0, []int{1, 3, 7}},
		{"month", "2025-01-31", "2025-02-28", 1, 31, 0, nil},
		{"month", "2025-02-28", "2025-03-31", 1, 31, 0, nil},
		{"month", "2025-11-30", "2026-01-15", 2, 30, 15, nil},
		{"year", "2024-02-29", "2025-02-28", 1, 29, 0, nil},
		{"year", "2027-02-28", "2028-02-29", 1, 29, 0, nil},
	} {
		r := repeatRule{Unit: test.unit, Interval: test.interval, Weekdays: test.weekdays, Mode: "plan", MonthDay: test.monthDay}
		if err := r.validate(test.start); err != nil {
			t.Fatal(err)
		}
		if got := r.nextDate(naturalDate(test.start), test.anchor).Format(time.DateOnly); got != test.end {
			t.Errorf("%+v got %s", test, got)
		}
	}
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	template := Schedule{DueDate: "2026-03-07", DueTime: "02:30", StartDate: "2026-03-06", StartTime: "23:59"}
	dst := repeatSchedule(template, naturalDate("2026-03-08"), loc)
	normal := repeatSchedule(template, naturalDate("2026-03-09"), loc)
	if dst.DueTime != "03:00" || normal.DueTime != "02:30" || normal.StartDate != "2026-03-08" {
		t.Fatal(dst, normal)
	}
}
