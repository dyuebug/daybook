package backend

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func TestLedgerMonthAndFilters(t *testing.T) {
	a := testApp(t)
	api := a.routes()
	const path = "/api/list?kind=ledger&day=2024-02-15"
	entry := Record{Kind: "expense", Date: "2024-02-01", Title: "早餐", Amount: 0.01, Tag: "餐饮"}
	first := testutil.Save(t, a.db, entry)
	entry.Date = "2024-02-29"
	for range 51 {
		testutil.Save(t, a.db, entry)
	}
	for _, r := range []Record{
		{Kind: "expense", Date: "2024-01-31", Tag: "餐饮"},
		{Kind: "expense", Date: "2024-03-01", Tag: "餐饮"},
		{Kind: "expense", Date: "2024-02-29", Tag: "交通"},
		{Kind: "income", Date: "2024-02-29", Tag: "餐饮"},
		{Kind: "water", Date: "2024-02-29", Tag: "餐饮"},
	} {
		r.Title, r.Amount = "其他记录", 1
		testutil.Save(t, a.db, r)
	}
	const filters = "&direction=expense&tag=餐饮"
	for _, tc := range []struct {
		query string
		count int
	}{
		{filters, 51}, {filters + "&offset=50", 2}, {"&offset=50", 4},
		{"&direction=income", 1}, {"&tag=交通", 1}, {filters + "&q=其他", 0},
	} {
		w := testutil.Request(t, api, path+tc.query, "", 200)
		var rows []Record
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || rows == nil || len(rows) != tc.count {
			t.Fatalf("条件 %q 返回 %d 条，预期 %d 条，err=%v", tc.query, len(rows), tc.count, err)
		}
		if tc.count == 2 && (rows[0].Date != "2024-02-29" || rows[1].ID != first.ID) {
			t.Fatalf("月初或月末记录错误 %+v", rows)
		}
	}
	testutil.Request(t, api, path+"&direction=task", "", 400)
	testutil.Request(t, api, "/api/ledger?from=2024-02-29&to=2024-02-01", "", 400)
	testutil.Request(t, api, "/api/ledger?from=2024-01-01&to=2025-01-02", "", 400)
	body := testutil.Request(t, api, "/api/ledger?from=2024-02-01&to=2024-02-29", "", 200).Body
	var summary records.LedgerSummary
	if err := json.Unmarshal(body.Bytes(), &summary); err != nil || summary.Expense != 1.52 || summary.Income != 1 {
		t.Fatalf("汇总须包含全部分页 %+v %v", summary, err)
	}
}

func TestLedgerPairedAccessAndCalendar(t *testing.T) {
	a := testApp(t)
	remote := newApp(a.db, false).routes()
	auth := "Bearer " + storage.Pref(a.db, "pair")
	const path = "/api/ledger?from=2024-02-01&to=2024-02-29"
	const input = `{"kind":"expense","date":"2024-02-29","title":"私人账目","amount":16.25}`
	testutil.Request(t, remote, path, "", 401)
	testutil.Request(t, remote, "/api/save", input, 401)
	w := testutil.Request(t, remote, "/api/save", input, 200, "Authorization", auth)
	var rec Record
	if err := json.Unmarshal(w.Body.Bytes(), &rec); err != nil || rec.ID <= 0 {
		t.Fatalf("配对设备保存失败 %+v %v", rec, err)
	}
	testutil.Save(t, a.db, Record{Kind: "task", Date: rec.Date, Title: "公开待办"})
	testutil.Save(t, a.db, Record{Kind: "income", Date: rec.Date, Title: "私人收入", Amount: 20})
	feed := "/calendar/" + storage.Pref(a.db, "feed") + ".ics"
	ics := testutil.Request(t, remote, feed, "", 200, "X-Daybook", "").Body.String()
	if strings.Count(ics, "BEGIN:VEVENT") != 1 || !strings.Contains(ics, "公开待办") || strings.Contains(ics, "私人") {
		t.Fatal("订阅应排除全部收支事件，并保留普通待办")
	}
	check := func(balance float64) {
		t.Helper()
		body := testutil.Request(t, remote, path, "", 200, "Authorization", auth).Body
		var summary records.LedgerSummary
		if err := json.Unmarshal(body.Bytes(), &summary); err != nil || summary.Balance != balance {
			t.Fatalf("结余应为 %.2f，实际 %+v %v", balance, summary, err)
		}
	}
	check(3.75)
	rec.Amount = 20.01
	update, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, remote, "/api/save", string(update), 200, "Authorization", auth)
	check(-0.01)
	testutil.Request(t, remote, "/api/delete", fmt.Sprintf(`{"id":%d}`, rec.ID), 200, "Authorization", auth)
	check(20)
}

func TestFinancePairedAccess(t *testing.T) {
	a := testApp(t)
	remote := newApp(a.db, false).routes()
	auth := "Bearer " + storage.Pref(a.db, "pair")
	const prefix = "/api/finance/"
	const payment = `{"requestId":"paired-transfer","date":"2024-02-29","type":"transfer","amount":"27.91","accountId":1,"toAccountId":2}`
	testutil.Request(t, remote, prefix+"state", "", 401)
	testutil.Request(t, remote, prefix+"save", payment, 401)
	testutil.Request(t, remote, prefix+"save", payment, 200, "Authorization", auth)
	testutil.Request(t, remote, prefix+"state", "", 200, "Authorization", auth)
	for _, p := range []string{"backup", "export"} {
		testutil.Request(t, remote, prefix+p, "", 400, "Authorization", auth)
	}
	for _, p := range []string{"migrate", "restore-backup", "import/commit", "settings"} {
		testutil.Request(t, remote, prefix+p, `{"confirm":true}`, 400, "Authorization", auth)
	}
}
