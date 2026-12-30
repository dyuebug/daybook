// Package agentschema 由应用和只读备份检查共用，旧库尚未启用时不改变摘要。
package agentschema

import (
	"database/sql"
	_ "embed"
	"errors"
	"strings"
)

//go:embed 001_agent.sql
var schema string

type reader interface{ QueryRow(string, ...any) *sql.Row }

func Check(db reader) (bool, error) {
	var version string
	var count int
	if err := db.QueryRow(`SELECT coalesce((SELECT value FROM prefs WHERE key='agent.schema'),''),
 (SELECT count(*) FROM sqlite_schema WHERE name IN ('assistant_plans','assistant_history','assistant_actions'))`).Scan(&version, &count); err != nil {
		return false, err
	}
	if version == "" && count == 0 {
		return false, nil
	}
	invalid := errors.New("不支持或不完整的智能中枢数据库结构")
	if version != "1" || count != 3 {
		return false, invalid
	}
	for i, name := range []string{"assistant_plans", "assistant_history", "assistant_actions"} {
		var ddl string
		if db.QueryRow("SELECT sql FROM sqlite_schema WHERE name=?", name).Scan(&ddl) != nil ||
			strings.Join(strings.Fields(ddl), " ") != strings.Join(strings.Fields(strings.Split(schema, ";")[i]), " ") {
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
