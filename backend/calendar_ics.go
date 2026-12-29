package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/ical"
)

func (a *App) calendarICS(w http.ResponseWriter, r *http.Request, path string) {
	if !a.local {
		calendarReply(w, nil, calendar.ErrForbidden)
		return
	}
	if r.Method != http.MethodPost || r.URL.RawQuery != "" {
		calendarReply(w, nil, calendar.ErrInvalid)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	decode := func(v any) bool {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 3<<20))
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if err != nil || !utf8.Valid(raw) || d.Decode(v) != nil || d.Decode(&struct{}{}) != io.EOF {
			calendarReply(w, nil, calendar.ErrInvalid)
			return false
		}
		return true
	}
	switch path {
	case "ics/preview", "ics/confirm":
		var c calendar.ImportCommand
		if !decode(&c) {
			return
		}
		groups, err := ical.Parse(c.Content)
		if err != nil {
			calendarReply(w, nil, err)
			return
		}
		result, err := calendar.Import(ctx, a.db, a.local, path == "ics/confirm", c, groups)
		calendarReply(w, result, err)
	case "ics/export":
		var c struct {
			Instance    string   `json:"instance"`
			CalendarIDs []string `json:"calendarIds"`
			Location    bool     `json:"location"`
			Description bool     `json:"description"`
		}
		if !decode(&c) {
			return
		}
		data, err := ical.Encode(c.Location, c.Description, func(emit func(calendar.ExchangeGroup) error) error {
			return calendar.Export(ctx, a.db, a.local, c.Instance, c.CalendarIDs, emit)
		})
		if err != nil {
			calendarReply(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=daybook.ics")
		w.Write(data)
	default:
		calendarReply(w, nil, calendar.ErrNotFound)
	}
}
