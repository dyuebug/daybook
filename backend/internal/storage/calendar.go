package storage

import (
	"database/sql"
	_ "embed"
	"fmt"

	"daybook/internal/calendarschema"
)

//go:embed migrations/001_calendar.sql
var calendarBase string

//go:embed migrations/002_calendar_recurrence.sql
var calendarRecurrence string

//go:embed migrations/003_calendar_focus.sql
var calendarFocus string

//go:embed migrations/004_calendar_relations.sql
var calendarRelations string

//go:embed migrations/005_calendar_reminders.sql
var calendarReminders string

// 日历脚本、默认数据和版本记录共用一个事务，独立于任务及知识库的版本链。
func initCalendar(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	version, err := calendarschema.Version(tx)
	if err != nil {
		return err
	}
	scripts := [...]string{calendarBase, calendarRecurrence, calendarFocus, calendarRelations, calendarReminders}
	for i := version; i < len(scripts); i++ {
		if _, err = tx.Exec(scripts[i]); err != nil {
			return fmt.Errorf("日历数据库升级到版本 %d 失败: %w", i+1, err)
		}
		if _, err = tx.Exec("INSERT INTO calendar_migrations(version,applied_at) VALUES(?,unixepoch())", i+1); err != nil {
			return fmt.Errorf("登记日历数据库版本失败: %w", err)
		}
	}
	if err = calendarschema.Validate(tx); err != nil {
		return err
	}
	return tx.Commit()
}
