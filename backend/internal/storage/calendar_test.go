package storage

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

const calendarFixture = `
 INSERT INTO calendar_events(uid,calendar_id,title,busy,all_day,start_date,end_date,created_at,updated_at)
 VALUES('fixture-uid',1,'fixture-private-event',1,1,'2024-02-29','2024-03-02',123,123);
 INSERT INTO calendar_requests(instance,request_id,operation,fingerprint,result_id,result_version,receipt,created_at)
 SELECT value,'fixture-command','events/create','stamp',1,1,'{"id":"1","version":1}',123 FROM prefs WHERE key='tasks.instance';`

func TestCalendarInitialization(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daybook.db")
	for i := range 3 {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		taskCount(t, db, "SELECT count(*) FROM calendar_migrations WHERE version=1 AND applied_at>0", 1)
		taskCount(t, db, "SELECT count(*) FROM task_migrations", 10)
		if i == 0 {
			taskCount(t, db, "SELECT count(*) FROM calendars WHERE id=1 AND name='个人' AND archived_at IS NULL", 1)
			taskCount(t, db, "SELECT count(*) FROM calendar_preferences WHERE default_calendar_id=1 AND timezone='Local' AND work_week=31 AND default_minutes=60", 1)
			taskSQL(t, db, calendarFixture+`
			 INSERT INTO calendars(name,color,created_at,updated_at) VALUES('工作','#123456',123,123);
			 UPDATE calendar_preferences SET default_calendar_id=2,timezone='UTC',version=2;
			 UPDATE calendars SET archived_at=456,version=2 WHERE id=1;`)
			for _, invalid := range []string{
				"UPDATE calendars SET archived_at=500 WHERE id=2",
				"UPDATE calendar_preferences SET default_calendar_id=1",
				"UPDATE calendar_preferences SET default_calendar_id=777",
				"UPDATE calendar_events SET end_date=start_date",
				"UPDATE calendar_events SET start_at=123",
				"UPDATE calendar_events SET all_day=0",
				"UPDATE calendar_events SET calendar_id=777",
				"UPDATE calendar_events SET rule='invalid'",
				"UPDATE calendar_events SET rule='{}'",
				"DELETE FROM calendars WHERE id=1",
				"INSERT INTO calendar_requests SELECT * FROM calendar_requests",
			} {
				if _, err := db.Exec(invalid); err == nil {
					t.Fatalf("未拒绝 %s", invalid)
				}
			}
		}
		taskCount(t, db, "SELECT count(*) FROM calendars", 2)
		taskCount(t, db, "SELECT count(*) FROM calendars WHERE id=1 AND archived_at=456 AND version=2", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_preferences WHERE default_calendar_id=2 AND timezone='UTC' AND version=2", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_events WHERE uid='fixture-uid' AND json_extract(rule,'$.frequency')='none'", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_requests WHERE request_id='fixture-command'", 1)
		taskCount(t, db, "SELECT count(*) FROM pragma_foreign_key_check", 0)
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCalendarV1Upgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daybook.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	taskSQL(t, db, schema+`INSERT INTO prefs VALUES('tasks.instance','fixture');`+calendarBase+
		`INSERT INTO calendar_migrations VALUES(1,123);`+calendarFixture+
		`CREATE INDEX calendar_exception_keys ON calendar_events(uid);`)
	if err = initCalendar(db); err == nil {
		t.Fatal("索引冲突应阻止迁移")
	}
	taskCount(t, db, "SELECT count(*) FROM calendar_migrations", 1)
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name='calendar_event_exceptions'", 0)
	taskSQL(t, db, "DROP INDEX calendar_exception_keys")
	for range 2 {
		if err = initCalendar(db); err != nil {
			t.Fatal(err)
		}
		taskCount(t, db, "SELECT count(*) FROM calendar_migrations", 2)
		taskCount(t, db, "SELECT count(*) FROM calendar_events WHERE uid='fixture-uid' AND version=1", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_requests WHERE request_id='fixture-command'", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_event_exceptions", 0)
	}
}

func TestCalendarMigrationRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daybook.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	taskSQL(t, db, schema+`INSERT INTO prefs VALUES('tasks.timezone','');
		INSERT INTO records VALUES(42,'note','待保留','2024-02-29','','原文','',0,0,0,0,0,123);`)
	// 种入偏好失败时，已创建的日历、索引和迁移表必须一起回滚。
	if reopened, err := Open(path); err == nil {
		reopened.Close()
		t.Fatal("意外提交了空时区")
	} else if !strings.Contains(err.Error(), "日历") {
		t.Fatal(err)
	}
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name GLOB 'calendar*'", 0)
	taskCount(t, db, "SELECT count(*) FROM records WHERE id=42 AND body='原文'", 1)
	taskSQL(t, db, "UPDATE prefs SET value='Asia/Shanghai' WHERE key='tasks.timezone'")
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	taskCount(t, reopened, "SELECT count(*) FROM calendar_preferences WHERE timezone='Asia/Shanghai'", 1)
}

func TestCalendarEventCountPlan(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "daybook.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// 列表和归档预览都按日历计数，不区分全天、定时或重复。
	var id, parent, unused int
	var plan string
	err = db.QueryRow("EXPLAIN QUERY PLAN SELECT count(*) FROM calendar_events WHERE calendar_id=? AND deleted_at IS NULL", 1).
		Scan(&id, &parent, &unused, &plan)
	if err != nil || !strings.Contains(plan, "SEARCH calendar_events") {
		t.Fatalf("统计单个日历不应扫描整个事件表: %s %v", plan, err)
	}
	t.Log(plan)
}

func TestCalendarRejectsDamagedSchema(t *testing.T) {
	for _, damage := range []string{
		"INSERT INTO calendar_migrations VALUES(3,1)",
		"DELETE FROM calendar_migrations WHERE version=2",
		"DROP INDEX calendar_exception_times",
		"DROP TABLE calendar_occurrence_map",
		"DELETE FROM calendar_migrations",
		"DROP TABLE calendar_migrations",
		"DROP TABLE calendar_requests",
		"DELETE FROM calendar_preferences",
		"ALTER TABLE calendar_events RENAME COLUMN uid TO lost_uid",
		"DROP TRIGGER calendar_keep_default",
		"DROP INDEX calendar_events_start",
		"DROP INDEX calendar_events_series",
	} {
		t.Run(damage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "daybook.db")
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
				t.Fatal("结构损坏后不应继续启动")
			} else if !strings.Contains(err.Error(), "日历") {
				t.Fatal(err)
			}
		})
	}
}
