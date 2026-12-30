package storage

import (
	"database/sql"
	"path/filepath"
	"testing"

	"daybook/internal/notificationschema"
)

func TestNotificationUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	instance := Pref(db, "tasks.instance")
	taskSQL(t, db, `DROP TABLE automation_runs; DROP TABLE automation_rules; DROP TABLE notification_marks;
 DELETE FROM prefs WHERE key='notifications.schema';
 CREATE TRIGGER fail_notify BEFORE INSERT ON prefs WHEN NEW.key='notifications.schema' BEGIN SELECT RAISE(ABORT,'test'); END`)
	db.Close()
	if d, err := Open(path); err == nil {
		d.Close()
		t.Fatal("未报告迁移失败")
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if ok, err := notificationschema.Check(raw); err != nil || ok {
		t.Fatal("事务未回滚", err)
	}
	taskSQL(t, raw, "DROP TRIGGER fail_notify")
	for i := 0; i < 2; i++ {
		db, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if Pref(db, "notifications.schema") != "1" || Pref(db, "tasks.instance") != instance {
			t.Fatal("版本或实例不符")
		}
		if i == 0 {
			taskSQL(t, db, "INSERT INTO notification_marks VALUES('old',0,0,0,1)")
		}
		taskCount(t, db, "SELECT count(*) FROM notification_marks WHERE id='old'", 1)
		db.Close()
	}
	for _, query := range []string{"UPDATE prefs SET value='2' WHERE key='notifications.schema'", "UPDATE prefs SET value='1' WHERE key='notifications.schema'; DROP INDEX automation_history"} {
		taskSQL(t, raw, query)
		if d, err := Open(path); err == nil {
			d.Close()
			t.Fatal("接受异常版本")
		}
	}
}
