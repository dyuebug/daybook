package storage

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskV8HabitHealthMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v7.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	old.SetMaxOpenConns(1)
	taskSQL(t, old, schema+recordNotes+recordCountdowns+recordTasks+taskRequests+taskBatches+taskRepeat+taskAlerts+taskFocus+taskHabits+`
		CREATE TABLE task_migrations(version INTEGER PRIMARY KEY,applied_at INTEGER NOT NULL);
		INSERT INTO task_migrations VALUES(1,1),(2,2),(3,3),(4,4),(5,5),(6,6),(7,7);
		INSERT INTO records VALUES
		 (91,'habit','喝水','2023-12-31','','说明','',0,0,0,0,0,42),
		 (92,'water','饮水','2024-02-29','18:11','','',260.5,0,0,0,0,43),
		 (93,'med','用药','2024-02-29','08:01','半片','',0,0,0,1,0,44),
		 (94,'sport','慢跑','2024-02-29','06:32','','',30,5.2,300,0,0,45),
		 (95,'weight','体重','2024-02-29','','','',63.11,0,0,0,0,46),
		 (96,'weight','体重','2024-02-29','09:20','','',62.97,0,0,0,0,47);
		INSERT INTO habit_goals VALUES(91,'2024-01-01','quantity',2000000,'mL',0);
		INSERT INTO habit_entries VALUES(91,'2023-12-31',1000,'旧打卡',NULL),(91,'2024-02-29',1500250,'日总量',88);
		INSERT INTO checks VALUES(91,'2023-12-31');
		INSERT INTO habit_pauses VALUES(91,'2024-01-02','2024-01-04');
		UPDATE habit_meta SET version=5,reminders='[{"time":"07:00"}]' WHERE record_id=91;
		CREATE TEMP TRIGGER block_v8 BEFORE INSERT ON task_migrations WHEN NEW.version=8
		BEGIN SELECT RAISE(ABORT,'interrupt v8'); END;`)
	instance := Pref(old, "tasks.instance")
	// 在 v7 副本事务中模拟回填值错误，校验不得接受相同条数但内容不同的结果。
	for _, corrupt := range []string{
		"UPDATE habit_events SET amount=amount+1",
		"UPDATE habit_events SET note='被覆盖'",
		"UPDATE habit_events SET note_set=0",
		"UPDATE habit_events SET version=2",
		"UPDATE health_details SET metric='water' WHERE metric='weight'",
		"UPDATE health_details SET notice_read_version=1 WHERE metric='med'",
		"UPDATE health_details SET secondary=1 WHERE metric='weight'",
		"UPDATE health_details SET version=2 WHERE metric='sport'",
		"DELETE FROM health_details WHERE metric='med'",
	} {
		tx, err := old.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(taskHabitHealth); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(corrupt); err != nil {
			t.Fatal(err)
		}
		checkErr := verifyHabitHealthBackfill(tx)
		if err = tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		if checkErr == nil || !strings.Contains(checkErr.Error(), "回填校验失败") {
			t.Fatal(corrupt, checkErr)
		}
	}
	if err := initRecordMetadata(old); err == nil || !strings.Contains(err.Error(), "interrupt v8") {
		t.Fatalf("未在 v8 回填后中断迁移: %v", err)
	}
	taskCount(t, old, "SELECT count(*) FROM task_migrations", 7)
	taskCount(t, old, "SELECT count(*) FROM sqlite_schema WHERE name IN ('habit_events','habit_special_days','health_metrics','health_details','habit_health_links')", 0)
	taskCount(t, old, "SELECT count(*) FROM pragma_table_info('habit_goals') WHERE name='record_type'", 0)
	// 失败回滚后仍然可以使用原来按整行插入目标的 v7 触发器。
	taskSQL(t, old, `INSERT INTO records VALUES(97,'habit','晚读','2024-03-01','','','',0,0,0,0,0,48);
		CREATE TABLE expected_records AS SELECT * FROM records;`)
	taskCount(t, old, "SELECT count(*) FROM habit_goals WHERE record_id=97", 1)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		if Pref(db, "tasks.instance") != instance || instance == "" {
			t.Fatal("升级不应重置数据库实例")
		}
		taskCount(t, db, "SELECT count(*) FROM task_migrations", 11)
		taskCount(t, db, "SELECT count(*) FROM (SELECT * FROM expected_records EXCEPT SELECT * FROM records)", 0)
		taskCount(t, db, "SELECT count(*) FROM (SELECT * FROM records EXCEPT SELECT * FROM expected_records)", 0)
		taskCount(t, db, "SELECT count(*) FROM habit_meta WHERE record_id=91 AND version=5 AND step=1000 AND pinned=0 AND category='' AND reminders='[{\"time\":\"07:00\"}]'", 1)
		taskCount(t, db, "SELECT count(*) FROM habit_goals WHERE record_id=91 AND direction='build' AND record_type='' AND limit_value IS NULL", 2)
		taskCount(t, db, "SELECT count(*) FROM habit_pauses WHERE record_id=91 AND reason='archive' AND until_day='2024-01-04'", 1)
		taskCount(t, db, "SELECT count(*) FROM checks WHERE record=91", 1)
		taskCount(t, db, "SELECT count(*) FROM habit_entries WHERE record_id=91", 2)
		taskCount(t, db, "SELECT count(*) FROM habit_events", 2)
		taskCount(t, db, `SELECT count(*) FROM habit_entries d JOIN habit_events e USING(record_id,date)
			WHERE e.action='legacy_daily' AND e.amount=d.amount AND e.note=d.note AND e.updated IS d.updated
			AND e.occurred_at IS NULL AND e.timezone='' AND e.revoked_at IS NULL`, 2)
		taskCount(t, db, "SELECT count(*) FROM health_metrics", 15)
		taskCount(t, db, "SELECT count(*) FROM health_metrics WHERE code='mood' AND unit='分' AND aggregation='measurement'", 1)
		taskCount(t, db, "SELECT count(*) FROM health_details", 5)
		taskCount(t, db, `SELECT count(*) FROM health_details d JOIN records r ON d.record_id=r.id
			WHERE d.metric=r.kind AND d.measured_at IS NULL AND d.timezone='' AND d.version=1`, 5)
		taskCount(t, db, "SELECT count(*) FROM habit_health_links", 0)
		taskCount(t, db, "SELECT count(*) FROM pragma_foreign_key_check", 0)
		taskCount(t, db, "SELECT count(*) FROM pragma_integrity_check WHERE integrity_check!='ok'", 0)
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHabitHealthCustomMetricsReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metrics.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	taskSQL(t, db, `UPDATE health_metrics SET name='我的饮水',hidden=1,version=2 WHERE code='water';
		INSERT INTO health_metrics(code,name,unit,aggregation) VALUES('custom','自定义','次','sum');`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	taskCount(t, db, "SELECT count(*) FROM health_metrics WHERE code='water' AND name='我的饮水' AND hidden=1 AND version=2", 1)
	taskCount(t, db, "SELECT count(*) FROM health_metrics WHERE code='custom'", 1)
}

func TestMoodMetricKeepsCustomCodesOnUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mood.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// 构造启动前的 v9 副本。两个心情候选编码已有自定义含义，且其中一项恰好同单位。
	taskSQL(t, db, `DROP TRIGGER task_activity_create; DROP TRIGGER task_activity_change;
 DROP TABLE task_activity; DROP TABLE task_segments; DROP TABLE task_dependencies; DROP TABLE task_templates; DROP TABLE task_documents;
 DROP TABLE task_time_blocks;
 DELETE FROM task_migrations WHERE version>=10;
		DELETE FROM prefs WHERE key='health.moodMetric';
		UPDATE health_metrics SET name='旧评分',hidden=1,version=3 WHERE code='mood';
		INSERT INTO health_metrics(code,name,unit,aggregation) VALUES('mood_1','累计','次','sum');
		INSERT INTO records VALUES(501,'health','旧评分','2024-12-31','12:00','','',8,0,0,0,0,1);
		INSERT INTO health_details(record_id,metric) VALUES(501,'mood');
		CREATE TEMP TRIGGER block_mood BEFORE INSERT ON prefs WHEN NEW.key='health.moodMetric'
			BEGIN SELECT RAISE(ABORT,'interrupt mood'); END;`)
	if err = initRecordMetadata(db); err == nil || !strings.Contains(err.Error(), "interrupt mood") {
		t.Fatalf("未在心情指标初始化后中断事务: %v", err)
	}
	taskCount(t, db, "SELECT count(*) FROM health_metrics WHERE code='mood_2'", 0)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	for attempt := range 2 {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		taskCount(t, db, "SELECT count(*) FROM task_migrations", 11)
		taskCount(t, db, "SELECT count(*) FROM health_metrics", 17)
		taskCount(t, db, "SELECT count(*) FROM health_metrics WHERE code='mood' AND name='旧评分' AND hidden=1 AND version=3", 1)
		taskCount(t, db, "SELECT count(*) FROM health_details d JOIN records r ON r.id=d.record_id WHERE d.metric='mood' AND r.amount=8", 1)
		taskCount(t, db, "SELECT count(*) FROM health_metrics WHERE code='mood_1' AND aggregation='sum'", 1)
		taskCount(t, db, "SELECT count(*) FROM health_metrics WHERE code="+MoodMetricSQL+" AND code='mood_2' AND aggregation='measurement'", 1)
		if attempt == 0 {
			taskSQL(t, db, "UPDATE health_metrics SET hidden=1, name='今日心情',version=2 WHERE code='mood_2'")
		} else {
			taskCount(t, db, "SELECT count(*) FROM health_metrics WHERE code='mood_2' AND name='今日心情' AND hidden=1 AND version=2", 1)
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTaskV8HabitHealthConstraints(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	taskSQL(t, db, `INSERT INTO records VALUES(1,'habit','戒烟','2024-12-30','','','',0,0,0,0,0,123);
		UPDATE habit_goals SET direction='quit',record_type='quit',limit_value=0 WHERE record_id=1;
		INSERT INTO habit_events(record_id,date,action,amount,note) VALUES
		 (1,'2024-12-30','confirm',0,'明确零'),(1,'2024-12-30','set',1000,'校正'),(1,'2024-12-31','skip',0,'休息');
		INSERT INTO habit_health_links VALUES(1,'2025-01-01','2025-01-03','water','sum'),
		 (1,'2025-01-03',NULL,'weight','exists');`)
	taskCount(t, db, "SELECT count(*) FROM habit_special_days", 1)
	taskCount(t, db, "SELECT count(*) FROM habit_special_days WHERE action='skip' AND date='2024-12-31'", 1)
	taskSQL(t, db, "UPDATE habit_events SET revoked_at=1234 WHERE action='set'")
	taskCount(t, db, "SELECT count(*) FROM habit_special_days WHERE action='confirm' AND note='明确零'", 1)
	for _, stmt := range []string{
		"UPDATE habit_goals SET limit_value=-1 WHERE record_id=1",
		"UPDATE habit_goals SET limit_value=NULL WHERE record_id=1",
		"INSERT INTO habit_health_links VALUES(1,'2024-12-31','2025-01-02','water','sum')",
		"INSERT INTO habit_health_links VALUES(1,'2025-01-04','2025-01-06','sport','sum')",
		"UPDATE habit_health_links SET valid_until='2025-01-04' WHERE valid_from='2025-01-01'",
		"UPDATE habit_health_links SET valid_from='2025-01-02' WHERE valid_until IS NULL",
		"INSERT INTO habit_health_links VALUES(1,'2024-12-31','2025-01-01','unknown','sum')",
		"INSERT INTO health_details(record_id,metric) VALUES(1,'bloodPressure')",
		"INSERT INTO health_details(record_id,metric,measured_at,end_at) VALUES(1,'sleep',123,122)",
	} {
		if _, err := db.Exec(stmt); err == nil {
			t.Fatalf("应拒绝 %s", stmt)
		}
	}
	taskSQL(t, db, "UPDATE habit_health_links SET valid_until='2025-01-06' WHERE valid_until IS NULL")
	taskCount(t, db, "SELECT count(*) FROM habit_health_links", 2)
}
