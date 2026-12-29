package calendar

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"strings"
)

type EventFields struct {
	Timing
	CalendarID  string `json:"calendarId"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Location    string `json:"location"`
	Color       string `json:"color"`
	Busy        bool   `json:"busy"`
}
type Event struct {
	EventFields
	ID        string `json:"id"`
	UID       string `json:"uid"`
	Version   int64  `json:"version"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

func Detail(tx *sql.Tx, id string) (Event, error) {
	var e Event
	if !ValidID(id) {
		return e, ErrInvalid
	}
	var rule string
	err := tx.QueryRow(`SELECT e.id,e.uid,e.calendar_id,e.title,e.description,e.location,e.color,e.busy,
 e.all_day,e.start_date,e.end_date,e.start_time,e.end_time,e.tzid,e.start_offset,e.end_offset,e.start_at,e.end_at,
 e.rule,e.version,e.created_at,e.updated_at
 FROM calendar_events e JOIN calendars c ON c.id=e.calendar_id
 WHERE e.id=? AND e.deleted_at IS NULL AND c.archived_at IS NULL`, id).Scan(
		&e.ID, &e.UID, &e.CalendarID, &e.Title, &e.Description, &e.Location, &e.Color, &e.Busy,
		&e.AllDay, &e.StartDate, &e.EndDate, &e.StartTime, &e.EndTime, &e.Timezone, &e.StartOffset, &e.EndOffset, &e.StartAt, &e.EndAt,
		&rule, &e.Version, &e.CreatedAt, &e.UpdatedAt)
	if err == sql.ErrNoRows {
		return e, ErrNotFound
	}
	if err != nil {
		return e, err
	}
	err = json.Unmarshal([]byte(rule), &e.Rule)
	return e, err
}

// 对旧客户端保留无实例键的整组操作。单次和后段必须明确定位原键。
func target(ctx context.Context, tx *sql.Tx, c command, scope, key string) (Event, int, error) {
	event, err := Detail(tx, c.ID)
	if err != nil {
		return event, 0, err
	}
	if event.Version != c.Version {
		return event, 0, ErrVersion
	}
	if event.Rule.Frequency == "none" {
		if scope != "" && scope != "one" || key != "" && key != "single" {
			return event, 0, ErrInvalid
		}
		return event, 1, nil
	}
	if scope == "series" && key == "" {
		return event, 1, nil
	}
	if key == "" || scope != "series" && scope != "following" && scope != "one" {
		return event, 0, invalid("请选择重复日程实例和修改范围")
	}
	_, n, err := Selected(ctx, tx, event, key)
	return event, n, err
}

type saveEvent struct {
	command
	EventFields
	Scope        string `json:"scope"`
	OccurrenceID string `json:"occurrenceId,omitempty"`
	ctx          context.Context
}

func (e *EventFields) Validate(tx *sql.Tx) error {
	if err := activeCalendar(tx, e.CalendarID); err != nil {
		return err
	}
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" || !textOK(e.Title, 240) || !textOK(e.Location, 500) || !descriptionOK(e.Description) || e.Color != "" && !colorCode.MatchString(e.Color) {
		return invalid("请检查标题、地点、描述和颜色")
	}
	if err := e.Timing.Validate(); err != nil {
		return invalid(err.Error())
	}
	return nil
}

func (e *saveEvent) apply(tx *sql.Tx, op string, now int64) (string, error) {
	var old Event
	var ordinal int
	if op == "events/update" {
		var err error
		old, ordinal, err = target(e.ctx, tx, e.command, e.Scope, e.OccurrenceID)
		if err != nil {
			return "", err
		}
	} else if e.Scope != "" || e.OccurrenceID != "" {
		return "", ErrInvalid
	}
	if err := e.EventFields.Validate(tx); err != nil {
		return "", err
	}
	if op == "events/create" || old.Rule.Frequency == "none" {
		if op == "events/update" && e.Rule.Frequency != "none" {
			// 单次转系列只保留首项的关联。
			if err := moveOccurrence(tx, e.ID, e.ID, remap{key: "single", next: e.StartDate}); err != nil {
				return "", err
			}
		}
		return e.save(tx, op == "events/create", now)
	}
	if e.Scope == "one" {
		if e.Rule.Frequency != "none" {
			return "", invalid("单次例外不能设置重复规则")
		}
		return old.ID, old.changeOne(tx, e.OccurrenceID, &e.EventFields, now)
	}
	return e.replaceSeries(tx, old, ordinal, now)
}

func (e *saveEvent) save(tx *sql.Tx, create bool, now int64) (string, error) {
	rule, err := json.Marshal(e.Rule)
	if err != nil {
		return "", err
	}
	args := []any{e.CalendarID, e.Title, e.Description, e.Location, e.Color, e.Busy, e.AllDay, e.StartDate, e.EndDate, e.StartTime, e.EndTime, e.Timezone, e.StartOffset, e.EndOffset, e.StartAt, e.EndAt, string(rule), now}
	if create {
		return inserted(tx.Exec(`INSERT INTO calendar_events(calendar_id,title,description,location,color,busy,all_day,
 start_date,end_date,start_time,end_time,tzid,start_offset,end_offset,start_at,end_at,rule,updated_at,created_at,uid,version)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,1)`, append(args, now, rand.Text()+"@daybook.local")...))
	}
	return e.ID, updated(tx.Exec(`UPDATE calendar_events SET calendar_id=?,title=?,description=?,location=?,color=?,busy=?,all_day=?,
 start_date=?,end_date=?,start_time=?,end_time=?,tzid=?,start_offset=?,end_offset=?,start_at=?,end_at=?,rule=?,updated_at=?,version=version+1
 WHERE id=? AND version=? AND deleted_at IS NULL`, append(args, e.ID, e.Version)...))
}

type deleteEvent struct {
	command
	Scope        string `json:"scope"`
	OccurrenceID string `json:"occurrenceId,omitempty"`
	ctx          context.Context
}

func (e *deleteEvent) apply(tx *sql.Tx, _ string, now int64) (string, error) {
	old, n, err := target(e.ctx, tx, e.command, e.Scope, e.OccurrenceID)
	if err != nil {
		return "", err
	}
	if old.Rule.Frequency != "none" && e.Scope == "one" {
		if _, err = tx.Exec("DELETE FROM calendar_event_relations WHERE event_id=? AND original_key=?", e.ID, e.OccurrenceID); err != nil {
			return "", err
		}
		return e.ID, old.changeOne(tx, e.OccurrenceID, nil, now)
	}
	if e.Scope == "following" && n > 1 {
		if err = old.truncate(tx, e.OccurrenceID, n, now); err != nil {
			return "", err
		}
		if _, err = tx.Exec("DELETE FROM calendar_event_exceptions WHERE event_id=? AND original_key>=?", e.ID, e.OccurrenceID); err != nil {
			return "", err
		}
		if _, err = tx.Exec("DELETE FROM calendar_event_relations WHERE event_id=? AND original_key>=?", e.ID, e.OccurrenceID); err != nil {
			return "", err
		}
		_, err = tx.Exec("DELETE FROM calendar_occurrence_map WHERE new_event_id=? AND new_key>=?", e.ID, e.OccurrenceID)
		return e.ID, err
	}
	return e.ID, updated(tx.Exec(`UPDATE calendar_events SET deleted_at=?,updated_at=?,version=version+1
 WHERE id=? AND version=? AND deleted_at IS NULL`, now, now, e.ID, e.Version))
}
