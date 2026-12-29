package backend

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func TestHomeCaptureReplayScopeAndAccess(t *testing.T) {
	a := testApp(t)
	local := a.routes()
	remote := newApp(a.db, false).routes()
	id := storage.Pref(a.db, "tasks.instance")
	pair := "Bearer " + storage.Pref(a.db, "pair")
	const view = "/api/list?view=home&day=2026-12-29"
	input := fmt.Sprintf(`{"kind":"task","title":"原任务","date":"2026-12-29","requestId":"home-001","instance":%q}`, id)
	testutil.Request(t, remote, view, "", 401)
	testutil.Request(t, remote, "/api/save", input, 401)
	testutil.Request(t, local, view, "", 409, "X-Daybook-Instance", "obsolete")
	testutil.Request(t, local, "/api/save", input, 409, "X-Daybook-Instance", "obsolete")
	testutil.Request(t, local, "/api/save", strings.Replace(input, id, "obsolete", 1), 409)
	a1 := testutil.Request(t, local, "/api/save", input, 200)
	a2 := testutil.Request(t, remote, "/api/save", input, 200, "Authorization", pair, "X-Daybook-Instance", id)
	if a1.Body.String() != a2.Body.String() {
		t.Fatal("重放回执变化")
	}
	testutil.Request(t, local, "/api/save", strings.Replace(input, "原任务", "其他标题", 1), 409)
	testutil.Request(t, local, "/api/save", strings.Replace(input, "2026-12-29", "2026-12-30", 1), 409)
	testutil.Request(t, local, "/api/save", strings.Replace(input, `"kind"`, `"body":"不应丢弃","kind"`, 1), 400)
	var got []Record
	result := testutil.Request(t, remote, view, "", 200, "Authorization", pair, "X-Daybook-Instance", id)
	if err := json.Unmarshal(result.Body.Bytes(), &got); err != nil || len(got) != 1 || got[0].TaskVersion != 1 || got[0].Title != "原任务" {
		t.Fatalf("不符合预期的待办 %v %v", got, err)
	}
}
func TestHomeFinanceVisibility(t *testing.T) {
	a := testApp(t)
	local := a.routes()
	const path = "/api/ledger?view=home&day=2026-12-29"
	testutil.Save(t, a.db, Record{Kind: "expense", Date: "2026-12-29", Amount: 769.25, Title: "合成账目"})
	core := testutil.Request(t, local, "/api/list?view=home&day=2026-12-29", "", 200)
	if strings.Contains(core.Body.String(), "合成账目") || strings.Contains(core.Body.String(), "769.25") {
		t.Fatal("核心响应不应返回收支")
	}
	masked := testutil.Request(t, local, path+"&mask=1", "", 200)
	if strings.Contains(masked.Body.String(), "expense") || strings.Contains(masked.Body.String(), "income") {
		t.Fatal(masked.Body.String())
	}
	sums := testutil.Request(t, local, path, "", 200)
	if !strings.Contains(sums.Body.String(), "769.25") || strings.Contains(sums.Body.String(), "合成账目") {
		t.Fatal(sums.Body.String())
	}

	var settings finance.Settings
	var raw string
	if err := a.db.QueryRow("SELECT settings FROM finance_books WHERE id=1").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		t.Fatal(err)
	}
	settings.Privacy = true
	body, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, local, "/api/finance/settings", string(body), 200)
	before := calendarBookState(t, a)
	masked = testutil.Request(t, local, path+"&mask=0", "", 200)
	if strings.Contains(masked.Body.String(), "expense") || !strings.Contains(masked.Body.String(), `"privacy":true`) || calendarBookState(t, a) != before {
		t.Fatal(masked.Body.String())
	}

	// 与日历回归使用同一隔离夹具，构造缺少迁移标记的旧账状态。
	if _, err := a.db.Exec("ALTER TABLE finance_migrations RENAME TO before_migration"); err != nil {
		t.Fatal(err)
	}
	before = calendarBookState(t, a)
	w := testutil.Request(t, local, path, "", 200)
	if !strings.Contains(w.Body.String(), `"ready":false`) || finance.Ready(a.db) || before != calendarBookState(t, a) {
		t.Fatal(w.Body.String())
	}
	testutil.Request(t, local, "/api/list?view=home&day=2026-12-29", "", 200)
}
