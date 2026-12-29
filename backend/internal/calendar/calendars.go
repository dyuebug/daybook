package calendar

import (
	"database/sql"
	"strings"
	"time"
)

type CalendarFields struct {
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
	SortOrder   int    `json:"sortOrder"`
}
type Calendar struct {
	CalendarFields
	ID         string `json:"id"`
	Version    int64  `json:"version"`
	Archived   bool   `json:"archived"`
	EventCount int64  `json:"eventCount"`
}
type PreferenceFields struct {
	DefaultCalendarID string `json:"defaultCalendarId"`
	Timezone          string `json:"timezone"`
	WorkWeek          int    `json:"workWeek"`
	WorkStart         string `json:"workStart"`
	WorkEnd           string `json:"workEnd"`
	DefaultMinutes    int    `json:"defaultMinutes"`
}
type Preferences struct {
	PreferenceFields
	Version int64 `json:"version"`
}

func GetPreferences(tx *sql.Tx) (Preferences, error) {
	var p Preferences
	err := tx.QueryRow(`SELECT default_calendar_id,timezone,work_week,work_start,work_end,default_minutes,version
 FROM calendar_preferences WHERE id=1`).Scan(&p.DefaultCalendarID, &p.Timezone, &p.WorkWeek, &p.WorkStart, &p.WorkEnd, &p.DefaultMinutes, &p.Version)
	return p, err
}

func List(tx *sql.Tx, local, includeArchived bool) ([]Calendar, error) {
	if includeArchived && !local {
		return nil, ErrForbidden
	}
	rows, err := tx.Query(`SELECT c.id,c.name,c.color,c.description,c.sort_order,c.version,c.archived_at IS NOT NULL,
 (SELECT count(*) FROM calendar_events e WHERE e.calendar_id=c.id AND e.deleted_at IS NULL)
 FROM calendars c WHERE ? OR c.archived_at IS NULL ORDER BY c.archived_at IS NOT NULL,c.sort_order,c.id`, includeArchived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Calendar{}
	for rows.Next() {
		var c Calendar
		if err = rows.Scan(&c.ID, &c.Name, &c.Color, &c.Description, &c.SortOrder, &c.Version, &c.Archived, &c.EventCount); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

func activeCalendar(tx *sql.Tx, id string) error {
	if !ValidID(id) {
		return invalid("日历编号无效")
	}
	var ok bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM calendars WHERE id=? AND archived_at IS NULL)", id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

type saveCalendar struct {
	command
	CalendarFields
}

func (c *saveCalendar) apply(tx *sql.Tx, op string, now int64) (string, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || !textOK(c.Name, 80) || !colorCode.MatchString(c.Color) || !descriptionOK(c.Description) || c.SortOrder < 0 || c.SortOrder > 1000000 {
		return "", invalid("请检查名称、颜色、说明和排序")
	}
	if op == "calendars/create" {
		return inserted(tx.Exec(`INSERT INTO calendars(name,color,description,sort_order,version,created_at,updated_at)
 VALUES(?,?,?,?,1,?,?)`, c.Name, c.Color, c.Description, c.SortOrder, now, now))
	}
	if err := activeCalendar(tx, c.ID); err != nil {
		return "", err
	}
	return c.ID, updated(tx.Exec(`UPDATE calendars SET name=?,color=?,description=?,sort_order=?,version=version+1,updated_at=?
 WHERE id=? AND version=? AND archived_at IS NULL`, c.Name, c.Color, c.Description, c.SortOrder, now, c.ID, c.Version))
}

type archiveCalendar struct {
	command
	EventCount *int64 `json:"eventCount"`
}

func (c *archiveCalendar) apply(tx *sql.Tx, _ string, now int64) (string, error) {
	if c.EventCount == nil || *c.EventCount < 0 {
		return "", invalid("请先核对受影响日程数量")
	}
	if err := activeCalendar(tx, c.ID); err != nil {
		return "", err
	}
	p, err := GetPreferences(tx)
	if err != nil {
		return "", err
	}
	if p.DefaultCalendarID == c.ID {
		return "", ErrDefault
	}
	return c.ID, updated(tx.Exec(`UPDATE calendars SET archived_at=?,updated_at=?,version=version+1
 WHERE id=? AND version=? AND archived_at IS NULL AND
 (SELECT count(*) FROM calendar_events WHERE calendar_id=? AND deleted_at IS NULL)=?`, now, now, c.ID, c.Version, c.ID, *c.EventCount))
}

type restoreCalendar struct{ command }

func (c *restoreCalendar) apply(tx *sql.Tx, _ string, now int64) (string, error) {
	var archived bool
	err := tx.QueryRow("SELECT archived_at IS NOT NULL FROM calendars WHERE id=?", c.ID).Scan(&archived)
	if err == sql.ErrNoRows {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !archived {
		return "", ErrVersion
	}
	return c.ID, updated(tx.Exec(`UPDATE calendars SET archived_at=NULL,updated_at=?,version=version+1
 WHERE id=? AND version=? AND archived_at IS NOT NULL`, now, c.ID, c.Version))
}

func validClock(clock string) bool {
	t, err := time.Parse("15:04", clock)
	return err == nil && t.Format("15:04") == clock
}

type savePreferences struct {
	command
	PreferenceFields
}

func (p *savePreferences) apply(tx *sql.Tx, _ string, _ int64) (string, error) {
	if _, err := Zone(p.Timezone); err != nil {
		return "", invalid("显示时区无效")
	}
	if p.WorkWeek < 1 || p.WorkWeek > 127 || !validClock(p.WorkStart) || !validClock(p.WorkEnd) || p.WorkEnd <= p.WorkStart || p.DefaultMinutes < 1 || p.DefaultMinutes > 1440 {
		return "", invalid("工作日、时段或默认时长无效")
	}
	if err := activeCalendar(tx, p.DefaultCalendarID); err != nil {
		return "", err
	}
	return "1", updated(tx.Exec(`UPDATE calendar_preferences SET default_calendar_id=?,timezone=?,work_week=?,work_start=?,work_end=?,
 default_minutes=?,version=version+1 WHERE id=1 AND version=?`, p.DefaultCalendarID, p.Timezone, p.WorkWeek, p.WorkStart, p.WorkEnd, p.DefaultMinutes, p.Version))
}
