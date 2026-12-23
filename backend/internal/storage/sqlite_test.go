package storage

import (
	"database/sql"
	"testing"
)

func TestQueryClosesRows(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	scan := func(rows *sql.Rows, n *int) error { return rows.Scan(n) }
	for _, query := range []string{"SELECT 'invalid' UNION ALL SELECT 1", "SELECT missing FROM prefs"} {
		if _, err := Query(db, query, scan); err == nil {
			t.Errorf("accepted %s", query)
		}
		if db.Stats().InUse != 0 {
			t.Fatal("失败后仍占用连接")
		}
	}
	items, err := Query(db, "SELECT 1 WHERE 0", scan)
	if err != nil || items == nil || len(items) != 0 {
		t.Fatalf("empty query: %#v, %v", items, err)
	}
}
