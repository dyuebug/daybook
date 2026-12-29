package calendar

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"time"
)

type conflict struct {
	ID           string `json:"id"`
	OccurrenceID string `json:"occurrenceId"`
	Title        string `json:"title"`
	Start        string `json:"start"`
	End          string `json:"end"`
}

type previewResult struct {
	ReminderTimes []string `json:"reminderTimes,omitempty"`
	visible       map[string]bool
	Instance      string     `json:"instance"`
	Conflicts     []conflict `json:"conflicts"`
	CheckedUntil  string     `json:"checkedUntil"`
	Limited       bool       `json:"limited"`
	Scope         string     `json:"scope"`
	Split         bool       `json:"split"`
	Preserved     int        `json:"preservedExceptions"`
	Zone          string     `json:"zone"`
}

// Preview 只读取原生日程，不预占请求号。正式提交仍由 Write 重新校验。
func Preview(ctx context.Context, db *sql.DB, local bool, raw []byte) (previewResult, error) {
	out := previewResult{Conflicts: []conflict{}}
	var input struct {
		Operation          string          `json:"operation"`
		Command            json.RawMessage `json:"command"`
		VisibleCalendarIDs []string        `json:"visibleCalendarIds"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(&struct{}{}) != io.EOF ||
		input.Operation != "events/create" && input.Operation != "events/update" {
		return out, ErrInvalid
	}
	m, err := parseCommand(ctx, local, input.Operation, input.Command)
	if err != nil {
		return out, err
	}
	e := m.(*saveEvent)
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if out.Instance, err = Instance(tx, e.Instance); err != nil {
		return out, err
	}
	if err = e.EventFields.Validate(tx); err != nil {
		return out, err
	}
	proposed := Candidate{Timing: e.Timing, Title: e.Title, Busy: e.Busy, ID: e.ID, CalendarID: e.CalendarID}
	out.Scope = e.Scope
	if e.ID == "" {
		if e.Scope != "" || e.OccurrenceID != "" {
			return out, ErrInvalid
		}
	} else {
		old, n, err := target(ctx, tx, e.command, e.Scope, e.OccurrenceID)
		if err != nil {
			return out, err
		}
		if old.Rule.Frequency != "none" {
			if e.Scope == "one" {
				if e.Rule.Frequency != "none" {
					return out, invalid("单次例外不能设置重复规则")
				}
			} else {
				keys, err := e.planSeries(tx, old, n)
				if err != nil {
					return out, err
				}
				out.Split = e.Scope == "following" && n > 1
				proposed.suppressed = map[string]bool{}
				for _, k := range keys {
					if k.exception {
						out.Preserved++
						proposed.suppressed[k.next] = true
					}
				}
			}
		}
	}
	prefs, err := GetPreferences(tx)
	if err != nil {
		return out, err
	}
	w, err := previewWindow(e.Timing, prefs.Timezone)
	if err != nil {
		return out, ErrInvalid
	}
	until, _ := civilDay(w.Until, true)
	out.CheckedUntil = until.AddDate(0, 0, -1).Format(time.DateOnly)
	out.Zone = w.Zone
	if input.VisibleCalendarIDs != nil {
		out.visible = make(map[string]bool, len(input.VisibleCalendarIDs))
		for _, id := range input.VisibleCalendarIDs {
			if !ValidID(id) {
				return out, ErrInvalid
			}
			out.visible[id] = true
		}
	}
	if e.ID != "" {
		rules, err := ActiveReminders(tx, e.ID)
		if err != nil {
			return out, err
		}
		if len(rules) > 0 {
			if !local {
				return out, ErrForbidden
			}
			// 只展示本次提案的首个有效实例，既有例外不按新母项的时间推算。
			matches, err := proposed.Occurrences(ctx, w, 10000)
			if err != nil {
				return out, err
			}
			if len(matches) > 0 {
				for _, rule := range rules {
					at, err := rule.Fire(matches[0].Timing, prefs.Timezone)
					if err != nil {
						return out, err
					}
					out.ReminderTimes = append(out.ReminderTimes, at.Format("2006-01-02 15:04 -07:00"))
				}
			}
		}
	}
	if !e.Busy {
		return out, nil
	}
	events, err := Candidates(ctx, tx, w, nil)
	if err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	err = out.check(ctx, w, e, proposed, events)
	return out, err
}

func previewWindow(t Timing, zone string) (Window, error) {
	start := t.StartDate
	if !t.AllDay {
		loc, err := Zone(zone)
		if err != nil {
			return Window{}, err
		}
		start = time.Unix(*t.StartAt, 0).In(loc).Format(time.DateOnly)
	}
	start = max("1900-01-01", min("9998-12-31", start))
	day, _ := civilDay(start, false)
	until := day.AddDate(0, 0, 42)
	last, _ := civilDay(lastBoundary, true)
	if until.After(last) {
		until = last
	}
	return NewWindow(start, until.Format(time.DateOnly), zone)
}

type interval struct{ start, end int64 }

func (w Window) span(t Timing) interval {
	if !t.AllDay {
		return interval{*t.StartAt, *t.EndAt}
	}
	a, _ := civilDay(t.StartDate, false)
	b, _ := civilDay(t.EndDate, true)
	return interval{midnight(a, w.Location), midnight(b, w.Location)}
}

func (out *previewResult) check(ctx context.Context, w Window, e *saveEvent, proposed Candidate, events []Candidate) error {
	raw, err := e.Timing.Occurrences(ctx, w, 10000)
	if err != nil {
		return err
	}
	rule := e.Rule
	out.Limited = rule.Frequency != "none" && (rule.Count > len(raw) || rule.Count == 0 && (rule.Until == "" || rule.Until >= w.Until))
	var spans []interval
	for _, o := range raw {
		if proposed.suppressed[o.Key] {
			continue
		}
		span := w.span(o.Timing)
		if span.end > w.End {
			out.Limited = true
		}
		if span.start >= span.end {
			continue
		}
		out.compare(w, spans, proposed, o)
		spans = append(spans, span)
	}
	limit := 10000
	for _, candidate := range events {
		if len(spans) == 0 {
			break
		}
		matches, err := candidate.Occurrences(ctx, w, limit)
		if err != nil {
			return err
		}
		limit -= len(matches)
		for _, o := range matches {
			if candidate.ID == e.ID && e.replaced(o) {
				continue
			}
			out.compare(w, spans, candidate, o)
		}
	}
	return ctx.Err()
}

// 保留的单次改期仍占用实际时段。修改一项时也要检查同系列的其他项。
func (e *saveEvent) replaced(o Occurrence) bool {
	if e.Scope == "one" {
		return o.Key == "single" || o.Key == e.OccurrenceID
	}
	if e.Scope == "following" {
		if o.Key < e.OccurrenceID {
			return false
		}
		if o.Key == e.OccurrenceID {
			return true
		}
	}
	return o.Override == nil
}

func (out *previewResult) compare(w Window, spans []interval, c Candidate, o Occurrence) {
	if o.Override != nil {
		c.Title, c.Busy, c.CalendarID = o.Override.Title, o.Override.Busy, o.Override.CalendarID
	}
	if !c.Busy {
		return
	}
	actual := w.span(o.Timing)
	if actual.end <= actual.start {
		return
	}
	for _, p := range spans {
		if actual.end <= p.start || actual.start >= p.end {
			continue
		}
		if len(out.Conflicts) >= 20 {
			out.Limited = true
			return
		}
		start, end := o.StartDate, o.EndDate
		if !o.AllDay {
			start = time.Unix(actual.start, 0).In(w.Location).Format(wallLayout)
			end = time.Unix(actual.end, 0).In(w.Location).Format(wallLayout)
		}
		// 隐藏日历仍计入忙闲。按实例的实际日历隐藏标题。
		if out.visible != nil && !out.visible[c.CalendarID] {
			c.Title = "隐藏日历中的忙碌时段"
		}
		out.Conflicts = append(out.Conflicts, conflict{c.ID, o.Key, c.Title, start, end})
		return
	}
}
