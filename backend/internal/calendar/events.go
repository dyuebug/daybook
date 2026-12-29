package calendar

import (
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

// 系列只允许明确的整组操作，不能把实例编辑悄悄扩大到整组。
func checkTarget(tx *sql.Tx, c command, scope string) error {
	var version int64
	var frequency string
	err := tx.QueryRow(`SELECT e.version,json_extract(e.rule,'$.frequency') FROM calendar_events e
 JOIN calendars c ON c.id=e.calendar_id WHERE e.id=? AND e.deleted_at IS NULL AND c.archived_at IS NULL`, c.ID).Scan(&version, &frequency)
	if err == sql.ErrNoRows {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if version != c.Version {
		return ErrVersion
	}
	if (frequency != "none" && scope != "series") || (frequency == "none" && scope != "" && scope != "one") {
		return invalid("重复日程仅支持明确的整组操作，单次日程仅支持本次")
	}
	return nil
}

type saveEvent struct {
	command
	EventFields
	Scope string `json:"scope"`
}

func (e *saveEvent) apply(tx *sql.Tx, op string, now int64) (string, error) {
	if op == "events/update" {
		if err := checkTarget(tx, e.command, e.Scope); err != nil {
			return "", err
		}
	} else if e.Scope != "" {
		return "", ErrInvalid
	}
	if err := activeCalendar(tx, e.CalendarID); err != nil {
		return "", err
	}
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" || !textOK(e.Title, 240) || !textOK(e.Location, 500) || !descriptionOK(e.Description) || e.Color != "" && !colorCode.MatchString(e.Color) {
		return "", invalid("请检查标题、地点、描述和颜色")
	}
	if err := e.Timing.Validate(); err != nil {
		return "", invalid(err.Error())
	}
	rule, err := json.Marshal(e.Rule)
	if err != nil {
		return "", err
	}
	args := []any{e.CalendarID, e.Title, e.Description, e.Location, e.Color, e.Busy, e.AllDay, e.StartDate, e.EndDate, e.StartTime, e.EndTime, e.Timezone, e.StartOffset, e.EndOffset, e.StartAt, e.EndAt, string(rule), now}
	if op == "events/create" {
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
	Scope string `json:"scope"`
}

func (e *deleteEvent) apply(tx *sql.Tx, _ string, now int64) (string, error) {
	if err := checkTarget(tx, e.command, e.Scope); err != nil {
		return "", err
	}
	return e.ID, updated(tx.Exec(`UPDATE calendar_events SET deleted_at=?,updated_at=?,version=version+1
 WHERE id=? AND version=? AND deleted_at IS NULL`, now, now, e.ID, e.Version))
}
