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

const calendarFocusFixture = `
 INSERT INTO focus_sessions(id,title,mode,planned,elapsed,started_at,ended_at,state)
 VALUES(63,'fixture-private-session','countup',0,60,100,160,'finished');
 INSERT INTO focus_segments(session_id,started_at,ended_at) VALUES(63,100,160);`

const calendarRelationFixture = `
 INSERT INTO calendar_event_relations VALUES(1,'2024-02-29','knowledge','fixture-private-instance','doc-1');`

const calendarReminderFixture = `
 INSERT INTO channels VALUES('fixture-private-channel','{}');
 INSERT INTO calendar_event_reminders(id,event_id,offset_value,offset_unit,local_clock,channel,enabled,active_from)
 VALUES(17,1,1,'day','09:00','fixture-private-channel',1,123);
 INSERT INTO calendar_deliveries(event_id,original_key,rule_id,channel,fire_at,event_version,state,attempts)
 VALUES(1,'2024-02-29',17,'fixture-private-channel',1709110800,1,'sent',1);`

func checkCalendarReminderFixture(t *testing.T, db *sql.DB) {
	t.Helper()
	taskCount(t, db, "SELECT count(*) FROM channels WHERE kind='fixture-private-channel' AND config='{}'", 1)
	taskCount(t, db, `SELECT count(*) FROM calendar_event_reminders WHERE id=17 AND event_id=1 AND offset_value=1
	 AND offset_unit='day' AND local_clock='09:00' AND channel='fixture-private-channel' AND enabled=1 AND active_from=123`, 1)
	taskCount(t, db, `SELECT count(*) FROM calendar_deliveries WHERE event_id=1 AND original_key='2024-02-29'
	 AND rule_id=17 AND channel='fixture-private-channel' AND fire_at=1709110800 AND event_version=1 AND state='sent' AND attempts=1`, 1)
}

// 直接运行历史脚本构造临时旧库，避免从新库反向删表漏掉版本差异。
func oldCalendarDB(t *testing.T, path string, version int) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	taskSQL(t, db, schema+`INSERT INTO prefs VALUES('pair','fixture-private');`)
	if err = initRecordMetadata(db); err != nil {
		t.Fatal(err)
	}
	taskSQL(t, db, calendarBase+`INSERT INTO calendar_migrations VALUES(1,123);`+calendarFixture+calendarFocusFixture)
	if version >= 2 {
		taskSQL(t, db, calendarRecurrence+`INSERT INTO calendar_migrations VALUES(2,124);
		 UPDATE calendar_events SET rule='{"frequency":"daily","interval":1}' WHERE id=1;
		 INSERT INTO calendar_event_exceptions(event_id,original_key,action,override_fields,version)
		 VALUES(1,'2024-03-03','cancel','{}',1);`)
	}
	if version >= 3 {
		taskSQL(t, db, calendarFocus+`INSERT INTO calendar_migrations VALUES(3,125);
		 INSERT INTO focus_event_links VALUES(63,1,'2024-02-29');`)
	}
	if version >= 4 {
		taskSQL(t, db, calendarRelations+`INSERT INTO calendar_migrations VALUES(4,126);`+calendarRelationFixture)
	}
	return db
}

func TestCalendarInitialization(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daybook.db")
	for i := range 3 {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		taskCount(t, db, "SELECT count(*) FROM calendar_migrations WHERE version=1 AND applied_at>0", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_migrations WHERE applied_at>0", 5)
		taskCount(t, db, "SELECT count(*) FROM task_migrations", 11)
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
	db := oldCalendarDB(t, path, 1)
	taskSQL(t, db, `CREATE INDEX calendar_exception_keys ON calendar_events(uid);`)
	if err := initCalendar(db); err == nil {
		t.Fatal("索引冲突应阻止迁移")
	}
	taskCount(t, db, "SELECT count(*) FROM calendar_migrations", 1)
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name='calendar_event_exceptions'", 0)
	taskSQL(t, db, "DROP INDEX calendar_exception_keys")
	for range 2 {
		if err := initCalendar(db); err != nil {
			t.Fatal(err)
		}
		taskCount(t, db, "SELECT count(*) FROM calendar_migrations", 5)
		taskCount(t, db, "SELECT count(*) FROM calendar_events WHERE uid='fixture-uid' AND version=1", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_requests WHERE request_id='fixture-command'", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_event_exceptions", 0)
	}
}

func TestCalendarV2FocusUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daybook.db")
	db := oldCalendarDB(t, path, 2)
	// v3 DDL 成功后若最终验证失败，新表与迁移登记也要回滚。
	taskSQL(t, db, "DROP INDEX calendar_exception_keys")
	if err := initCalendar(db); err == nil {
		t.Fatal("缺少例外索引不应继续升级")
	}
	taskCount(t, db, "SELECT count(*) FROM calendar_migrations", 2)
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name GLOB 'focus_event_*'", 0)
	taskSQL(t, db, "CREATE INDEX calendar_exception_keys ON calendar_event_exceptions(original_key,event_id)")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		current, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { current.Close() })
		taskCount(t, current, "SELECT count(*) FROM calendar_migrations", 5)
		taskCount(t, current, "SELECT count(*) FROM focus_sessions WHERE id=63 AND elapsed=60", 1)
		taskCount(t, current, "SELECT count(*) FROM focus_segments WHERE session_id=63 AND ended_at=160", 1)
		taskCount(t, current, "SELECT count(*) FROM calendar_event_exceptions WHERE original_key='2024-03-03'", 1)
		taskCount(t, current, "SELECT count(*) FROM focus_event_links", i)
		if i == 0 {
			taskSQL(t, current, "INSERT INTO focus_event_links VALUES(63,1,'2024-02-29')")
			for _, invalid := range []string{
				"INSERT INTO focus_event_links VALUES(63,1,'2024-03-01')",
				"INSERT INTO focus_event_links VALUES(777,1,'single')",
				"UPDATE focus_event_links SET event_id=777",
				"UPDATE focus_event_links SET original_key=NULL",
			} {
				if _, err = current.Exec(invalid); err == nil {
					t.Fatalf("未拒绝 %s", invalid)
				}
			}
			taskSQL(t, current, "UPDATE calendar_events SET deleted_at=999 WHERE id=1")
		} else {
			taskSQL(t, current, "DELETE FROM focus_sessions WHERE id=63")
			taskCount(t, current, "SELECT count(*) FROM focus_event_links", 0)
			taskCount(t, current, "SELECT count(*) FROM calendar_events WHERE id=1 AND deleted_at=999", 1)
		}
		taskCount(t, current, "SELECT count(*) FROM pragma_foreign_key_check", 0)
		if err = current.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCalendarV3RelationsUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daybook.db")
	db := oldCalendarDB(t, path, 3)
	taskSQL(t, db, "DROP INDEX focus_event_occurrence")
	if err := initCalendar(db); err == nil {
		t.Fatal("缺少专注关联索引不应继续升级")
	}
	taskCount(t, db, "SELECT count(*) FROM calendar_migrations", 3)
	taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name IN ('calendar_event_relations','calendar_relation_target')", 0)
	taskSQL(t, db, "CREATE INDEX focus_event_occurrence ON focus_event_links(event_id,original_key)")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		current, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { current.Close() })
		taskCount(t, current, "SELECT count(*) FROM calendar_migrations", 5)
		taskCount(t, current, "SELECT count(*) FROM calendar_events WHERE uid='fixture-uid' AND version=1", 1)
		taskCount(t, current, "SELECT count(*) FROM calendar_requests WHERE request_id='fixture-command'", 1)
		taskCount(t, current, "SELECT count(*) FROM calendar_event_exceptions WHERE original_key='2024-03-03'", 1)
		taskCount(t, current, "SELECT count(*) FROM focus_event_links WHERE session_id=63 AND original_key='2024-02-29'", 1)
		if i == 0 {
			taskCount(t, current, "SELECT count(*) FROM calendar_event_relations", 0)
			// 内容为跨域软引用，同一目标允许被多个实例引用。
			taskSQL(t, current, `INSERT INTO calendar_event_relations VALUES
			 (1,'2024-02-29','note','a','7'),(1,'2024-02-29','note','a','8'),
			 (1,'2024-03-01','note','a','7'),(1,'2024-02-29','knowledge','a','7'),
			 (1,'2024-02-29','knowledge','b','7');`)
			for _, values := range []string{
				"1,'2024-02-29','note','a','7'",
				"777,'single','note','a','9'",
				"1,'single','task','a','9'",
				"1,' ','note','a','9'",
				"1,'single','note','','9'",
				"1,'single','knowledge','a',''",
			} {
				if _, err = current.Exec("INSERT INTO calendar_event_relations VALUES(" + values + ")"); err == nil {
					t.Fatalf("未拒绝 %s", values)
				}
			}
		}
		taskCount(t, current, "SELECT count(*) FROM calendar_event_relations", 5)
		taskCount(t, current, "SELECT count(*) FROM calendar_event_relations WHERE target_kind='note' AND target_instance='a' AND target_id='7'", 2)
		taskCount(t, current, "SELECT count(*) FROM pragma_foreign_key_check", 0)
		if err = current.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCalendarV4RemindersUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daybook.db")
	db := oldCalendarDB(t, path, 4)
	taskSQL(t, db, "DROP INDEX calendar_relation_target")
	if err := initCalendar(db); err == nil {
		t.Fatal("缺少内容关联索引不应继续升级")
	}
	taskCount(t, db, "SELECT count(*) FROM calendar_migrations", 4)
	taskCount(t, db, `SELECT count(*) FROM sqlite_schema WHERE name IN ('calendar_event_reminders','calendar_deliveries')
	 OR name GLOB 'calendar_channel_*'`, 0)
	taskSQL(t, db, "CREATE INDEX calendar_relation_target ON calendar_event_relations(target_kind,target_instance,target_id)")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		current, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { current.Close() })
		taskCount(t, current, "SELECT count(*) FROM calendar_migrations", 5)
		taskCount(t, current, "SELECT count(*) FROM calendar_events WHERE uid='fixture-uid' AND version=1", 1)
		taskCount(t, current, "SELECT count(*) FROM calendar_requests WHERE request_id='fixture-command'", 1)
		taskCount(t, current, "SELECT count(*) FROM calendar_event_exceptions WHERE original_key='2024-03-03'", 1)
		taskCount(t, current, "SELECT count(*) FROM focus_event_links WHERE session_id=63 AND original_key='2024-02-29'", 1)
		taskCount(t, current, "SELECT count(*) FROM calendar_event_relations WHERE event_id=1 AND target_id='doc-1'", 1)
		taskCount(t, current, "SELECT count(*) FROM calendar_event_reminders", i)
		taskCount(t, current, "SELECT count(*) FROM calendar_deliveries", i)
		if i == 0 {
			taskSQL(t, current, calendarReminderFixture)
			for _, invalid := range []string{
				"INSERT INTO calendar_event_reminders VALUES(18,1,1,'day','09:00','fixture-private-channel',1,123)",
				"INSERT INTO calendar_deliveries SELECT * FROM calendar_deliveries",
				"UPDATE calendar_event_reminders SET offset_value=-1",
				"UPDATE calendar_event_reminders SET event_id=777",
				"UPDATE calendar_deliveries SET rule_id=777",
				"UPDATE calendar_deliveries SET event_id=777",
				"UPDATE calendar_deliveries SET state='invalid'",
			} {
				if _, err = current.Exec(invalid); err == nil {
					t.Fatalf("未拒绝 %s", invalid)
				}
			}
		}
		checkCalendarReminderFixture(t, current)
		taskCount(t, current, "SELECT count(*) FROM pragma_foreign_key_check", 0)
		if err = current.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCalendarChannelChange(t *testing.T) {
	for _, change := range []string{
		`INSERT OR REPLACE INTO channels VALUES('fixture-private-channel','{"target":"new"}')`,
		"DELETE FROM channels WHERE kind='fixture-private-channel'",
	} {
		t.Run(change, func(t *testing.T) {
			db, err := Open(filepath.Join(t.TempDir(), "daybook.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			taskSQL(t, db, calendarFixture+calendarReminderFixture+`
			 INSERT INTO calendar_deliveries(event_id,original_key,rule_id,channel,fire_at,event_version,state)
			 VALUES(1,'2024-03-01',17,'fixture-private-channel',1709197200,1,'queued');
			 INSERT INTO channels VALUES('other','{}');`)
			checkCalendarReminderFixture(t, db)
			taskCount(t, db, "SELECT count(*) FROM calendar_events WHERE version=1", 1)
			taskSQL(t, db, change)
			taskCount(t, db, "SELECT count(*) FROM calendar_events WHERE version=2", 1)
			taskCount(t, db, "SELECT count(*) FROM calendar_event_reminders WHERE id=17 AND enabled=0", 1)
			taskCount(t, db, "SELECT count(*) FROM calendar_deliveries WHERE original_key='2024-02-29' AND state='sent'", 1)
			taskCount(t, db, "SELECT count(*) FROM calendar_deliveries WHERE original_key='2024-03-01' AND state='cancelled'", 1)
		})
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
		"INSERT INTO calendar_migrations VALUES(6,1)",
		"DELETE FROM calendar_migrations WHERE version=5",
		"DROP TRIGGER calendar_channel_delete",
		"DROP TRIGGER calendar_channel_replace",
		"DROP TABLE calendar_event_reminders",
		"DROP TABLE calendar_deliveries",
		"ALTER TABLE calendar_event_reminders RENAME COLUMN active_from TO lost_at",
		"ALTER TABLE calendar_deliveries RENAME COLUMN lease_id TO lost_id",
		"DROP INDEX calendar_reminders_event",
		"DROP INDEX calendar_reminders_event; CREATE INDEX calendar_reminders_event ON calendar_event_reminders(event_id,offset_value,offset_unit,local_clock,channel)",
		"DROP INDEX calendar_delivery_queue",
		"DROP INDEX calendar_delivery_queue; CREATE INDEX calendar_delivery_queue ON calendar_deliveries(next_at,state)",
		"DELETE FROM calendar_migrations WHERE version=4",
		"DROP TABLE calendar_event_relations",
		"ALTER TABLE calendar_event_relations RENAME COLUMN original_key TO lost_key",
		"DROP INDEX calendar_relation_target",
		"DROP INDEX calendar_relation_target; CREATE INDEX calendar_relation_target ON calendar_event_relations(target_id,target_kind,target_instance)",
		"DELETE FROM calendar_migrations WHERE version=3",
		"DROP TABLE focus_event_links",
		"DROP INDEX focus_event_occurrence",
		"DROP INDEX focus_event_occurrence; CREATE INDEX focus_event_occurrence ON focus_event_links(original_key,event_id)",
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
