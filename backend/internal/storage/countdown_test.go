package storage

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestCountdownMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = old.Exec(schema); err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`INSERT INTO records VALUES(92,'count','旧记录','2000-02-29','08:20','历史','旧标签',0,0,0,0,1,123),
		(93,'task','不迁移','2001-01-01','','','',0,0,0,0,0,456)`)
	if err != nil {
		t.Fatal(err)
	}
	if err = old.Close(); err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 3; pass++ {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var categories, meta, yearly int
		err = db.QueryRow(`SELECT (SELECT count(*) FROM countdown_categories),
			(SELECT count(*) FROM countdown_meta),
			(SELECT count(*) FROM records JOIN countdown_meta ON id=record_id WHERE id=92 AND date='2000-02-29'
			 AND time='08:20' AND remind=1 AND title='旧记录' AND body='历史' AND tag='旧标签' AND updated=123
			 AND created=0 AND repeat_type='yearly')`).Scan(&categories, &meta, &yearly)
		if err != nil || categories != []int{7, 7, 0}[pass] || meta != 1 || yearly != min(pass, 1) {
			t.Fatalf("启动 %d: 分类=%d 扩展=%d 重复=%d %v", pass, categories, meta, yearly, err)
		}
		switch pass {
		case 0:
			_, err = db.Exec("UPDATE countdown_categories SET name='重命名' WHERE name='生活'; UPDATE countdown_meta SET repeat_type='yearly' WHERE record_id=92")
		case 1:
			var n int
			if err = db.QueryRow("SELECT count(*) FROM countdown_categories WHERE name='重命名'").Scan(&n); err != nil || n != 1 {
				t.Fatalf("分类改名丢失 %v", err)
			}
			_, err = db.Exec("DELETE FROM countdown_categories")
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCountdownMigrationWithMissingSeedFlag(t *testing.T) {
	path := filepath.Join(t.TempDir(), "restored.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟恢复时仅缺少偏好标记，已改名、已删除的分类需保持原样。
	if _, err := db.Exec(`UPDATE countdown_categories SET name='自定义' WHERE name='生活';
		DELETE FROM countdown_categories WHERE name='工作';
		DELETE FROM prefs WHERE key='countdown.seeded'`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var total, defaults, renamed int
	err = db.QueryRow(`SELECT count(*),sum(name IN ('生活','工作')),sum(name='自定义') FROM countdown_categories`).
		Scan(&total, &defaults, &renamed)
	if err != nil || total != 6 || defaults != 0 || renamed != 1 || Pref(db, "countdown.seeded") != "1" {
		t.Fatalf("恢复分类失败 %d %d %d %v", total, defaults, renamed, err)
	}
}

func TestCountdownMigrationRollback(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(schema + `
		INSERT INTO records VALUES(42,'count','旧记录','2020-02-29','','','',0,0,0,0,0,123);
		CREATE TEMP TRIGGER interrupt_seed BEFORE INSERT ON prefs WHEN NEW.key='countdown.seeded'
		BEGIN SELECT RAISE(ABORT,'test'); END;`); err != nil {
		t.Fatal(err)
	}
	if err := initRecordMetadata(db); err == nil {
		t.Fatal("未模拟出初始化失败")
	}
	var tables, rows int
	err = db.QueryRow(`SELECT count(*), (SELECT count(*) FROM records WHERE id=42 AND title='旧记录')
		FROM sqlite_master WHERE name IN ('countdown_categories','countdown_meta','note_meta')`).Scan(&tables, &rows)
	if err != nil || tables != 0 || rows != 1 {
		t.Fatalf("迁移失败后有残留表或旧数据丢失: %d %d %v", tables, rows, err)
	}
	if _, err := db.Exec("DROP TRIGGER interrupt_seed"); err != nil {
		t.Fatal(err)
	}
	if err := initRecordMetadata(db); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM countdown_meta WHERE record_id=42").Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("重试迁移未回填原始编号: %d %v", rows, err)
	}
}
