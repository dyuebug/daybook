package finance

import (
	"database/sql"
	"sync"
	"testing"
	"time"
)

func TestAtomicEditDeleteRestore(t *testing.T) {
	db := testDB(t)
	v := Transaction{Type: "expense", Amount: "0.10", Date: "2024-02-28", AccountID: 1, CategoryID: cat(t, db, "早餐"), RequestID: "once", IncludeInStats: true, IncludeInBudget: true}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := Save(db, v, "test"); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	r := report(t, db)
	verify(t, len(r.Items), 1)
	verify(t, r.Expense, "0.10")
	old := r.Items[0]
	v = old
	v.AccountID = 2
	v.Amount = "0.29"
	v = book(t, db, v)
	if _, e := Save(db, old, "test"); e == nil {
		t.Fatal("同一版本被重复编辑")
	}
	r = report(t, db)
	verify(t, r.Accounts[0].Balance, "0.00")
	verify(t, r.Accounts[1].Balance, "-0.29")
	for range 2 {
		must(t, Change(db, v.ID, v.Version, true))
	}
	verify(t, report(t, db).Net, "0.00")
	for range 2 {
		must(t, Change(db, v.ID, v.Version+1, false))
	}
	verify(t, report(t, db).Net, "-0.29")
	_, e := db.Exec("CREATE TRIGGER fail_second BEFORE INSERT ON finance_entries WHEN NEW.account=3 BEGIN SELECT RAISE(ABORT,'test');END")
	must(t, e)
	v = Transaction{Type: "transfer", Amount: "100", Fee: "0.01", AccountID: 2, ToAccountID: 3, RequestID: "fail", Date: "2024-02-29"}
	if _, e = Save(db, v, "test"); e == nil {
		t.Fatal("预期第二条变动失败")
	}
	r = report(t, db)
	verify(t, r.Net, "-0.29")
	verify(t, len(r.Items), 1)
	v.ToAccountID = 2
	if _, e = Save(db, v, "test"); e == nil {
		t.Fatal("同账户转账")
	}
	v.ToAccountID = 4
	book(t, db, v)
	verify(t, report(t, db).Expense, "0.30")
	for _, bad := range []string{"1.001", "1.2.3", "1e5", "NaN", "-", "1."} {
		if _, e = ParseMoney(bad); e == nil {
			t.Fatal(bad)
		}
	}
}

func TestRefundBudgetAndCalibration(t *testing.T) {
	db := testDB(t)
	food := cat(t, db, "餐饮")
	must(t, write(db, func(tx *sql.Tx) error {
		return saveBudget(tx, Budget{Name: "餐费", From: "2024-02-01", To: "2024-02-29", Kind: "category", CategoryID: food, Threshold: 80, Amount: "100"})
	}))
	v := book(t, db, Transaction{Type: "expense", AccountID: 1, Amount: "100", CategoryID: cat(t, db, "午餐"), Date: "2024-02-01"})
	book(t, db, Transaction{Type: "refund", Amount: "20", OriginalTransactionID: v.ID})
	other := Transaction{Type: "expense", AccountID: 1, Amount: "15", CategoryID: food, Date: "2024-02-20", RequestID: "excluded"}
	_, e := Save(db, other, "test")
	must(t, e)
	s, e := StateAt(db, time.Date(2024, 2, 29, 12, 0, 0, 0, time.Local))
	must(t, e)
	verify(t, s.Budgets[0].Used, "80.00")
	verify(t, len(s.Alerts), 1)
	book(t, db, Transaction{Type: "refund", Amount: "80", OriginalTransactionID: v.ID, Date: "2024-03-01"})
	r, e := Report(db, "2024-03-01", "2024-03-31")
	must(t, e)
	verify(t, r.Expense, "-80.00")
	verify(t, r.Income, "0.00")
	if _, e = Save(db, Transaction{Type: "refund", Amount: "0.01", OriginalTransactionID: v.ID, Date: "2024-03-02", RequestID: "over"}, "test"); e == nil {
		t.Fatal("超额退款")
	}
	if Change(db, v.ID, v.Version, true) == nil {
		t.Fatal("删除有关联的原单")
	}
	for range 2 {
		_, e = adjust(db, adjustment{AccountID: 1, Amount: "0", Date: "2024-02-02", RequestID: "reset"})
		must(t, e)
	}
	r = report(t, db)
	verify(t, r.Accounts[0].Balance, "5.00")
	verify(t, r.Expense, "80.00")
	v.CategoryID = cat(t, db, "交通")
	book(t, db, v)
	s, e = GetState(db)
	must(t, e)
	verify(t, s.Budgets[0].Used, "0.00")
}
func TestLoansAndInterest(t *testing.T) {
	db := testDB(t)
	loan := book(t, db, Transaction{Type: "borrow", AccountID: 1, Party: "甲", Amount: "100"})
	lent := book(t, db, Transaction{Type: "lend", AccountID: 1, Party: "乙", Amount: "60"})
	r := report(t, db)
	verify(t, r.Assets, "100.00")
	verify(t, r.Liabilities, "100.00")
	verify(t, r.Net, "0.00")
	verify(t, r.Income, "0.00")
	verify(t, r.Expense, "0.00")
	book(t, db, Transaction{Type: "repay", AccountID: 1, LoanID: loan.ID, Amount: "30", Interest: "1.23"})
	book(t, db, Transaction{Type: "collect", AccountID: 1, LoanID: lent.ID, Amount: "60", Interest: "2.34"})
	r = report(t, db)
	verify(t, r.Net, "1.11")
	verify(t, r.Liabilities, "70.00")
	verify(t, r.Income, "2.34")
	verify(t, r.Expense, "1.23")
}
func TestScheduleMonthlyAndLeapYear(t *testing.T) {
	db := testDB(t)
	s := Schedule{Name: "月末", Unit: "month", Interval: 1, Start: "2024-01-31", End: "2024-03-31", Time: "08:00", Mode: "auto", Transaction: Transaction{Type: "income", Amount: "15", AccountID: 1, CategoryID: cat(t, db, "工资"), IncludeInStats: true}}
	must(t, write(db, func(tx *sql.Tx) error { return saveSchedule(tx, s) }))
	for range 2 {
		must(t, RunDue(db, time.Date(2024, 4, 1, 8, 0, 0, 0, time.Local)))
	}
	state, e := GetState(db)
	must(t, e)
	verify(t, len(state.Runs), 3)
	verify(t, state.Runs[0].Date, "2024-03-31")
	verify(t, state.Runs[1].Date, "2024-02-29")
	verify(t, state.Schedules[0].Next, "")
	verify(t, report(t, db).Income, "15.00")
	s.Start = "2024-02-29"
	s.Next = s.Start
	s.End = ""
	s.Unit = "year"
	verify(t, advance(s), "2025-02-28")
	s.Next = "2027-02-28"
	verify(t, advance(s), "2028-02-29")
}
