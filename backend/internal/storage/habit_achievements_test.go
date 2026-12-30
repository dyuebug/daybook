package storage

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskV9AwardsMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v8.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	taskSQL(t, db, schema+recordNotes+recordCountdowns+recordTasks+taskRequests+taskBatches+taskRepeat+taskAlerts+taskFocus+taskHabits+taskHabitHealth+`
		CREATE TABLE task_migrations(version INTEGER PRIMARY KEY,applied_at INTEGER NOT NULL);
		INSERT INTO task_migrations VALUES(1,1),(2,2),(3,3),(4,4),(5,5),(6,6),(7,7),(8,8);
		INSERT INTO records VALUES(91,'habit','阅读','2024-02-29','','说明','',0,0,0,0,0,42);
		INSERT INTO habit_entries(record_id,date,amount,note) VALUES(91,'2024-02-29',1000,'原备注');
		CREATE TEMP TRIGGER block_v9 BEFORE INSERT ON task_migrations WHEN NEW.version=9
		BEGIN SELECT RAISE(ABORT,'interrupt v9'); END;`)
	if err := initRecordMetadata(db); err == nil || !strings.Contains(err.Error(), "interrupt v9") {
		t.Fatal(err)
	}
	taskCount(t, db, "SELECT count(*) FROM task_migrations", 8)
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name IN ('habit_achievements','habit_pending_reads')", 0)
	taskCount(t, db, "SELECT count(*) FROM prefs WHERE key='tasks.awards.snapshot'", 0)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		upgraded, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { upgraded.Close() })
		taskCount(t, upgraded, "SELECT count(*) FROM task_migrations", 11)
		taskCount(t, upgraded, "SELECT count(*) FROM habit_entries WHERE record_id=91 AND note='原备注' AND amount=1000", 1)
		taskCount(t, upgraded, "SELECT count(*) FROM prefs WHERE key='tasks.awards.snapshot' AND value='legacy'", 1)
		const insert = "INSERT INTO habit_achievements(record_id,code,rule_version,name,condition,earned_date,created_at) VALUES(?, ?,1,'名称','条件','2024-02-29',1)"
		for _, k := range []struct {
			id   any
			code string
		}{{nil, "full_day"}, {91, "first"}} {
			if i == 0 {
				if _, err := upgraded.Exec(insert, k.id, k.code); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := upgraded.Exec(insert, k.id, k.code); err == nil {
				t.Fatal("重复勋章", k)
			}
		}
		taskCount(t, upgraded, "SELECT count(*) FROM habit_achievements", 2)
		taskCount(t, upgraded, "SELECT count(*) FROM pragma_foreign_key_check", 0)
		taskCount(t, upgraded, "SELECT count(*) FROM pragma_integrity_check WHERE integrity_check!='ok'", 0)
		if err := upgraded.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
