package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestCalendarRuleJSON(t *testing.T) {
	var rule Rule
	for _, value := range []string{
		`{"frequency":"daily","count":0}`,
		`{"frequency":"daily","interval":0}`,
		`{"frequency":"daily","unknown":true}`,
	} {
		if json.Unmarshal([]byte(value), &rule) == nil {
			t.Fatalf("accepted %s", value)
		}
	}
	if err := json.Unmarshal([]byte(`{"frequency":"weekly","weekdays":[3],"count":4,"interval":2}`), &rule); err != nil || rule.Frequency != "weekly" || rule.Count != 4 || rule.Interval != 2 || !slices.Equal(rule.Weekdays, []int{3}) {
		t.Fatalf("round trip: %+v %v", rule, err)
	}
}

func project(t *testing.T, v Timing, from, until, zone string) []Occurrence {
	t.Helper()
	if err := v.Validate(); err != nil {
		t.Fatal(err)
	}
	w, err := NewWindow(from, until, zone)
	if err != nil {
		t.Fatal(err)
	}
	result, err := v.Occurrences(t.Context(), w, 100)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestCalendarRuleValidation(t *testing.T) {
	for _, r := range []Rule{
		{Frequency: "hourly"}, {Frequency: "none", Count: 1},
		{Frequency: "daily", Weekdays: []int{1}}, {Frequency: "monthly", Interval: -1},
		{Frequency: "yearly", Interval: 1000}, {Frequency: "weekly", Weekdays: []int{2}},
		{Frequency: "weekly", Weekdays: []int{1, 8}}, {Frequency: "weekly", Weekdays: []int{1, 1}},
		{Frequency: "daily", Count: 1001}, {Frequency: "weekly", Count: -1},
		{Frequency: "daily", Until: "2024-02-30"}, {Frequency: "daily", Until: "2023-12-31"},
		{Frequency: "daily", Count: 1, Until: "2024-01-01"},
	} {
		v := Timing{AllDay: true, StartDate: "2024-01-01", EndDate: "2024-01-02", Rule: r}
		if v.Validate() == nil {
			t.Errorf("accepted invalid rule: %+v", r)
		}
	}
}

func TestCalendarCivilRecurrence(t *testing.T) {
	for _, tc := range []struct {
		anchor, end, from, until string
		rule                     Rule
		want                     []string
	}{
		{"2024-01-31", "2024-02-01", "2024-02-27", "2024-04-01", Rule{Frequency: "monthly", Count: 2}, []string{"2024-03-31"}},
		{"2024-01-31", "2024-02-01", "2024-03-01", "2024-04-01", Rule{Frequency: "monthly", Count: 1}, nil},
		{"2024-02-29", "2024-03-01", "2028-02-28", "2028-03-02", Rule{Frequency: "yearly", Count: 2}, []string{"2028-02-29"}},
		{"2024-01-03", "2024-01-04", "2024-01-01", "2024-01-23", Rule{Frequency: "weekly", Interval: 2, Weekdays: []int{3, 1, 7}, Until: "2024-01-17"}, []string{"2024-01-03", "2024-01-07", "2024-01-15", "2024-01-17"}},
		{"1900-01-01", "1900-01-02", "9998-12-30", "9999-01-01", Rule{Frequency: "daily"}, []string{"9998-12-30", "9998-12-31"}},
		{"1900-01-01", "1900-01-03", "9998-12-31", "9999-01-01", Rule{Frequency: "daily"}, []string{"9998-12-30"}},
		{"1900-01-01", "1900-01-02", "9998-12-30", "9999-01-01", Rule{Frequency: "yearly"}, nil},
		{"1900-01-01", "1900-01-02", "9998-01-01", "9998-01-02", Rule{Frequency: "monthly", Interval: 6}, []string{"9998-01-01"}},
		{"2026-12-31", "2027-01-04", "2027-01-03", "2027-01-04", Rule{Frequency: "daily", Interval: 2}, []string{"2026-12-31", "2027-01-02"}},
		{"2026-12-31", "2027-01-04", "2027-01-04", "2027-01-05", Rule{}, nil},
		{"2026-12-31", "2027-01-04", "2026-12-30", "2026-12-31", Rule{}, nil},
		{"2026-12-31", "2027-01-04", "2027-01-03", "2027-01-04", Rule{}, []string{"single"}},
	} {
		v := Timing{AllDay: true, StartDate: tc.anchor, EndDate: tc.end, Rule: tc.rule}
		got := project(t, v, tc.from, tc.until, "Pacific/Auckland")
		var keys []string
		for _, o := range got {
			keys = append(keys, o.Key)
		}
		if !slices.Equal(keys, tc.want) {
			t.Errorf("%+v: got %v", tc, keys)
		}
	}
}

func TestCalendarTimedRecurrence(t *testing.T) {
	v := Timing{StartDate: "2026-03-07", EndDate: "2026-03-07", StartTime: "02:30", EndTime: "03:30", Timezone: "America/New_York", Rule: Rule{Frequency: "daily", Count: 2}}
	got := project(t, v, "2026-03-08", "2026-03-11", "UTC")
	if len(got) != 1 || got[0].Key != "2026-03-09" || *got[0].StartOffset != -4*3600 {
		t.Fatalf("gap counted: %+v", got)
	}
	v.StartTime = "23:30"
	v.EndDate = "2026-03-08"
	got = project(t, v, "2026-03-08", "2026-03-09", "Asia/Shanghai")
	if len(got) != 1 || got[0].Key != "2026-03-07" || got[0].EndDate != "2026-03-08" || *got[0].EndAt-*got[0].StartAt != 3*3600 {
		t.Fatalf("overnight: %+v", got)
	}
	v = Timing{StartDate: "2026-01-01", EndDate: "2026-01-02", StartTime: "23:00", EndTime: "00:00", Timezone: "UTC"}
	if got = project(t, v, "2026-01-02", "2026-01-03", "UTC"); len(got) != 0 {
		t.Fatal("included midnight end")
	}
	if got = project(t, v, "2026-01-01", "2026-01-02", "Asia/Shanghai"); len(got) != 0 {
		t.Fatal("included following day")
	}
	if got = project(t, v, "2026-01-02", "2026-01-03", "Asia/Shanghai"); len(got) != 1 {
		t.Fatal("missed shifted occurrence")
	}
}

func TestCalendarOccurrenceBudget(t *testing.T) {
	v := Timing{AllDay: true, StartDate: "2026-01-01", EndDate: "2026-01-03", Rule: Rule{Frequency: "daily"}}
	if err := v.Validate(); err != nil {
		t.Fatal(err)
	}
	w, err := NewWindow("2026-01-02", "2026-01-03", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Occurrences(t.Context(), w, 1); !errors.Is(err, ErrLimit) {
		t.Fatalf("limit: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := v.Occurrences(ctx, w, 2); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
