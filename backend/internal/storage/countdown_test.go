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
