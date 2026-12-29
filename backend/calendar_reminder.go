package backend

import (
	"context"
	"database/sql"
	"net/url"

	"daybook/backend/internal/calendar"
)

func calendarReminders(ctx context.Context, tx *sql.Tx, q url.Values, instance string, local bool) (any, error) {
	id, key := q.Get("id"), q.Get("occurrenceId")
	if key == "" {
		return nil, calendar.ErrInvalid
	}
	e, err := calendar.Detail(tx, id)
	if err != nil {
		return nil, err
	}
	actual, _, err := calendar.Selected(ctx, tx, e, key)
	if err != nil {
		return nil, err
	}
	enabled, err := calendar.HasReminders(tx, id)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"instance": instance, "version": e.Version, "hasReminders": enabled}
	if !local {
		return result, nil
	}
	zone := actual.Timezone
	if actual.AllDay {
		p, err := calendar.GetPreferences(tx)
		if err != nil {
			return nil, err
		}
		zone = p.Timezone
	}
	result["title"], result["series"], result["allDay"], result["timezone"] = actual.Title, e.Rule.Frequency != "none", actual.AllDay, zone
	active, err := calendar.ActiveReminders(tx, id)
	if err != nil {
		return nil, err
	}
	rules := []calendar.ReminderRule{}
	times := []string{}
	for _, r := range active {
		at, err := r.Fire(actual.Timing, zone)
		if err != nil {
			return nil, err
		}
		rules = append(rules, r.ReminderRule)
		times = append(times, at.Format("2006-01-02 15:04 -07:00"))
	}
	result["rules"], result["times"] = rules, times
	rows, err := tx.QueryContext(ctx, "SELECT kind FROM channels ORDER BY kind")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	channels := []string{}
	for rows.Next() {
		var kind string
		if err = rows.Scan(&kind); err != nil {
			return nil, err
		}
		channels = append(channels, kind)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	result["channels"] = channels
	rows, err = tx.QueryContext(ctx, `SELECT channel,fire_at,state,attempts FROM calendar_deliveries
 WHERE event_id=? AND original_key=? ORDER BY fire_at DESC LIMIT 16`, id, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type delivery struct {
		Channel  string `json:"channel"`
		FireAt   int64  `json:"fireAt"`
		State    string `json:"state"`
		Attempts int    `json:"attempts"`
	}
	history := []delivery{}
	for rows.Next() {
		var d delivery
		if err = rows.Scan(&d.Channel, &d.FireAt, &d.State, &d.Attempts); err != nil {
			return nil, err
		}
		history = append(history, d)
	}
	result["history"] = history
	return result, rows.Err()
}
