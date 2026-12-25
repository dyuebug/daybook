package finance

import (
	"database/sql"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newSubscription(t *testing.T, db *sql.DB, mode, next string) Schedule {
	t.Helper()
	p, err := saveSubscription(db, Schedule{Name: "云服务", Mode: mode, Next: next, Start: "2023-01-12", Unit: "month", Time: "08:00",
		Transaction:  Transaction{AccountID: 1, CategoryID: cat(t, db, "购物"), Amount: "20", Note: "年度优惠"},
		Subscription: &Subscription{AutoRenew: true, RemindDays: 2}})
	must(t, err)
	return p
}

func subscriptionCSV(db *sql.DB, path, name, request string, separate bool) (imported, error) {
	data := importData{Name: "x.csv", RequestID: request, Separate: map[int]bool{2: separate}, Data: encoded([]byte("日期,时间,类型,金额,事项,账户,分类\n2024-02-29,12:34,支出,20," + name + ",现金,购物\n"))}
	return importHTTP(db, httptest.NewRequest("POST", "/api/finance/import/"+path, strings.NewReader(encode(data))))
}

func subDate(day string) time.Time {
	d, _ := time.ParseInLocation(time.DateOnly, day, time.Local)
	return d.Add(12 * time.Hour)
}

func TestSubscriptionDoubleEntry(t *testing.T) {
	for _, order := range []string{"auto-first", "import-first", "remind-first", "concurrent"} {
		t.Run(order, func(t *testing.T) {
			db := testDB(t)
			mode := "auto"
			if order == "remind-first" {
				mode = "remind"
			}
			p := newSubscription(t, db, mode, "2024-02-29")
			tickDue := func() error { return RunDue(db, subDate(p.Next)) }
			preview, err := subscriptionCSV(db, "preview", p.Name, "batch", false)
			must(t, err)
			verify(t, preview.Rows[0].Duplicate, false)
			if order == "auto-first" || order == "remind-first" {
				must(t, tickDue())
			}
			done := make(chan error, 1)
			if order == "concurrent" {
				go func() { done <- tickDue() }()
			}
			out, err := subscriptionCSV(db, "commit", p.Name, "batch", false)
			must(t, err)
			if order == "concurrent" {
				must(t, <-done)
			}
			for range 2 {
				must(t, tickDue())
			}
			r, err := subscriptionsAt(db, p.Next)
			must(t, err)
			verify(t, len(r.Runs), 1)
			verify(t, r.MonthPaid, "20.00")
			bills := report(t, db)
			verify(t, len(bills.Items), 1)
			verify(t, bills.Expense, "20.00")
			tx := bills.Items[0]
			verify(t, tx.ID, r.Runs[0].TransactionID)
			verify(t, tx.SubscriptionID, p.ID)
			state, err := StateAt(db, subDate(p.Next))
			must(t, err)
			insight, err := Analyze(db, state, InsightQuery{Kind: "fixed", From: "2024-02-01", To: p.Next})
			must(t, err)
			verify(t, len(insight.Rows), 1)
			verify(t, insight.Metrics[0].Value, r.MonthPaid)
			if order == "auto-first" || order == "concurrent" && out.Skipped == 1 {
				verify(t, out.Skipped, int64(1))
				verify(t, tx.Source, "schedule")
				check, err := subscriptionCSV(db, "preview", "云厂商", "b", false)
				must(t, err)
				verify(t, check.Rows[0].Conflict, true)
				verify(t, check.Rows[0].Duplicate, true)
				other, err := subscriptionCSV(db, "commit", "云厂商", "b", true)
				must(t, err)
				verify(t, other.Count, int64(1))
				verify(t, report(t, db).Expense, "40.00")
				return
			}
			verify(t, out.Count, int64(1))
			verify(t, tx.Source, "import")
			verify(t, r.Runs[0].Status, "matched")
			must(t, undoBatch(db, 1))
			must(t, tickDue())
			r, err = subscriptionsAt(db, p.Next)
			must(t, err)
			verify(t, r.MonthPaid, "0.00")
			verify(t, r.Runs[0].Status, "removed")
			verify(t, report(t, db).Expense, "0.00")
		})
	}
}

func TestSubscriptionAmbiguousAndConfirm(t *testing.T) {
	db := testDB(t)
	p := newSubscription(t, db, "auto", "2024-02-29")
	_, err := subscriptionCSV(db, "commit", "云厂商", "a", false)
	must(t, err)
	must(t, RunDue(db, subDate(p.Next)))
	q := subscriptionResolution{ID: p.ID, Date: p.Next, Action: "pay"}
	if err := resolveSubscription(db, q); err == nil || !strings.Contains(err.Error(), "#1") {
		t.Fatal(err)
	}
	q.TransactionID = 1
	must(t, resolveSubscription(db, q))
	verify(t, resolveSubscription(db, q), subscriptionChanged)
	verify(t, report(t, db).Expense, "20.00")
	r, err := subscriptionsAt(db, p.Next)
	must(t, err)
	p = r.Items[0].Plan
	p.Mode = "remind"
	_, err = saveSubscription(db, p)
	must(t, err)
	must(t, RunDue(db, subDate("2024-03-29")))
	q.Date = "2024-03-29"
	if resolveSubscription(db, q) == nil {
		t.Fatal("一笔付款关联了多期")
	}
}

func TestSubscriptionLifecycle(t *testing.T) {
	db := testDB(t)
	p := newSubscription(t, db, "remind", "2024-01-31")
	s, err := StateAt(db, subDate("2024-01-29"))
	must(t, err)
	verify(t, strings.Contains(strings.Join(s.Alerts, "|"), "云服务 · 2024-01-31 预计扣费"), true)
	must(t, RunDue(db, subDate("2024-02-29")))
	_, err = saveSubscription(db, p)
	verify(t, err, subscriptionChanged)
	r, err := subscriptionsAt(db, "2024-02-29")
	must(t, err)
	verify(t, len(r.Runs), 2)
	verify(t, r.Runs[0].Date, "2024-02-29")
	verify(t, r.Runs[0].AccountID, int64(1))
	p = r.Items[0].Plan
	verify(t, p.Next, "2024-03-31")
	must(t, resolveSubscription(db, subscriptionResolution{ID: p.ID, Date: "2024-01-31", Action: "skip"}))
	p.Subscription.Status = "paused"
	p, err = saveSubscription(db, p)
	must(t, err)
	must(t, RunDue(db, subDate("2024-03-31")))
	p.Subscription.Status = "active"
	if _, err = saveSubscription(db, p); err == nil {
		t.Fatal("恢复后补记了暂停期间的支出")
	}
	p.Next = "2099-03-31"
	p.Subscription.AutoRenew = false
	p.Mode = "auto"
	p, err = saveSubscription(db, p)
	must(t, err)
	verify(t, p.Mode, "remind")
	must(t, RunDue(db, subDate(p.Next)))
	r, err = subscriptionsAt(db, p.Next)
	must(t, err)
	verify(t, len(r.Runs), 3)
	verify(t, r.Items[0].Plan.Subscription.Status, "expired")
	verify(t, r.Runs[0].Status, "expired")
	verify(t, r.Runs[2].Status, "skipped")
	verify(t, r.YearPaid, "0.00")
}

func TestSubscriptionBackupAndMerge(t *testing.T) {
	db := testDB(t)
	p := newSubscription(t, db, "remind", "2024-02-29")
	must(t, RunDue(db, subDate(p.Next)))
	to := cat(t, db, "餐饮")
	must(t, write(db, func(tx *sql.Tx) error { return merge(tx, p.Transaction.CategoryID, to) }))
	take := func() string {
		w := httptest.NewRecorder()
		must(t, backup(db, w))
		return encoded(w.Body.Bytes())
	}
	good := take()
	_, err := db.Exec("UPDATE finance_schedule_runs SET status='pending:2000:invalid'")
	must(t, err)
	bad := take()
	must(t, restore(db, good))
	result := make(chan error, 2)
	for range 2 {
		go func() {
			result <- resolveSubscription(db, subscriptionResolution{ID: p.ID, Date: p.Next, Action: "pay"})
		}()
	}
	a, b := <-result, <-result
	if (a == nil) == (b == nil) {
		t.Fatalf("并发确认 %v %v", a, b)
	}
	must(t, restore(db, take()))
	verify(t, restore(db, bad), badBackup)
	r := report(t, db)
	verify(t, r.Expense, "20.00")
	verify(t, r.Items[0].CategoryID, to)
	verify(t, r.Items[0].Note, "年度优惠")
}

func TestSubscriptionPlanIsolation(t *testing.T) {
	db := testDB(t)
	p := newSubscription(t, db, "auto", "2024-02-29")
	v := p
	v.Subscription = nil
	save := func() error { return write(db, func(tx *sql.Tx) error { return saveSchedule(tx, v) }) }
	verify(t, save(), invalid)
	v.Start, v.ID = p.Next, 0
	if save() == nil {
		t.Fatal("普通周期重复记账")
	}
	p.Transaction.Type = "income"
	if _, err := saveSubscription(db, p); err == nil {
		t.Fatal("订阅不应接受收入")
	}
}
