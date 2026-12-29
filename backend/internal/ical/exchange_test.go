package ical

import (
	"strings"
	"testing"
	"unicode/utf8"

	"daybook/backend/internal/calendar"
)

func TestExchangeRoundTrip(t *testing.T) {
	input := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:day\r\nSUMMARY:测试\\,折\r\n 行\\;\\\\" + strings.Repeat("会议", 24) + "\r\nDTSTART;VALUE=DATE:20240229\r\nRRULE:FREQ=YEARLY;UNTIL=20360229\r\nDESCRIPTION:第一行\\n第二行\r\nTRANSP:TRANSPARENT\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	groups, err := Parse(input)
	if err != nil || len(groups) != 1 || groups[0].Problem != "" {
		t.Fatal(err, groups)
	}
	g := groups[0]
	if g.Master.EndDate != "2024-03-01" || g.Master.Busy || g.Master.Description != "第一行\n第二行" || !strings.HasPrefix(g.Master.Title, "测试,折行;\\") {
		t.Fatal(g)
	}
	file, err := Encode(true, true, func(emit func(calendar.ExchangeGroup) error) error { return emit(g) })
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(file), "\r\n") {
		if len(line) > 75 || !utf8.ValidString(line) {
			t.Fatal(line)
		}
	}
	again, err := Parse(string(file))
	if err != nil || again[0].Problem != "" || again[0].Master.Title != g.Master.Title || again[0].Master.Rule.Until != "2036-02-29" {
		t.Fatal(err, again)
	}
}

func TestExchangeLimitsAndUnsupported(t *testing.T) {
	wrap := func(part string) string {
		return "BEGIN:VCALENDAR\nVERSION:2.0\nBEGIN:VEVENT\nUID:test\nSUMMARY:事件\n" + part + "\nEND:VEVENT\nEND:VCALENDAR\n"
	}
	for _, part := range []string{"BEGIN:VALARM\nEND:VALARM", "ATTACH:https://invalid.example", "X:" + strings.Repeat("x", lineLimit), "\xff", "URL:file://example"} {
		if _, err := Parse(wrap(part)); err == nil {
			t.Fatal("unsafe file accepted")
		}
	}
	if _, err := Parse(strings.Repeat("x", FileLimit+1)); err == nil {
		t.Fatal("file limit")
	}
	day := "DTSTART;VALUE=DATE:20261101\n"
	for _, part := range []string{
		"DTSTART:20261101T030000Z", "DTSTART:20261101T030000\nDTEND:20261101T040000",
		"DTSTART;TZID=Unknown/Zone:20261101T030000\nDTEND;TZID=Unknown/Zone:20261101T040000",
		"DTSTART;TZID=America/New_York:20260308T023000\nDTEND;TZID=America/New_York:20260308T040000",
		day + "RRULE:FREQ=DAILY;COUNT=0", day + "RRULE:FREQ=MONTHLY;BYSETPOS=1",
		day + "RRULE:FREQ=DAILY\nRRULE:FREQ=MONTHLY", day + "RDATE;VALUE=DATE:20261102",
		day + "RECURRENCE-ID;RANGE=THISANDFUTURE;VALUE=DATE:20261101",
		day + "RRULE:FREQ=DAILY\nEXDATE;VALUE=DATE:20261102,20261102",
	} {
		groups, err := Parse(wrap(part))
		if err != nil || groups[0].Problem == "" {
			t.Fatal(part, err, groups)
		}
	}
	groups, err := Parse(wrap("DTSTART;TZID=America/New_York:20261101T090000\nDTEND;TZID=America/New_York:20261101T100000\nRRULE:FREQ=DAILY;UNTIL=20261105T130000Z"))
	if err != nil || groups[0].Problem != "" || groups[0].Master.Rule.Until != "2026-11-04" {
		t.Fatal(err, groups)
	}
	if _, err = Encode(false, false, func(emit func(calendar.ExchangeGroup) error) error { return emit(groups[0]) }); err == nil {
		t.Fatal("unsafe timezone conversion")
	}
}
