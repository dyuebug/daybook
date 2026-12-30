// Package notificationschema 共用启动升级与备份只读校验，不改动原投递表。
package notificationschema

import (
	"database/sql"
	_ "embed"
	"errors"
	"strings"
)

//go:embed 001_notifications.sql
var schema string

type reader interface{ QueryRow(string, ...any) *sql.Row }

func Check(db reader) (bool, error) {
	var version sql.NullString
	var count int
	if err := db.QueryRow(`SELECT (SELECT value FROM prefs WHERE key='notifications.schema'),
 (SELECT count(*) FROM sqlite_schema WHERE name IN ('notification_marks','automation_rules','automation_runs','automation_history'))`).Scan(&version, &count); err != nil {
		return false, err
	}
	if !version.Valid && count == 0 {
		return false, nil
	}
	invalid := errors.New("不支持或不完整的通知中心数据库结构")
	if version.String != "1" || count != 4 {
		return false, invalid
	}
	defs := strings.Split(schema, ";")
	for i, name := range []string{"notification_marks", "automation_rules", "automation_runs", "automation_history"} {
		var ddl string
		if err := db.QueryRow("SELECT sql FROM sqlite_schema WHERE name=?", name).Scan(&ddl); err != nil {
			return false, err
		}
		if strings.Join(strings.Fields(ddl), " ") != strings.Join(strings.Fields(defs[i]), " ") {
			return false, invalid
		}
	}
	return true, nil
}

func Init(tx *sql.Tx) error {
	ok, err := Check(tx)
	if err != nil || ok {
		return err
	}
	if _, err = tx.Exec(schema); err != nil {
		return err
	}
	_, err = Check(tx)
	return err
}
