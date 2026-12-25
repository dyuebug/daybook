package finance

import (
	"database/sql"
	"testing"
	"time"
)

func statsPlan(amount, unit, date string, category int64) Schedule {
	return Schedule{
		Name: "固定开销", Start: "2024-01-01", Next: date, Unit: unit, Interval: 1, Mode: "remind", Time: "08:00",
		Transaction:  Transaction{Type: "expense", Title: "固定开销", Time: "08:00", IncludeInBudget: true, IncludeInStats: true, Amount: amount, AccountID: 1, CategoryID: category},
		Subscription: &Subscription{Status: "active", AutoRenew: true, Anchor: date, RemindDays: 2, Version: 1},
	}
}

func insertStatsPlan(t *testing.T, db *sql.DB, p Schedule) int64 {
	t.Helper()
	var id int64
	must(t, db.QueryRow("INSERT INTO finance_schedules(info) VALUES(?) RETURNING id", encode(p)).Scan(&id))
	return id
}

func TestSubscriptionCostsAndCalendar(t *testing.T) {
	db := testDB(t)
	food, shopping := cat(t, db, "餐饮"), cat(t, db, "购物")
	const today = "2024-02-27"
	monthly := statsPlan("10", "month", "2024-02-29", food)
	monthly.Subscription.Anchor = "2024-01-31"
	insertStatsPlan(t, db, monthly)
	insertStatsPlan(t, db, statsPlan("30", "quarter", "2024-03-05", food))
	insertStatsPlan(t, db, statsPlan("120", "year", "2024-02-29", shopping))
	ending := statsPlan("3", "month", "2024-02-28", shopping)
	ending.Subscription.AutoRenew = false
	insertStatsPlan(t, db, ending)
	future := statsPlan("5", "month", "2024-03-01", shopping)
	future.Start = future.Next
	insertStatsPlan(t, db, future)
	for _, status := range []string{"paused", "cancelled", "expired"} {
		p := statsPlan("100", "month", today, food)
		p.Paused, p.Subscription.Status = true, status
		if status == "expired" {
			p.Next = ""
		}
		insertStatsPlan(t, db, p)
	}
	// 普通周期任务不属于订阅。
	monthly.Subscription = nil
	insertStatsPlan(t, db, monthly)
	r, err := subscriptionsAt(db, today)
	must(t, err)
	verify(t, len(r.Items), 8)
	verify(t, r.ActiveCount, 4)
	verify(t, r.Monthly, "33.00")
	verify(t, r.Yearly, "396.00")
	verify(t, r.MonthDue, "130.00")
	verify(t, r.Upcoming, "130.00")
	verify(t, r.YearDue, "400.00")
	verify(t, len(r.Categories), 2)
	verify(t, r.Categories[0], subscriptionCategory{food, "20.00", 60.61})
	verify(t, r.Categories[1], subscriptionCategory{shopping, "13.00", 39.39})
	soon := 0
	for _, item := range r.Items {
		if item.Soon {
			soon++
		}
	}
	verify(t, soon, 3)
	verify(t, subscriptionSoon(ending, "2024-02-25"), false)
	verify(t, subscriptionSoon(ending, "2024-02-28"), true)
	verify(t, subscriptionSoon(ending, "2024-02-29"), false)
	verify(t, r.MonthPaid, "0.00")
	verify(t, r.YearPaid, "0.00")
	verify(t, report(t, db).Expense, "0.00")
}

func TestSubscriptionPlannedAndPaid(t *testing.T) {
	db := testDB(t)
	food := cat(t, db, "餐饮")
	p := statsPlan("10", "month", "2024-04-29", food)
	p.Paused, p.Subscription.Status = true, "paused"
	id := insertStatsPlan(t, db, p)
	add := func(date, status string, tx int64) {
		t.Helper()
		_, err := db.Exec("INSERT INTO finance_schedule_runs(schedule,day,status,tx) VALUES(?,?,?,?)", id, date, status, ref(tx))
		must(t, err)
	}
	payment := func(date, amount string) Transaction {
		t.Helper()
		return book(t, db, Transaction{Type: "expense", AccountID: 1, CategoryID: food, Date: date, Amount: amount})
	}
	add("2023-10-29", "expired:1000", 0)
	add("2023-11-29", "skipped:1000", 0)
	add("2023-12-29", "auto:1000", payment("2024-01-01", "10").ID)
	deleted := payment("2024-01-29", "7")
	add("2024-01-29", "paid:700", deleted.ID)
	must(t, Change(db, deleted.ID, deleted.Version, true))
	add("2024-02-29", "matched:800", payment("2024-03-01", "9").ID)
	add("2024-03-29", subscriptionSnapshot("pending", p.Transaction), 0)
	r, err := subscriptionsAt(db, "2024-03-29")
	must(t, err)
	verify(t, r.MonthDue, "10.00")
	verify(t, r.Upcoming, "10.00")
	verify(t, r.YearDue, "18.00")
	verify(t, r.MonthPaid, "9.00")
	verify(t, r.YearPaid, "19.00")
	verify(t, r.Monthly, "0.00")
	verify(t, len(r.Runs), 6)
	verify(t, r.Runs[1].Status, "matched")
	verify(t, r.Runs[1].Amount, "9.00")
	verify(t, r.Runs[1].PaidDate, "2024-03-01")
	verify(t, r.Runs[2].Status, "removed")
	verify(t, r.Runs[2].PaidDate, "")
}

func TestSubscriptionRoundingAndOldPlan(t *testing.T) {
	db := testDB(t)
	food := cat(t, db, "餐饮")
	quarterly := statsPlan("0.01", "quarter", "1900-01-31", food)
	quarterly.Start = quarterly.Next
	for range 3 {
		insertStatsPlan(t, db, quarterly)
	}
	r, err := subscriptionsAt(db, "2024-01-31")
	must(t, err)
	verify(t, r.Items[0].Monthly, "0.00")
	verify(t, r.Items[0].Yearly, "0.04")
	verify(t, r.Monthly, "0.01")
	verify(t, r.Yearly, "0.12")
	verify(t, r.MonthDue, "0.03")
	verify(t, r.YearDue, "0.12")
	verify(t, r.Upcoming, "0.03")
	verify(t, r.Categories[0].Percent, float64(100))
}

func TestSubscriptionStatsAfterReminder(t *testing.T) {
	db := testDB(t)
	p := statsPlan("12.34", "month", "2024-02-29", cat(t, db, "购物"))
	p.Subscription.Version = 0
	p, err := saveSubscription(db, p)
	must(t, err)
	day := p.Next
	before, err := subscriptionsAt(db, day)
	must(t, err)
	verify(t, before.Upcoming, "12.34")
	verify(t, before.MonthPaid, "0.00")
	verify(t, len(before.Runs), 0)
	ran, err := tick(db, p.ID, time.Date(2024, 2, 29, 9, 0, 0, 0, time.UTC))
	must(t, err)
	verify(t, ran, true)
	pending, err := subscriptionsAt(db, day)
	must(t, err)
	verify(t, pending.Upcoming, "12.34")
	verify(t, pending.MonthDue, "12.34")
	verify(t, pending.Runs[0].Status, "pending")
	verify(t, report(t, db).Expense, "0.00")
	// 调价只影响以后各期，已到期的金额沿用历史快照。
	p = pending.Items[0].Plan
	p.Transaction.Amount = "19.90"
	_, err = saveSubscription(db, p)
	must(t, err)
	must(t, resolveSubscription(db, subscriptionResolution{ID: p.ID, Date: day, Action: "pay"}))
	paid, err := subscriptionsAt(db, day)
	must(t, err)
	verify(t, paid.Monthly, "19.90")
	verify(t, paid.Upcoming, "0.00")
	verify(t, paid.MonthDue, "12.34")
	verify(t, paid.MonthPaid, "12.34")
	verify(t, paid.Runs[0].Status, "paid")
	verify(t, report(t, db).Expense, "12.34")
}
