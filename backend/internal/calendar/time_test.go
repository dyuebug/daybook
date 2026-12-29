package calendar

import (
	"testing"
	"time"
)

func TestCalendarWindow(t *testing.T) {
	for _, tc := range []struct {
		from, until, zone string
		hours             int64
	}{
		{"2026-03-08", "2026-03-09", "America/New_York", 23},
		{"2026-11-01", "2026-11-02", "America/New_York", 25},
		{"2018-11-04", "2018-11-05", "America/Sao_Paulo", 23},
		{"2011-12-30", "2011-12-31", "Pacific/Apia", 0},
		{"9998-12-31", "9999-01-01", "UTC", 24},
		{"1900-01-01", "1900-02-12", "UTC", 42 * 24},
		{"1899-12-31", "1900-01-02", "UTC", -1},
		{"9998-12-31", "9999-01-02", "UTC", -1},
		{"2026-02-29", "2026-03-01", "UTC", -1},
		{"2026-03-01", "2026-03-01", "UTC", -1},
		{"2026-03-02", "2026-03-01", "UTC", -1},
		{"2026-03-01", "2026-04-13", "UTC", -1},
		{"2026-03-01", "2026-03-02", "Nowhere/Invalid", -1},
	} {
		w, err := NewWindow(tc.from, tc.until, tc.zone)
		if tc.hours == -1 {
			if err == nil {
				t.Errorf("accepted invalid window %+v", tc)
			}
			continue
		}
		if err != nil || w.End-w.Start != tc.hours*3600 {
			t.Errorf("%+v: %+v %v", tc, w, err)
		}
	}
}

func TestCalendarTiming(t *testing.T) {
	timed := Timing{StartDate: "2026-11-01", StartTime: "01:30", EndDate: "2026-11-01", EndTime: "02:30", Timezone: "America/New_York"}
	if err := timed.Validate(); err != nil || *timed.EndAt-*timed.StartAt != 7200 || *timed.StartOffset != -4*3600 || *timed.EndOffset != -5*3600 {
		t.Fatalf("first 01:30: %+v %v", timed, err)
	}
	timed.StartOffset = timed.EndOffset
	if err := timed.Validate(); err != nil || *timed.EndAt-*timed.StartAt != 3600 {
		t.Fatalf("second 01:30: %+v %v", timed, err)
	}
	badOffset := 0
	timed.StartOffset = &badOffset
	if timed.Validate() == nil {
		t.Fatal("accepted unrelated offset")
	}
	allDay := Timing{AllDay: true, StartDate: "2024-02-29", EndDate: "2024-03-01"}
	if err := allDay.Validate(); err != nil || allDay.StartAt != nil || allDay.StartOffset != nil || allDay.Rule.Frequency != "none" {
		t.Fatalf("all day: %+v %v", allDay, err)
	}
	if _, err := Zone("Local"); err != nil {
		t.Fatal(err)
	}
	for _, v := range []Timing{
		{AllDay: true, StartDate: "2026-02-29", EndDate: "2026-03-01"},
		{AllDay: true, StartDate: "2026-03-01", EndDate: "2026-03-01"},
		{AllDay: true, StartDate: "2026-03-01", EndDate: "2026-03-02", Timezone: "UTC"},
		{AllDay: true, StartDate: "2026-03-01", EndDate: "2026-03-02", StartTime: "12:00"},
		{StartDate: "2026-03-08", EndDate: "2026-03-08", StartTime: "02:30", EndTime: "04:00", Timezone: "America/New_York"},
		{StartDate: "2026-03-08", EndDate: "2026-03-08", StartTime: "9:30", EndTime: "10:00", Timezone: "UTC"},
		{StartDate: "2026-03-08", EndDate: "2026-03-08", StartTime: "09:30", EndTime: "09:30", Timezone: "UTC"},
		{StartDate: "2026-03-08", EndDate: "2026-03-08", StartTime: "09:30", EndTime: "10:00", Timezone: "Local"},
		{StartDate: "2026-03-08", EndDate: "2026-03-08", StartTime: "09:30", EndTime: "10:00"},
		{StartDate: "9998-12-31", EndDate: "9999-01-01", StartTime: "09:30", EndTime: "00:01", Timezone: "UTC"},
	} {
		if v.Validate() == nil {
			t.Errorf("accepted invalid timing: %+v", v)
		}
	}
}

func TestCalendarTimeFoldOutsideUS(t *testing.T) {
	v := Timing{StartDate: "2026-04-05", EndDate: "2026-04-05", StartTime: "01:45", EndTime: "02:00", Timezone: "Australia/Lord_Howe"}
	if err := v.Validate(); err != nil || time.Duration(*v.EndAt-*v.StartAt)*time.Second != 45*time.Minute {
		t.Fatalf("half-hour change: %+v %v", v, err)
	}
}
