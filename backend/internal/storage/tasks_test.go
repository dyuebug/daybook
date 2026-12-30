package storage

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func taskSQL(t *testing.T, db *sql.DB, stmt string) {
	t.Helper()
	if _, err := db.Exec(stmt); err != nil {
		t.Fatal(err)
	}
}

func taskCount(t *testing.T, db *sql.DB, query string, want int) {
	t.Helper()
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil || n != want {
		t.Fatalf("%s: got %d, want %d: %v", query, n, want, err)
	}
}

func TestTaskInitialization(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "新建 # 100%.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	taskCount(t, db, "SELECT count(*) FROM task_meta", 0)
	taskCount(t, db, "SELECT count(*) FROM task_lists WHERE id=1 AND system_key='inbox'", 1)
	taskCount(t, db, "SELECT count(*) FROM task_migrations WHERE version=1", 1)
	taskCount(t, db, "SELECT count(*) FROM task_migrations WHERE version=2", 1)
	taskCount(t, db, "SELECT count(*) FROM task_migrations WHERE version=3", 1)
	taskCount(t, db, "SELECT count(*) FROM task_migrations WHERE version=10 AND applied_at>0", 1)
	taskCount(t, db, "SELECT count(*) FROM task_time_blocks", 0)
	if Pref(db, "tasks.timezone") != "Local" || db.Stats().MaxOpenConnections != 1 {
		t.Fatal("默认时区或连接上限不正确")
	}
	// 强制释放当前连接，验证下一条连接同样启用外键和忙等待。
	db.SetMaxIdleConns(0)
	db.SetMaxIdleConns(1)
	taskCount(t, db, "PRAGMA foreign_keys", 1)
	taskCount(t, db, "PRAGMA busy_timeout", 5000)
	taskSQL(t, db, `INSERT INTO records VALUES(1,'task','新增','','','','',0,0,0,0,0,123),
		(2,'task','已完成','2025-12-03','','','读书',0,0,0,1,0,456);
		INSERT INTO task_lists(name) VALUES('工作');
		INSERT INTO task_sections(list_id,name) VALUES(2,'计划');`)
	taskCount(t, db, "SELECT count(*) FROM task_meta WHERE record_id=1 AND created_at=123 AND completed_at IS NULL AND all_day=0", 1)
	taskCount(t, db, `SELECT count(*) FROM task_meta m JOIN task_tag_links l USING(record_id) JOIN task_tags t ON t.id=l.tag_id
		WHERE m.record_id=2 AND m.completed_at=456 AND m.status='done' AND t.name='读书'`, 1)
	for _, stmt := range []string{
		"UPDATE task_meta SET parent_id=record_id WHERE record_id=1",
		"UPDATE task_meta SET list_id=900 WHERE record_id=1",
		"UPDATE task_meta SET section_id=1 WHERE record_id=1",
		"UPDATE task_meta SET status='archived' WHERE record_id=1",
		"INSERT INTO task_tag_links VALUES(1,900)",
		"UPDATE task_lists SET archived_at=1 WHERE id=1",
		"UPDATE task_lists SET system_key=NULL WHERE id=1",
	} {
		if _, err := db.Exec(stmt); err == nil {
			t.Fatalf("应拒绝 %s", stmt)
		}
	}
	taskSQL(t, db, "UPDATE task_meta SET list_id=2,section_id=1")
	if _, err := db.Exec("DELETE FROM task_lists WHERE id=1"); err == nil {
		t.Fatal("空收集箱不可删除")
	}
	taskCount(t, db, "SELECT count(*) FROM pragma_foreign_key_check", 0)
}

func TestTaskLegacyMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	taskSQL(t, old, schema+`
		INSERT INTO records VALUES
		(91,'task','旧任务','2000-02-29','08:20','原描述','重要',0,0,0,1,1,123),
		(92,'task','旧全天','2001-01-01','','','普通',0,0,0,0,0,456),
		(94,'task','任务','2020-01-01','','','低优先级',0,0,0,0,0,789),
		(95,'task','自定义','2020-01-01','','','学习',0,0,0,0,0,790),
		(96,'task','同名标签','2020-01-02','','','学习',0,0,0,0,0,791),
		(99,'habit','旧习惯','2021-01-01','','','其他',0,0,0,0,0,792);
		INSERT INTO deliveries(record,date,time,channel,state) VALUES(91,'2000-02-29','08:20','qq','sent');
		CREATE TABLE expected_records AS SELECT * FROM records;`)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		taskCount(t, db, "SELECT count(*) FROM (SELECT * FROM expected_records EXCEPT SELECT * FROM records)", 0)
		taskCount(t, db, "SELECT count(*) FROM (SELECT * FROM records EXCEPT SELECT * FROM expected_records)", 0)
		taskCount(t, db, "SELECT count(*) FROM task_migrations", 11)
		taskCount(t, db, "SELECT count(*) FROM task_meta", 5)
		taskCount(t, db, `SELECT count(*) FROM records r JOIN task_meta m ON m.record_id=r.id
			WHERE r.kind='task' AND m.list_id=1 AND m.created_at IS NULL AND m.completed_at IS NULL
			AND (m.status='done')=r.done AND m.due_date=r.date AND m.due_time=r.time AND m.all_day=(r.time='')`, 5)
		taskCount(t, db, "SELECT count(*) FROM task_meta WHERE (record_id,priority) IN ((91,3),(92,0),(94,1))", 3)
		taskCount(t, db, "SELECT count(*) FROM deliveries WHERE record=91 AND state='sent'", 1)
		taskCount(t, db, "SELECT count(*) FROM task_tags", 1)
		taskCount(t, db, "SELECT count(*) FROM pragma_foreign_key_check", 0)
		if i == 0 {
			taskCount(t, db, "SELECT count(*) FROM task_tag_links WHERE record_id IN (95,96)", 2)
			taskSQL(t, db, `UPDATE task_tags SET name='自学';
				DELETE FROM task_tag_links WHERE record_id=95;
				UPDATE task_meta SET version=2,deleted_at=808 WHERE record_id=96;
				UPDATE prefs SET value='UTC' WHERE key='tasks.timezone';`)
		} else {
			taskCount(t, db, "SELECT count(*) FROM task_tag_links", 1)
			taskCount(t, db, "SELECT count(*) FROM task_tags WHERE name='自学'", 1)
			taskCount(t, db, "SELECT count(*) FROM task_meta WHERE record_id=96 AND deleted_at=808 AND version=2", 1)
			taskCount(t, db, "SELECT count(*) FROM prefs WHERE key='tasks.timezone' AND value='UTC'", 1)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTaskMigrationRollback(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	taskSQL(t, db, schema+`INSERT INTO records VALUES(42,'task','待办','2020-02-29','','','',0,0,0,0,0,123);
		CREATE TEMP TRIGGER interrupt_task BEFORE INSERT ON prefs WHEN NEW.key='tasks.timezone'
		BEGIN SELECT RAISE(ABORT,'interrupt task migration'); END;`)
	if err := initRecordMetadata(db); err == nil || !strings.Contains(err.Error(), "interrupt task migration") {
		t.Fatalf("未在任务回填后中断迁移: %v", err)
	}
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name GLOB 'task_*'", 0)
	taskCount(t, db, "SELECT count(*) FROM records WHERE id=42 AND title='待办'", 1)
	taskSQL(t, db, "DROP TRIGGER interrupt_task")
	if err := initRecordMetadata(db); err != nil {
		t.Fatal(err)
	}
	taskCount(t, db, "SELECT count(*) FROM task_meta WHERE record_id=42", 1)
	taskSQL(t, db, "INSERT INTO task_migrations VALUES(12,unixepoch())")
	if err := initRecordMetadata(db); err == nil {
		t.Fatal("不应接受未来版本")
	}
	taskCount(t, db, "SELECT max(version) FROM task_migrations", 12)
}

func TestTaskV10BlocksMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v9.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	taskSQL(t, db, schema+recordNotes+recordCountdowns+recordTasks+taskRequests+taskBatches+taskRepeat+taskAlerts+taskFocus+taskHabits+taskHabitHealth+taskHabitAchievements+`
		CREATE TABLE task_migrations(version INTEGER PRIMARY KEY,applied_at INTEGER NOT NULL);
		INSERT INTO task_migrations VALUES(1,1),(2,2),(3,3),(4,4),(5,5),(6,6),(7,7),(8,8),(9,9);
		INSERT INTO records VALUES(91,'task','原任务','2028-03-01','10:00','旧描述','',0,0,0,0,1,42);
		UPDATE task_meta SET version=8,status='doing',start_date='2028-02-29',start_time='09:00' WHERE record_id=91;
		INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES('old',x'0102',91,8);
		CREATE TEMP TRIGGER block_v10 BEFORE INSERT ON task_migrations WHEN NEW.version=10
		BEGIN SELECT RAISE(ABORT,'interrupt v10'); END;`)
	if err := initRecordMetadata(db); err == nil || !strings.Contains(err.Error(), "interrupt v10") {
		t.Fatalf("应在执行块建表后中断迁移: %v", err)
	}
	taskCount(t, db, "SELECT count(*) FROM task_migrations", 9)
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name IN ('task_time_blocks','task_blocks_time')", 0)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		upgraded, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer upgraded.Close()
		taskCount(t, upgraded, "SELECT count(*) FROM task_migrations", 11)
		taskCount(t, upgraded, "SELECT count(*) FROM records WHERE id=91 AND date='2028-03-01' AND time='10:00' AND remind=1", 1)
		taskCount(t, upgraded, `SELECT count(*) FROM task_meta WHERE record_id=91 AND version=8 AND status='doing'
			AND start_date='2028-02-29' AND start_time='09:00' AND due_date='2028-03-01' AND due_time='10:00'`, 1)
		taskCount(t, upgraded, "SELECT count(*) FROM task_requests WHERE request_id='old' AND fingerprint=x'0102' AND result_version=8", 1)
		if i == 0 {
			taskCount(t, upgraded, "SELECT count(*) FROM task_time_blocks", 0)
			for _, invalid := range []string{
				"(91,100,100,'UTC',1)", "(91,200,100,'UTC',1)", "(91,100,200,' ',1)",
				"(91,100,'invalid','UTC',1)", "(90,100,200,'UTC',1)",
			} {
				if _, err := upgraded.Exec("INSERT INTO task_time_blocks VALUES" + invalid); err == nil {
					t.Fatalf("错误接受执行块 %s", invalid)
				}
			}
			taskSQL(t, upgraded, "INSERT INTO task_time_blocks VALUES(91,100,200,'Asia/Shanghai',42)")
			if _, err := upgraded.Exec("INSERT INTO task_time_blocks VALUES(91,300,400,'UTC',43)"); err == nil {
				t.Fatal("同一任务不能插入第二个执行块")
			}
		} else {
			taskCount(t, upgraded, "SELECT count(*) FROM task_time_blocks WHERE record_id=91 AND start_at=100 AND end_at=200 AND tzid='Asia/Shanghai'", 1)
			taskSQL(t, upgraded, "UPDATE task_meta SET deleted_at=500 WHERE record_id=91")
			taskCount(t, upgraded, "SELECT count(*) FROM task_time_blocks WHERE record_id=91", 1)
			taskSQL(t, upgraded, "DELETE FROM records WHERE id=91")
			taskCount(t, upgraded, "SELECT count(*) FROM task_time_blocks", 0)
			taskSQL(t, upgraded, "DROP INDEX task_blocks_time")
			if err := initRecordMetadata(upgraded); err == nil || !strings.Contains(err.Error(), "结构不完整") {
				t.Fatalf("未拒绝缺少执行块索引的 v10 库: %v", err)
			}
		}
		taskCount(t, upgraded, "SELECT count(*) FROM pragma_foreign_key_check", 0)
		if err := upgraded.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTaskV7HabitHistoryAndRollback(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	taskSQL(t, db, schema+recordTasks+taskRequests+taskBatches+taskRepeat+taskAlerts+`
		CREATE TABLE task_migrations(version INTEGER PRIMARY KEY,applied_at INTEGER NOT NULL);
		INSERT INTO task_migrations VALUES(1,1),(2,2),(3,3),(4,4),(5,5);
		INSERT INTO records VALUES(91,'habit','晨读','2024-02-28','09:00','笔记','',0,0,0,0,1,123);
		INSERT INTO checks VALUES(91,'2024-02-29'),(91,'2024-03-01');
		CREATE TEMP TRIGGER block_v7 BEFORE INSERT ON task_migrations WHEN NEW.version=7
		BEGIN SELECT RAISE(ABORT,'interrupt v7'); END;`)
	if err := initRecordMetadata(db); err == nil || !strings.Contains(err.Error(), "interrupt v7") {
		t.Fatalf("预期第七版写入失败，实际 %v", err)
	}
	taskCount(t, db, "SELECT count(*) FROM task_migrations", 5)
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name GLOB 'focus_*' OR name GLOB 'habit_*'", 0)
	taskCount(t, db, "SELECT count(*) FROM checks WHERE record=91", 2)
	taskSQL(t, db, "DROP TRIGGER block_v7")
	for range 2 {
		if err := initRecordMetadata(db); err != nil {
			t.Fatal(err)
		}
		taskCount(t, db, "SELECT count(*) FROM task_migrations", 11)
		taskCount(t, db, "SELECT count(*) FROM habit_entries WHERE record_id=91 AND amount=1000 AND updated IS NULL AND date IN ('2024-02-29','2024-03-01')", 2)
		taskCount(t, db, "SELECT count(*) FROM records WHERE id=91 AND title='晨读' AND body='笔记' AND remind=1", 1)
		taskCount(t, db, "SELECT count(*) FROM focus_sessions", 0)
		taskCount(t, db, "SELECT count(*) FROM pragma_foreign_key_check", 0)
	}
}

func TestTaskV2Upgrade(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	taskSQL(t, db, schema+recordTasks+`
		CREATE TABLE task_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);
		INSERT INTO task_migrations VALUES(1, 1234);
		INSERT INTO records VALUES(91,'task','已有任务','2026-02-28','12:00','备注','学习',0,0,0,0,1,123);
		UPDATE task_meta SET version=7,status='doing',list_id=1 WHERE record_id=91;
		CREATE TEMP TRIGGER block_v2 BEFORE INSERT ON prefs WHEN NEW.key='tasks.instance'
		BEGIN SELECT RAISE(ABORT,'stop v2'); END;`)
	if err := initRecordMetadata(db); err == nil || !strings.Contains(err.Error(), "stop v2") {
		t.Fatal(err)
	}
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name='task_requests'", 0)
	taskCount(t, db, "SELECT count(*) FROM task_migrations", 1)
	taskSQL(t, db, "DROP TRIGGER block_v2")
	var instance string
	for i := 0; i < 2; i++ {
		if err := initRecordMetadata(db); err != nil {
			t.Fatal(err)
		}
		taskCount(t, db, "SELECT count(*) FROM task_migrations", 11)
		taskCount(t, db, "SELECT count(*) FROM task_meta WHERE record_id=91 AND version=7 AND status='doing' AND due_time='12:00'", 1)
		taskCount(t, db, "SELECT count(*) FROM task_tag_links WHERE record_id=91", 1)
		got := Pref(db, "tasks.instance")
		if len(got) != 32 || i > 0 && instance != got {
			t.Fatal("实例标识不稳定")
		}
		instance = got
	}
}

func TestTaskV3Upgrade(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	taskSQL(t, db, schema+recordTasks+taskRequests+`
		CREATE TABLE task_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);
		INSERT INTO task_migrations VALUES(1,123),(2,456);
		INSERT INTO records VALUES(55,'task','已有任务','2026-12-02','10:00','正文','书签',0,0,0,0,0,789);
		UPDATE task_meta SET version=4,deleted_at=789 WHERE record_id=55;
		INSERT INTO task_requests VALUES('saved',x'01',55,4);
		CREATE TEMP TRIGGER block_v3 BEFORE INSERT ON task_migrations WHEN NEW.version=3
		BEGIN SELECT RAISE(ABORT,'stop v3'); END;`)
	instance := Pref(db, "tasks.instance")
	if err := initRecordMetadata(db); err == nil || !strings.Contains(err.Error(), "stop v3") {
		t.Fatal(err)
	}
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name IN ('task_batches','task_cascades','task_undo')", 0)
	taskCount(t, db, "SELECT count(*) FROM task_migrations", 2)
	taskSQL(t, db, "DROP TRIGGER block_v3")
	for range 2 {
		if err = initRecordMetadata(db); err != nil {
			t.Fatal(err)
		}
		taskCount(t, db, "SELECT count(*) FROM task_migrations", 11)
		taskCount(t, db, "SELECT count(*) FROM task_requests WHERE request_id='saved' AND result_id=55 AND result_version=4", 1)
		taskCount(t, db, "SELECT count(*) FROM task_meta WHERE record_id=55 AND deleted_at=789 AND version=4", 1)
		taskCount(t, db, "SELECT count(*) FROM task_tag_links WHERE record_id=55", 1)
		if instance != Pref(db, "tasks.instance") {
			t.Fatal("实例标识被意外重置")
		}
	}
}

func TestTaskV5Upgrade(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	taskSQL(t, db, schema+recordTasks+taskRequests+taskBatches+`
		CREATE TABLE task_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);
		INSERT INTO task_migrations VALUES(1,123),(2,456),(3,789);
		INSERT INTO records VALUES(82,'task','旧任务','2024-02-29','10:00','正文','普通',0,0,0,1,1,134);
		INSERT INTO deliveries(record,date,time,channel,state) VALUES(82,'2024-02-29','10:00','test','sent');
		CREATE TEMP TRIGGER block_v5 BEFORE INSERT ON task_migrations WHEN NEW.version=5
		BEGIN SELECT RAISE(ABORT,'stop v5'); END;`)
	if err = initRecordMetadata(db); err == nil || !strings.Contains(err.Error(), "stop v5") {
		t.Fatal(err)
	}
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name IN ('task_series','task_occurrences','task_alerts')", 0)
	taskCount(t, db, "SELECT count(*) FROM task_migrations", 3)
	taskSQL(t, db, "DROP TRIGGER block_v5")
	for range 2 {
		if err = initRecordMetadata(db); err != nil {
			t.Fatal(err)
		}
		taskCount(t, db, "SELECT count(*) FROM task_migrations", 11)
		taskCount(t, db, "SELECT count(*) FROM task_meta WHERE record_id=82 AND due_date='2024-02-29' AND status='done' AND series_id IS NULL", 1)
		taskCount(t, db, "SELECT count(*) FROM records WHERE id=82 AND remind=1 AND done=1 AND body='正文'", 1)
		taskCount(t, db, "SELECT count(*) FROM deliveries WHERE record=82 AND state='sent'", 1)
		taskCount(t, db, "SELECT count(*) FROM task_alerts", 0)
		taskCount(t, db, "SELECT count(*) FROM pragma_foreign_key_check", 0)
	}
}

func TestTaskIncompleteSchema(t *testing.T) {
	for _, damage := range []string{
		"DROP TRIGGER task_created", "DROP INDEX task_by_parent", "DROP TRIGGER task_alerts_lifecycle",
		"DROP INDEX task_alerts_due", "DROP INDEX task_series_head", "DROP INDEX task_alerts_by_record",
		"DROP INDEX habit_events_day", "DROP VIEW habit_special_days", "DROP TRIGGER habit_health_update",
		"ALTER TABLE habit_events RENAME COLUMN occurred_at TO old_occurrence",
		"ALTER TABLE health_details RENAME COLUMN version TO old_version",
		"ALTER TABLE habit_health_links RENAME COLUMN mode TO old_mode",
		"ALTER TABLE habit_achievements RENAME COLUMN read_at TO old_read_at",
		"DELETE FROM health_metrics WHERE code='water'",
		"DROP INDEX habit_events_legacy; CREATE INDEX habit_events_legacy ON records(kind)",
		"DROP INDEX habit_health_open; CREATE INDEX habit_health_open ON habit_health_links(record_id)",
		"DROP INDEX habit_achievements_global; CREATE INDEX habit_achievements_global ON habit_achievements(code)",
	} {
		t.Run(damage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "incomplete.db")
			db, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			taskSQL(t, db, damage)
			if err = db.Close(); err != nil {
				t.Fatal(err)
			}
			if reopened, err := Open(path); err == nil {
				reopened.Close()
				t.Fatal("版本已登记但结构或内置数据不完整时不可继续写入")
			} else if !strings.Contains(err.Error(), "任务") {
				t.Fatal(err)
			}
		})
	}
}

func TestTaskV11InterruptAndRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pre11.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	taskSQL(t, db, schema+recordNotes+recordCountdowns+recordTasks+taskRequests+taskBatches+taskRepeat+taskAlerts+taskFocus+taskHabits+taskHabitHealth+taskHabitAchievements+taskTimeBlocks+`
 CREATE TABLE task_migrations(version INTEGER PRIMARY KEY,applied_at INTEGER NOT NULL);
 INSERT INTO task_migrations VALUES(1,1),(2,2),(3,3),(4,4),(5,5),(6,6),(7,7),(8,8),(9,9),(10,10);
 INSERT INTO records VALUES(91,'task','原件','2028-03-01','10:00','','',0,0,0,0,1,42);
 UPDATE task_meta SET version=8,estimate_minutes=75 WHERE record_id=91;
 INSERT INTO task_time_blocks VALUES(91,120,3600,'UTC',42);
 INSERT INTO focus_sessions(task_id,mode,started_at,ended_at,elapsed,state,planned) VALUES(91,'countup',120,180,60,'finished',0);
 CREATE TEMP TRIGGER block_v11 BEFORE INSERT ON task_migrations WHEN NEW.version=11
 BEGIN SELECT RAISE(ABORT,'interrupt v11'); END;`)
	if err = initRecordMetadata(db); err == nil || !strings.Contains(err.Error(), "interrupt v11") {
		t.Fatal(err)
	}
	taskCount(t, db, "SELECT count(*) FROM task_migrations", 10)
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name IN ('task_segments','task_dependencies','task_documents','task_activity','task_templates')", 0)
	taskCount(t, db, "SELECT count(*) FROM task_time_blocks WHERE record_id=91 AND start_at=120", 1)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		upgraded, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer upgraded.Close()
		taskCount(t, upgraded, "SELECT count(*) FROM task_segments WHERE record_id=91 AND block_id=1 AND start_at=120 AND end_at=3600", 1)
		taskCount(t, upgraded, "SELECT count(*) FROM task_meta WHERE record_id=91 AND version=8 AND estimate_minutes=75 AND due_time='10:00'", 1)
		taskCount(t, upgraded, "SELECT count(*) FROM focus_sessions WHERE task_id=91 AND elapsed=60", 1)
		if i == 0 {
			taskSQL(t, upgraded, "INSERT INTO task_segments VALUES(2,91,3600,7200,'UTC',48)")
		} else {
			taskCount(t, upgraded, "SELECT count(*) FROM task_segments", 2)
			taskSQL(t, upgraded, "DELETE FROM records WHERE id=91")
			taskCount(t, upgraded, "SELECT count(*) FROM task_segments", 0)
			taskCount(t, upgraded, "SELECT count(*) FROM pragma_foreign_key_check", 0)
		}
		if err = upgraded.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
