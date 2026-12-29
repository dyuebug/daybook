package finance

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"testing"
)

func calendarEntries(t *testing.T, db *sql.DB, from, until string, show bool) map[string]CalendarEntry {
	t.Helper()
	tx, err := db.Begin()
	must(t, err)
	defer tx.Rollback()
	var before, after int64
	must(t, tx.QueryRow("SELECT total_changes()").Scan(&before))
	entries, err := Calendar(context.Background(), tx, from, until, show)
	must(t, err)
	must(t, tx.QueryRow("SELECT total_changes()").Scan(&after))
	verify(t, after, before)
	out := make(map[string]CalendarEntry)
	for _, e := range entries {
		key := e.Kind + "/" + e.ID + "/" + e.Day
		if _, duplicate := out[key]; duplicate || e.Day < from || e.Day >= until {
			t.Fatalf("重复或越界条目 %s", key)
		}
		if !show && (e.Amount != "" || e.Income != "" || e.Expense != "") {
			t.Fatalf("隐藏模式泄露金额 %v", e)
		}
		out[key] = e
	}
	return out
}

func TestCalendarFinanceTotals(t *testing.T) {
	db := testDB(t)
	c := cat(t, db, "早餐")
	meal := book(t, db, Transaction{Type: "expense", Amount: "29.81", AccountID: 1, CategoryID: c})
	book(t, db, Transaction{Type: "refund", Amount: "21.54", OriginalTransactionID: meal.ID, Date: "2024-03-01"})
	book(t, db, Transaction{Type: "income", Amount: "100", AccountID: 1, CategoryID: cat(t, db, "工资")})
	book(t, db, Transaction{Type: "transfer", Amount: "50", Fee: "0.13", AccountID: 1, ToAccountID: 2})
	_, err := Save(db, Transaction{Type: "expense", Amount: "27", Date: meal.Date, AccountID: 1, CategoryID: c, RequestID: "excluded"}, "test")
	must(t, err)
	deleted := book(t, db, Transaction{Type: "expense", Amount: "123", AccountID: 1, CategoryID: c})
	must(t, Change(db, deleted.ID, deleted.Version, true))
	loan := book(t, db, Transaction{Type: "borrow", Amount: "100", Party: "甲", AccountID: 1, DueDate: "2024-03-01"})
	lent := book(t, db, Transaction{Type: "lend", Amount: "60", Party: "乙", AccountID: 1, DueDate: "2024-03-01"})
	book(t, db, Transaction{Type: "repay", Amount: "50", Interest: "1.20", AccountID: 1, LoanID: loan.ID})
	book(t, db, Transaction{Type: "collect", Amount: "20", Interest: "2.34", AccountID: 1, LoanID: lent.ID})
	read := func(show bool) map[string]CalendarEntry { return calendarEntries(t, db, meal.Date, "2024-03-02", show) }
	rows := read(true)
	verify(t, len(rows), 4)
	first := rows["daily/2024-02-29/2024-02-29"]
	r := report(t, db)
	verify(t, first.Count, 5)
	verify(t, first.Income, r.Income)
	verify(t, first.Expense, r.Expense)
	verify(t, rows["daily/2024-03-01/2024-03-01"].Expense, "-21.54")
	verify(t, rows[fmt.Sprintf("repay/%d/2024-03-01", loan.ID)].Amount, "50.00")
	verify(t, rows[fmt.Sprintf("collect/%d/2024-03-01", lent.ID)].Amount, "40.00")
	book(t, db, Transaction{Type: "repay", Amount: "50", AccountID: 1, LoanID: loan.ID, RequestID: "paid-after-due", Date: "2024-03-07"})
	verify(t, len(read(true)), 3)
	hidden := read(false)
	cfg, err := settings(db)
	must(t, err)
	cfg.Privacy = true
	must(t, write(db, func(tx *sql.Tx) error { return saveSettings(tx, cfg) }))
	if len(hidden) != 3 || !maps.Equal(hidden, read(true)) {
		t.Fatal("账本隐私模式未生效")
	}
}

func TestCalendarFinancePlans(t *testing.T) {
	db := testDB(t)
	p := newSubscription(t, db, "remind", "2024-01-31")
	// 已生成的待确认保留当期快照，之后调价只影响未来。使用真实调度器准备历史。
	must(t, RunDue(db, subDate("2024-01-31")))
	state, err := GetState(db)
	must(t, err)
	p = state.Schedules[0]
	p.Transaction.Amount = "30.05"
	p, err = saveSubscription(db, p)
	must(t, err)
	ending := statsPlan("10", "month", "2024-02-28", cat(t, db, "餐饮"))
	ending.Subscription.AutoRenew = false
	insertStatsPlan(t, db, ending)
	for _, status := range []string{"paused", "cancelled", "expired"} {
		ending.Subscription.Status, ending.Paused = status, true
		if status == "expired" {
			ending.Next = ""
		}
		insertStatsPlan(t, db, ending)
	}
	plan := Schedule{Name: "工资", Unit: "month", Interval: 1, Start: "1900-01-31", End: "2024-02-29", Time: "08:00", Mode: "auto",
		Transaction: Transaction{Type: "income", Amount: "100", AccountID: 1, CategoryID: cat(t, db, "工资"), IncludeInStats: true}}
	must(t, write(db, func(tx *sql.Tx) error { return saveSchedule(tx, plan) }))
	read := func(show bool) map[string]CalendarEntry {
		return calendarEntries(t, db, "2024-01-31", "2024-04-01", show)
	}
	got := read(true)
	verify(t, len(got), 5)
	verify(t, len(read(false)), 5)
	if !maps.Equal(got, read(true)) {
		t.Fatal("只读投影不应推进计划游标")
	}
	for d, amount := range map[string]string{"2024-01-31": "20.00", "2024-02-29": "30.05", "2024-03-31": "30.05"} {
		row := got[fmt.Sprintf("subscription/%d/%s", p.ID, d)]
		verify(t, row.Amount, amount)
		verify(t, row.Version, p.Subscription.Version)
	}
	for _, row := range got {
		if row.Kind == "schedule" {
			verify(t, row.Amount, "100.00")
			if row.Day != "2024-01-31" && row.Day != "2024-02-29" {
				t.Fatal(row)
			}
		}
	}
	must(t, resolveSubscription(db, subscriptionResolution{ID: p.ID, Date: "2024-01-31", Action: "pay", PaidDate: "2024-02-01"}))
	paid := read(true)
	verify(t, len(paid), 5)
	verify(t, paid["daily/2024-02-01/2024-02-01"].Expense, "20.00")
	if _, ok := paid[fmt.Sprintf("subscription/%d/2024-01-31", p.ID)]; ok {
		t.Fatal("已付款仍展示待确认")
	}
}

func TestCalendarFinanceGoalAndCancellation(t *testing.T) {
	db, p, day := goalFixture(t)
	g, err := saveGoal(db, p)
	must(t, err)
	read := func(show bool) map[string]CalendarEntry { return calendarEntries(t, db, p.Due, "2031-01-01", show) }
	verify(t, len(read(false)), 1)
	row := read(true)[fmt.Sprintf("goal/%d/%s", g.ID, g.Due)]
	verify(t, row.Amount, g.Remaining)
	verify(t, row.Version, g.Version)
	_, err = moveSaving(db, savingMove{ID: g.ID, Version: g.Version, Kind: "deposit", Amount: "30", Date: day, AccountID: g.AccountID, RequestID: "completed"})
	must(t, err)
	verify(t, len(read(true)), 0)
	tx, err := db.Begin()
	must(t, err)
	defer tx.Rollback()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Calendar(ctx, tx, p.Due, "2031-01-01", true)
	verify(t, err, context.Canceled)
	_, err = Calendar(context.Background(), tx, p.Due, p.Due, true)
	verify(t, err, invalid)
}

func TestCalendarFinancePlanSkip(t *testing.T) {
	for _, unit := range []string{"day", "week", "month", "quarter", "year"} {
		for _, step := range []int64{1, 3, 11} {
			for _, from := range []string{"2024-02-28", "2024-02-29", "2024-03-01", "2025-02-28", "2025-03-31"} {
				s := Schedule{Unit: unit, Interval: step, Start: "2020-01-31", Next: "2020-01-31"}
				got := calendarFirst(s, from)
				for s.Next < from {
					s.Next = advance(s)
				}
				verify(t, got, s.Next)
			}
		}
	}
}
