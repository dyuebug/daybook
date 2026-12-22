package ical

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestWrite(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	events := []Event{
		{ID: "habit-23", Date: "2028-02-29", Title: "晨练", Daily: true},
		{ID: "todo-35", Date: "2027-01-01", Time: "00:15", Title: "新年",
			Updated: time.Date(2026, 12, 21, 23, 30, 0, 0, loc)},
	}
	var b bytes.Buffer
	if err := Write(&b, events, loc); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Daybook//Calendar//ZH",
		"BEGIN:VEVENT", "UID:habit-23@daybook.local", "DTSTAMP:19700101T000000Z",
		"DTSTART;VALUE=DATE:20280229", "SUMMARY:晨练", "RRULE:FREQ=DAILY", "END:VEVENT",
		"BEGIN:VEVENT", "UID:todo-35@daybook.local", "DTSTAMP:20261221T153000Z",
		"DTSTART:20261231T161500Z", "SUMMARY:新年", "END:VEVENT", "END:VCALENDAR", "",
	}
	if b.String() != strings.Join(want, "\r\n") {
		t.Fatalf("unexpected output: %q", b.String())
	}
}

func TestTextAndFolding(t *testing.T) {
	title := strings.Repeat("周末🚴", 40)
	e := Event{ID: "abcd", Date: "2026-03-01", Title: title + "\r\nEND:VEVENT\r,;\\\n"}
	var b bytes.Buffer
	if err := Write(&b, []Event{e}, nil); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(b.String(), "\r\n") {
		if len(line) > 75 || !utf8.ValidString(line) {
			t.Errorf("invalid fold: %q", line)
		}
	}
	unfolded := strings.ReplaceAll(b.String(), "\r\n ", "")
	if !strings.Contains(unfolded, "SUMMARY:"+title+"\\nEND:VEVENT\\n\\,\\;\\\\\\n\r\n") {
		t.Errorf("unexpected escaping: %q", unfolded)
	}
}

func TestInvalidEvents(t *testing.T) {
	for _, e := range []Event{
		{Date: "2026-05-01"},
		{ID: "a", Date: "2027-02-29"},
		{ID: "b", Date: "2026-04-02", Time: "1:20"},
		{ID: "c", Date: "2026-04-02", Time: "25:00"},
		{ID: "d", Date: "2026-04-02", Title: "\x00"},
		{ID: "e", Date: "2026-04-02", Title: "\xff"},
	} {
		if err := Write(io.Discard, []Event{e}, time.UTC); err == nil {
			t.Errorf("accepted invalid input: %#v", e)
		}
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestWriteErrors(t *testing.T) {
	for _, count := range []int{1, 5000} {
		e := Event{ID: "1", Date: "2026-05-01", Title: strings.Repeat("a", count)}
		if err := Write(brokenWriter{}, []Event{e}, nil); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("expected pipe error, got %v", err)
		}
	}
}
