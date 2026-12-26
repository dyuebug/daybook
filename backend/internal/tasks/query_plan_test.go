package tasks

import (
	"database/sql"
	"strings"
	"testing"

	"daybook/backend/internal/storage"
)

// 使用与应用相同的 SQLite 驱动和查询生成器，检查大列表不会扫描共享记录表。
func TestTaskQueryPlan(t *testing.T) {
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<10000)
 INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
 SELECT 'task','示例',date('2024-01-01','+'||(i%365)||' days'),'','','tag'||(i%100),0,0,0,i%2,0,i FROM seq;
 INSERT INTO task_lists(id,name) VALUES(2,'工作');
 UPDATE task_meta SET list_id=2 WHERE record_id%30=0;
 ANALYZE;`)
	if err != nil {
		t.Fatal(err)
	}
	parent := int64(1)
	for _, test := range []struct {
		name   string
		filter Filter
	}{
		{"default", Filter{}}, {"list", Filter{ListID: 2}}, {"status", Filter{Status: Done}},
		{"parent", Filter{ParentID: &parent}}, {"tag", Filter{TagID: 5}},
		{"date", Filter{DueFrom: "2024-02-01", DueUntil: "2024-02-08"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			q, args, err := test.filter.query()
			if err != nil {
				t.Fatal(err)
			}
			plan, err := storage.Query(db, "EXPLAIN QUERY PLAN "+q, func(rows *sql.Rows, detail *string) error {
				var a, b, c int
				return rows.Scan(&a, &b, &c, detail)
			}, args...)
			if err != nil {
				t.Fatal(err)
			}
			t.Log(strings.Join(plan, " | "))
			for _, step := range plan {
				if strings.HasPrefix(step, "SCAN r ") || step == "SCAN r" || step == "SCAN l" {
					t.Errorf("意外的全表扫描: %s", step)
				}
				if (test.name == "default" || test.name == "list") && strings.Contains(step, "TEMP B-TREE") {
					t.Errorf("手动排序未使用有序索引: %s", step)
				}
			}
		})
	}
}
