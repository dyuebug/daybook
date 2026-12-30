// Package linkschema 供启动迁移与只读备份工具共用。旧库允许整组缺失。
package linkschema

import (
	"database/sql"
	_ "embed"
	"errors"
	"strings"
)

//go:embed 001_links.sql
var schema string

type reader interface{ QueryRow(string, ...any) *sql.Row }

func Check(db reader) (bool, error) {
	var v sql.NullString
	var n int
	if err := db.QueryRow(`SELECT (SELECT value FROM prefs WHERE key='links.schema'),
 (SELECT count(*) FROM sqlite_schema WHERE name IN ('link_items','link_edges','link_history','link_receipts','link_catalog','link_reverse','link_tag_names'))`).Scan(&v, &n); err != nil {
		return false, err
	}
	if !v.Valid && n == 0 {
		return false, nil
	}
	invalid := errors.New("不支持或不完整的跨模块关联数据库结构")
	names := []string{"link_items", "link_tag_names", "link_catalog", "link_edges", "link_reverse", "link_history", "link_receipts"}
	if v.String != "1" || n != len(names) {
		return false, invalid
	}
	defs := strings.Split(schema, ";")
	for i, name := range names {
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
	if ok || err != nil {
		return err
	}
	if _, err = tx.Exec(schema); err != nil {
		return err
	}
	_, err = Check(tx)
	return err
}
