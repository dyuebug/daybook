package knowledge

import (
	"net/http"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestCalendarInstanceGate(t *testing.T) {
	db := testutil.Open(t)
	var id string
	if err := db.QueryRow("SELECT instance_id FROM kb_scope WHERE id=1").Scan(&id); err != nil {
		t.Fatal(err)
	}
	calls := 0
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WithInstance(db, w, r, id, func() {
			if knowledgeGate.TryLock() {
				knowledgeGate.Unlock()
				t.Fatal("业务处理期间未锁定恢复入口")
			}
			calls++
		})
	})
	testutil.Request(t, h, "/api/calendar/relations/link", "{}", 409)
	testutil.Request(t, h, "/api/calendar/relations/link", "{}", 409, "X-KB-Instance", "old")
	testutil.Request(t, h, "/api/calendar/relations/link", "{}", 200, "X-KB-Instance", id)
	if !knowledgeGate.TryLock() {
		t.Fatal("业务返回后未释放读锁")
	}
	defer knowledgeGate.Unlock()
	testutil.Request(t, h, "/api/calendar/relations/link", "{}", 503, "X-KB-Instance", id)
	if calls != 1 {
		t.Fatal("实例无效或恢复期间执行了受保护操作", calls)
	}
}
