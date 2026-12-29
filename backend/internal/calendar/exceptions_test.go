package calendar

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"daybook/backend/internal/storage"
)

type seriesFixture struct {
	*testing.T
	db       *sql.DB
	instance string
}

func newSeriesFixture(t *testing.T) seriesFixture {
	db := openTestDB(t, filepath.Join(t.TempDir(), "exceptions.db"))
	return seriesFixture{t, db, storage.Pref(db, "tasks.instance")}
}

func (s seriesFixture) write(op string, body any, want error) Receipt {
	s.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		s.Fatal(err)
	}
	r, err := Write(s.Context(), s.db, true, op, data)
	if !errors.Is(err, want) {
		s.Fatalf("%s: %v, want %v", data, err, want)
	}
	return r
}

func (s seriesFixture) header(key string, r Receipt) command {
	return command{Instance: s.instance, RequestID: key, ID: r.ID, Version: r.Version}
}

func (s seriesFixture) create(v Timing) Receipt {
	s.Helper()
	return s.write("events/create", saveEvent{command: s.header("create", Receipt{}), EventFields: EventFields{Timing: v, CalendarID: "1", Title: "系列"}}, nil)
}

func (s seriesFixture) detail(r Receipt) Event {
	s.Helper()
	tx, err := s.db.Begin()
	if err != nil {
		s.Fatal(err)
	}
	defer tx.Rollback()
	e, err := Detail(tx, r.ID)
	if err != nil || e.Version != r.Version {
		s.Fatal(e, err, r)
	}
	return e
}

func (s seriesFixture) selected(r Receipt, key string, want error) (EventFields, int) {
	s.Helper()
	e := s.detail(r)
	tx, err := s.db.Begin()
	if err != nil {
		s.Fatal(err)
	}
	defer tx.Rollback()
	f, n, err := Selected(s.Context(), tx, e, key)
	if !errors.Is(err, want) {
		s.Fatal(key, err, want)
	}
	return f, n
}

func (s seriesFixture) matches(from, until string, ids []string, want int) []Occurrence {
	s.Helper()
	w, err := NewWindow(from, until, "UTC")
	if err != nil {
		s.Fatal(err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		s.Fatal(err)
	}
	defer tx.Rollback()
	events, err := Candidates(s.Context(), tx, w, ids)
	if err != nil {
		s.Fatal(err)
	}
	var result []Occurrence
	for _, e := range events {
		list, err := e.Occurrences(s.Context(), w, want-len(result))
		if err != nil {
			s.Fatal(from, ids, err)
		}
		result = append(result, list...)
	}
	if len(result) != want {
		s.Fatal(from, ids, result, want)
	}
	return result
}

func TestExceptionProjectionAndVisibility(t *testing.T) {
	s := newSeriesFixture(t)
	cal := s.write("calendars/create", saveCalendar{command: s.header("calendar", Receipt{}), CalendarFields: CalendarFields{Name: "工作", Color: "#123456"}}, nil)
	r := s.create(Timing{AllDay: true, StartDate: "2027-01-31", EndDate: "2027-02-02", Rule: Rule{Frequency: "monthly", Count: 3}})
	s.selected(r, "2027-02-28", ErrNotFound)
	if _, n := s.selected(r, "2027-03-31", nil); n != 2 {
		t.Fatal(n)
	}
	m := saveEvent{command: s.header("move", r), Scope: "one", OccurrenceID: "2027-03-31", EventFields: EventFields{
		Title: "改期", CalendarID: cal.ID, Description: "仅详情", Location: "会议室", Busy: true,
		Timing: Timing{StartDate: "2026-12-31", EndDate: "2027-01-01", StartTime: "23:30", EndTime: "00:30", Timezone: "UTC"},
	}}
	r = s.write("events/update", m, nil)
	if replay := s.write("events/update", m, nil); !replay.Replayed || replay.Version != 2 {
		t.Fatal(replay)
	}
	m.OccurrenceID = "2027-05-31"
	s.write("events/update", m, ErrRequest)
	m.RequestID = "stale"
	s.write("events/update", m, ErrVersion)
	s.matches("2027-04-01", "2027-04-02", nil, 0)
	s.matches("2026-12-31", "2027-01-02", []string{"1"}, 0)
	o := s.matches("2027-01-01", "2027-01-02", []string{cal.ID}, 1)[0]
	if o.Override == nil || o.Key != "2027-03-31" || o.Override.Title != "改期" || o.Override.Color != "#123456" || !o.Override.Busy || o.Override.Description != "" || o.Override.Location != "" {
		t.Fatal(o)
	}
	f, n := s.selected(r, o.Key, nil)
	if f.StartAt == nil || *f.StartAt != *o.StartAt || f.Description != "仅详情" || n != 2 || f.Rule.Frequency != "none" {
		t.Fatal(f, n)
	}
	zero := int64(0)
	cal = s.write("calendars/archive", archiveCalendar{command: s.header("archive", cal), EventCount: &zero}, nil)
	s.matches("2026-12-31", "2027-01-02", nil, 0)
	s.matches("2027-03-31", "2027-04-02", nil, 0)
	s.selected(r, o.Key, ErrNotFound)
	s.write("calendars/restore", restoreCalendar{command: s.header("restore", cal)}, nil)
	s.matches("2026-12-31", "2027-01-02", nil, 1)
	m.command = s.header("again", r)
	m.OccurrenceID = o.Key
	m.Timing = Timing{AllDay: true, StartDate: "2027-03-31", EndDate: "2027-04-02"}
	r = s.write("events/update", m, nil)
	s.matches("2026-12-31", "2027-01-02", nil, 0)
	s.matches("2027-03-31", "2027-04-02", []string{"1"}, 0)
	s.matches("2027-03-31", "2027-04-02", nil, 1)
	r = s.write("events/delete", deleteEvent{command: s.header("cancel", r), Scope: "one", OccurrenceID: o.Key}, nil)
	s.selected(r, o.Key, ErrNotFound)
	s.matches("2027-03-31", "2027-04-02", nil, 0)
	if _, n = s.selected(r, "2027-05-31", nil); n != 3 {
		t.Fatal(n)
	}
}

func TestSplitSeriesAtomicAndRemap(t *testing.T) {
	s := newSeriesFixture(t)
	r := s.create(Timing{StartDate: "2026-03-07", EndDate: "2026-03-07", StartTime: "02:30", EndTime: "03:30", Timezone: "America/New_York", Rule: Rule{Frequency: "daily", Count: 5}})
	s.selected(r, "2026-03-08", ErrNotFound)
	if _, n := s.selected(r, "2026-03-09", nil); n != 2 {
		t.Fatal(n)
	}
	override := saveEvent{command: s.header("move", r), Scope: "one", OccurrenceID: "2026-03-10", EventFields: EventFields{
		Title: "提前到分割点之前", CalendarID: "1", Timing: Timing{AllDay: true, StartDate: "2026-02-01", EndDate: "2026-02-02"},
	}}
	r = s.write("events/update", override, nil)
	atSplit := override
	atSplit.command, atSplit.OccurrenceID = s.header("anchor", r), "2026-03-09"
	r = s.write("events/update", atSplit, nil)
	r = s.write("events/delete", deleteEvent{command: s.header("cancel", r), Scope: "one", OccurrenceID: "2026-03-11"}, nil)
	old := s.detail(r)
	m := saveEvent{command: s.header("split", r), Scope: "following", OccurrenceID: "2026-03-09", EventFields: EventFields{
		Title: "后段", CalendarID: "1", Timing: Timing{AllDay: true, StartDate: "2026-12-30", EndDate: "2026-12-31", Rule: Rule{Frequency: "daily", Count: 5}},
	}}
	s.write("events/update", m, ErrInvalid)
	m.Rule.Count = 2
	s.write("events/update", m, ErrInvalid)
	m.Rule.Count = 4
	if _, err := s.db.Exec(`CREATE TEMP TRIGGER stop_split BEFORE INSERT ON calendar_requests BEGIN SELECT RAISE(ABORT,'interrupted'); END`); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Write(t.Context(), s.db, true, "events/update", data); err == nil {
		t.Fatal("receipt failure ignored")
	}
	if _, err = s.db.Exec("DROP TRIGGER stop_split"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = s.db.QueryRow("SELECT count(*) FROM calendar_events").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if e := s.detail(r); e.Rule.Count != 5 {
		t.Fatal(e)
	}
	if f, _ := s.selected(r, "2026-03-10", nil); f.Title != override.Title {
		t.Fatal(f)
	}
	s.selected(r, "2026-03-11", ErrNotFound)
	tail := s.write("events/update", m, nil)
	if f, n := s.selected(tail, "2026-12-30", nil); f.Title != m.Title || n != 1 || f.StartDate != m.StartDate {
		t.Fatal(f, n)
	}
	if tail.ID == r.ID || tail.Version != 1 || s.detail(tail).UID == old.UID {
		t.Fatal(tail)
	}
	r.Version++
	if e := s.detail(r); e.Rule.Count != 1 {
		t.Fatal(e)
	}
	if replay := s.write("events/update", m, nil); !replay.Replayed || replay.ID != tail.ID || replay.RefreshRequired {
		t.Fatal(replay)
	}
	if f, n := s.selected(tail, "2026-12-31", nil); f.Title != override.Title || n != 2 {
		t.Fatal(f, n)
	}
	s.selected(tail, "2027-01-01", ErrNotFound)
	s.matches("2026-12-30", "2027-01-04", nil, 2)
	s.matches("2026-02-01", "2026-02-02", nil, 1)
	if err = s.db.QueryRow("SELECT count(*) FROM calendar_occurrence_map WHERE old_event_id=? AND new_event_id=?", r.ID, tail.ID).Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	m.command = s.header("series", tail)
	m.Scope, m.OccurrenceID = "series", ""
	m.StartDate, m.EndDate = "2026-12-31", "2027-01-01"
	tail = s.write("events/update", m, nil)
	if f, n := s.selected(tail, "2027-01-01", nil); f.Title != override.Title || n != 2 {
		t.Fatal(f, n)
	}
	s.selected(tail, "2027-01-02", ErrNotFound)
	m.command = s.header("too-short", tail)
	m.Rule.Count = 2
	s.write("events/update", m, ErrInvalid)
	s.detail(tail)
	tail = s.write("events/delete", deleteEvent{command: s.header("cut", tail), Scope: "following", OccurrenceID: "2027-01-01"}, nil)
	if e := s.detail(tail); e.Rule.Count != 1 {
		t.Fatal(e)
	}
	s.matches("2026-02-01", "2026-02-02", nil, 0)
}

func TestFollowingFirstAndUntil(t *testing.T) {
	s := newSeriesFixture(t)
	r := s.create(Timing{AllDay: true, StartDate: "2024-02-29", EndDate: "2024-03-01", Rule: Rule{Frequency: "yearly"}})
	e := s.detail(r)
	first := e.EventFields
	first.Title, first.Rule = "首项例外", Rule{Frequency: "none"}
	r = s.write("events/update", saveEvent{command: s.header("override", r), EventFields: first, Scope: "one", OccurrenceID: e.StartDate}, nil)
	e.Title = "首项起修改"
	r = s.write("events/update", saveEvent{command: s.header("first", r), EventFields: e.EventFields, Scope: "following", OccurrenceID: e.StartDate}, nil)
	if e2 := s.detail(r); e2.UID != e.UID || e2.Title != e.Title {
		t.Fatal(e2)
	}
	if f, n := s.selected(r, e.StartDate, nil); f.Title != e.Title || n != 1 {
		t.Fatal(f, n)
	}
	r = s.write("events/delete", deleteEvent{command: s.header("cut", r), Scope: "following", OccurrenceID: "2032-02-29"}, nil)
	if e2 := s.detail(r); e2.Rule.Until != "2032-02-28" {
		t.Fatal(e2)
	}
	s.selected(r, "2032-02-29", ErrNotFound)
	s.selected(r, "2028-02-29", nil)
	s.write("events/delete", deleteEvent{command: s.header("all", r), Scope: "following", OccurrenceID: e.StartDate}, nil)
	s.matches("2028-02-29", "2028-03-01", nil, 0)
}

func TestLongSeriesIndexAndRemap(t *testing.T) {
	s := newSeriesFixture(t)
	r := s.create(Timing{AllDay: true, StartDate: "1900-01-01", EndDate: "1900-01-02", Rule: Rule{Frequency: "daily", Interval: 2}})
	s.selected(r, "1900-01-02", ErrNotFound)
	_, n := s.selected(r, "9998-12-31", nil)
	if n <= 65536 {
		t.Fatal(n)
	}
	r = s.write("events/delete", deleteEvent{command: s.header("cancel", r), Scope: "one", OccurrenceID: "9998-12-31"}, nil)
	m := saveEvent{command: s.header("shift", r), Scope: "series", EventFields: s.detail(r).EventFields}
	m.StartDate, m.EndDate = "1900-01-02", "1900-01-03"
	s.write("events/update", m, ErrInvalid)
	s.detail(r)
	m.Rule.Interval = 1
	r = s.write("events/update", m, nil)
	s.selected(r, "9998-12-31", nil)
}

func TestRejectReusedSplitMapping(t *testing.T) {
	s := newSeriesFixture(t)
	r := s.create(Timing{AllDay: true, StartDate: "2025-01-01", EndDate: "2025-01-02", Rule: Rule{Frequency: "daily", Count: 4}})
	original := s.detail(r)
	cancel := deleteEvent{command: s.header("cancel", r), Scope: "one", OccurrenceID: "2025-01-04"}
	r = s.write("events/delete", cancel, nil)
	split := saveEvent{command: s.header("split", r), Scope: "following", OccurrenceID: "2025-01-02", EventFields: original.EventFields}
	split.StartDate, split.EndDate, split.Rule.Count = "2025-01-02", "2025-01-03", 3
	tail := s.write("events/update", split, nil)
	r.Version++
	r = s.write("events/update", saveEvent{command: s.header("extend", r), Scope: "series", EventFields: original.EventFields}, nil)
	cancel.command = s.header("cancel-again", r)
	r = s.write("events/delete", cancel, nil)
	split.command = s.header("split-again", r)
	s.write("events/update", split, ErrInvalid)
	s.selected(tail, "2025-01-04", ErrNotFound)
	s.selected(r, "2025-01-04", ErrNotFound)
}

func TestLegacyEventFingerprintInput(t *testing.T) {
	type oldSave struct {
		command
		EventFields
		Scope string `json:"scope"`
	}
	type oldDelete struct {
		command
		Scope string `json:"scope"`
	}
	h := command{Instance: "old", RequestID: "legacy", ID: "1", Version: 1}
	for op, legacy := range map[string]any{
		"events/update": oldSave{command: h, EventFields: EventFields{Title: "旧系列", CalendarID: "1", Timing: Timing{StartDate: "2026-01-01", EndDate: "2026-01-02", AllDay: true}}, Scope: "series"},
		"events/delete": oldDelete{command: h, Scope: "one"},
	} {
		before, err := json.Marshal(legacy)
		if err != nil {
			t.Fatal(err)
		}
		cmd, err := parseCommand(t.Context(), true, op, before)
		if err != nil {
			t.Fatal(err)
		}
		after, err := json.Marshal(cmd)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("%s: %s => %s, %v", op, before, after, err)
		}
	}
}
