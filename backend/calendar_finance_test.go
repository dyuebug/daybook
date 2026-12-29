package backend

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/testutil"
)

// 直接对照业务表，避免为了核对测试结果再走可能执行到期计划的财务入口。
type calendarBookSnapshot struct {
	transactions, entries, runs, changes int64
	schedules                            string
}

func calendarBookState(t *testing.T, a *App) calendarBookSnapshot {
	t.Helper()
	var s calendarBookSnapshot
	err := a.db.QueryRow(`SELECT (SELECT count(*) FROM finance_transactions),
		(SELECT count(*) FROM finance_entries), (SELECT count(*) FROM finance_schedule_runs),
		(SELECT json_group_array(info) FROM (SELECT info FROM finance_schedules ORDER BY id)), total_changes()`).
		Scan(&s.transactions, &s.entries, &s.runs, &s.schedules, &s.changes)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCalendarFinanceSummaryUnavailable(t *testing.T) {
	a := testApp(t)
	local, _ := calendarClients(t, a)
	if _, err := a.db.Exec("ALTER TABLE finance_migrations RENAME TO before_migration"); err != nil {
		t.Fatal(err)
	}
	before := calendarBookState(t, a)
	for _, path := range []string{"range?from=2024-02-29&until=2024-03-01", "density?year=2024"} {
		page := local.request(path+"&sources=financeSummary,event", nil, 200)
		checkCalendarFields(t, page, calendarJSON{"complete": false})
		checkCalendarFields(t, page["layers"].(calendarJSON), calendarJSON{"financeSummary": "unavailable", "event": "ok"})
	}
	if finance.Ready(a.db) || calendarBookState(t, a) != before {
		t.Fatal("未迁移的账本被写入")
	}
}

func TestCalendarFinanceReadOnly(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	const date = "2024-02-29"
	const path = "range?from=" + date + "&until=2024-03-01&zone=Pacific%2FHonolulu"
	const query = path + "&sources=financeSummary"
	const density = "density?year=2024&zone=UTC&sources=financeSummary"
	post := func(path string, payload any) calendarJSON {
		t.Helper()
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		w := testutil.Request(t, local.handler, "/api/finance/"+path, string(data), 200)
		var result calendarJSON
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	category := func(name string) int64 {
		t.Helper()
		var id int64
		if err := a.db.QueryRow("SELECT id FROM finance_categories WHERE name=?", name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	income := finance.Transaction{RequestID: "income", Type: "income", Amount: "9456.78", Date: date, Time: "00:01", AccountID: 1,
		CategoryID: category("工资"), IncludeInStats: true, Title: "私密收入", Note: "私密备注"}
	expense := finance.Transaction{RequestID: "expense", Type: "expense", Amount: "654.32", Date: date, Time: "23:59", AccountID: 1,
		CategoryID: category("餐饮"), IncludeInStats: true, Merchant: "私密商家"}
	post("save", income)
	savedExpense := post("save", expense)
	for _, kind := range []string{"borrow", "lend"} {
		post("save", finance.Transaction{RequestID: kind, Type: kind, Amount: "783.41", AccountID: 1,
			Date: "2024-02-01", DueDate: date, Party: "私密对象"})
	}
	post("savings/save", calendarJSON{"name": "私密目标", "target": "8765.43", "start": "2024-01-01", "due": date, "requestId": "goal"})
	s := finance.Schedule{Name: "私密计划", Transaction: expense, Unit: "year", Interval: 1, Start: date, Time: "02:00", Mode: "auto"}
	post("schedule/save", s)
	s.Name, s.Paused = "私密暂停计划", true
	post("schedule/save", s)
	s.Name, s.Paused, s.Next = "私密订阅", false, date
	s.Subscription = &finance.Subscription{AutoRenew: true}
	post("subscriptions/save", s)

	before := calendarBookState(t, a)
	if before.transactions != 4 || before.entries != 4 || before.runs != 0 || strings.Count(before.schedules, "私密计划") != 1 {
		t.Fatal("未正确建立待执行计划与实际分录", before)
	}
	calendarRows(t, local.request(path, nil, 200), "items", 0)
	local.request(query+",finance", nil, 400)
	local.request(query+"&showAmounts=true", nil, 400)
	local.request(query+"&showAmounts=0&showAmounts=1", nil, 400)
	local.request(density+"&showAmounts=1", nil, 400)
	testutil.Request(t, paired.handler, "/api/calendar/"+query, "", 401)
	testutil.Request(t, paired.handler, "/api/calendar/"+density, "", 401)
	paired.request(query+"&instance=old", nil, 409)

	checkPrivacy := func(page calendarJSON, visible bool) {
		t.Helper()
		data, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		forbidden := []string{"私密"}
		if !visible {
			forbidden = append(forbidden, `"income"`, `"expense"`, `"amount"`, "9456.78", "654.32", "783.41", "8765.43")
		}
		for _, value := range forbidden {
			if strings.Contains(string(data), value) {
				t.Fatalf("日历泄露财务信息 %s: %s", value, data)
			}
		}
	}
	search := calendarJSON{"from": date, "until": "2024-03-01", "sources": "financeSummary"}
	for _, client := range []calendarClient{local, paired} {
		hits := client.request("search", search, 200)
		calendarRows(t, hits, "results", 6)
		checkPrivacy(hits, false)
	}
	search["keyword"] = "私密"
	calendarRows(t, local.request("search", search, 200), "results", 0)
	search["showAmounts"] = true
	local.request("search", search, 400)
	amounts := map[string]string{"daily": "", "schedule": "654.32", "subscription": "654.32", "repay": "783.41", "collect": "783.41", "goal": "8765.43"}
	for _, tc := range []struct {
		c       calendarClient
		option  string
		visible bool
	}{
		{local, "", false}, {local, "&showAmounts=0", false}, {local, "&showAmounts=1", true}, {paired, "&showAmounts=1", false},
	} {
		page := tc.c.request(query+tc.option, nil, 200)
		checkPrivacy(page, tc.visible)
		checkCalendarFields(t, page["layers"].(calendarJSON), calendarJSON{"financeSummary": "ok"})
		seen := map[string]bool{}
		for _, item := range calendarRows(t, page, "items", len(amounts)) {
			detail := item["finance"].(calendarJSON)
			kind := detail["kind"].(string)
			amount, ok := amounts[kind]
			if !ok || seen[kind] {
				t.Fatal("意外或重复的财务投影", item)
			}
			seen[kind] = true
			timeKind := "planned"
			if kind == "daily" {
				timeKind = "business"
				checkCalendarFields(t, detail, calendarJSON{"count": 2.0})
				if tc.visible {
					checkCalendarFields(t, detail, calendarJSON{"income": income.Amount, "expense": expense.Amount})
				}
			} else if tc.visible {
				checkCalendarFields(t, detail, calendarJSON{"amount": amount})
			}
			key := fmt.Sprintf("financeSummary:%s:%v:%s", kind, item["sourceId"], date)
			checkCalendarFields(t, item, calendarJSON{"source": "financeSummary", "startDate": date, "occurrenceId": date, "allDay": true, "timeKind": timeKind, "key": key})
			checkCalendarFields(t, item["navigation"].(calendarJSON), calendarJSON{"kind": "ledger"})
			checkCalendarFields(t, item["capabilities"].(calendarJSON), calendarJSON{"view": true, "openSource": true, "edit": false, "delete": false, "move": false, "resize": false})
		}
	}
	for _, c := range []calendarClient{local, paired} {
		page := c.request(density, nil, 200)
		checkPrivacy(page, false)
		if days := page["days"].(calendarJSON); len(days) != 1 || days[date] != 6.0 || page["items"] != nil {
			t.Fatal("年密度与范围不一致", page)
		}
	}
	if after := calendarBookState(t, a); after != before {
		t.Fatalf("读取财务投影改变了账本: %+v -> %+v", before, after)
	}

	post("delete", calendarJSON{"id": savedExpense["id"], "version": savedExpense["version"]})
	var daily calendarJSON
	for _, item := range calendarRows(t, local.request(query+"&showAmounts=1", nil, 200), "items", 6) {
		if detail := item["finance"].(calendarJSON); detail["kind"] == "daily" {
			daily = detail
		}
	}
	checkCalendarFields(t, daily, calendarJSON{"count": 1.0, "income": income.Amount, "expense": "0.00"})

	var settings finance.Settings
	var raw string
	if err := a.db.QueryRow("SELECT settings FROM finance_books WHERE id=1").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		t.Fatal(err)
	}
	settings.Privacy = true
	post("settings", settings)
	masked := local.request(query+"&showAmounts=1", nil, 200)
	calendarRows(t, masked, "items", 6)
	checkPrivacy(masked, false)
}
