package storage

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"daybook/internal/linkschema"
)

func TestLinksUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := linkschema.Check(db); !ok || err != nil {
		t.Fatal("空库初始化失败", err)
	}
	instance := Pref(db, "tasks.instance")
	taskSQL(t, db, `INSERT INTO records VALUES(22,'task','保留任务','2026-01-01','','','',0,0,0,0,0,12);
 DROP TABLE link_history; DROP TABLE link_edges; DROP TABLE link_items; DROP TABLE link_receipts;
 DELETE FROM prefs WHERE key='links.schema';
 CREATE TRIGGER fail_links BEFORE INSERT ON prefs WHEN NEW.key='links.schema' BEGIN SELECT RAISE(ABORT,'rollback-links'); END`)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	if d, err := Open(path); err == nil {
		d.Close()
		t.Fatal("版本写入失败时意外放行")
	} else if !strings.Contains(err.Error(), "rollback-links") {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if ok, err := linkschema.Check(raw); ok || err != nil {
		t.Fatal("建表事务没有回滚", err)
	}
	taskSQL(t, raw, "DROP TRIGGER fail_links")
	for i := 0; i < 2; i++ {
		db, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if Pref(db, "links.schema") != "1" || Pref(db, "tasks.instance") != instance {
			t.Fatal("升级后版本或实例不符")
		}
		taskCount(t, db, "SELECT count(*) FROM records WHERE id=22 AND kind='task' AND title='保留任务'", 1)
		if i == 0 {
			taskSQL(t, db, `INSERT INTO link_items SELECT 'p',value,'project','重开项目','','','active','','',1,1,1,'{}' FROM prefs WHERE key='tasks.instance'`)
		}
		taskCount(t, db, "SELECT count(*) FROM link_items WHERE id='p' AND title='重开项目'", 1)
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLinksRejectIncompatible(t *testing.T) {
	for name, stmt := range map[string]string{
		"未知版本": "UPDATE prefs SET value='2' WHERE key='links.schema'",
		"无版本号": "DELETE FROM prefs WHERE key='links.schema'",
		"缺表":   "DROP TABLE link_receipts",
		"缺索引":  "DROP INDEX link_reverse",
		"错误索引": "DROP INDEX link_reverse;CREATE INDEX link_reverse ON link_edges(source,target)",
		"列变更":  "ALTER TABLE link_history ADD COLUMN incompatible TEXT",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bad.db")
			db, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			taskSQL(t, db, stmt)
			if err = db.Close(); err != nil {
				t.Fatal(err)
			}
			if d, err := Open(path); err == nil {
				d.Close()
				t.Fatal("异常结构被接受")
			} else if !strings.Contains(err.Error(), "跨模块关联数据库结构") {
				t.Fatal(err)
			}
		})
	}
}
