package storage

import (
	"database/sql"
	"path/filepath"
	"testing"

	"daybook/internal/agentschema"
)

func TestAgentUpgradeLegacyAndSchemaGuard(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// 仅在临时副本中还原尚未发布智能中枢的库。
	taskSQL(t, db, `DROP TABLE assistant_actions; DROP TABLE assistant_plans; DELETE FROM prefs WHERE key='agent.schema';
 INSERT INTO prefs VALUES('assistant','{"agent":"学习"}');`)
	if ok, err := agentschema.Check(db); ok || err != nil {
		t.Fatal(ok, err)
	}
	db.Close()
	for range 2 {
		db, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if Pref(db, "agent.schema") != "1" || Pref(db, "assistant") != `{"agent":"学习"}` {
			t.Fatal("旧助手状态或版本丢失")
		}
		db.Close()
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, sqlText := range []string{
		"UPDATE prefs SET value='2' WHERE key='agent.schema'",
		"UPDATE prefs SET value='1' WHERE key='agent.schema'; DROP INDEX assistant_history",
	} {
		taskSQL(t, raw, sqlText)
		if ok, err := agentschema.Check(raw); ok || err == nil {
			t.Fatal("备份校验接受异常库")
		}
		if d, err := Open(path); err == nil {
			d.Close()
			t.Fatal("启动接受异常库")
		}
	}
}
