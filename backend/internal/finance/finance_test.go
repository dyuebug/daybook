package finance

import (
	"database/sql"
	"fmt"
	_ "modernc.org/sqlite"
	"path/filepath"
	"testing"
	"time"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db")+"?_pragma=foreign_keys(1)")
	must(t, e)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	must(t, write(db, seed))
	return db
}
func cat(t *testing.T, db *sql.DB, name string) int64 {
	var id int64
	must(t, db.QueryRow("SELECT id FROM finance_categories WHERE name=?", name).Scan(&id))
	return id
}
func book(t *testing.T, db *sql.DB, v Transaction) Transaction {
	t.Helper()
	if v.Date == "" {
		v.Date = "2024-02-29"
	}
	if v.RequestID == "" {
		v.RequestID = fmt.Sprint(time.Now().UnixNano()) + "/" + v.Type + "/" + v.Amount
	}
	v.IncludeInStats = true
	v.IncludeInBudget = true
	x, e := Save(db, v, "test")
	must(t, e)
	return x
}
func report(t *testing.T, db *sql.DB) ReportData {
	t.Helper()
	r, e := Report(db, "2024-02-01", "2024-02-29")
	must(t, e)
	return r
}
func verify(t *testing.T, got, want any) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}
func TestSixTransactions(t *testing.T) {
	db := testDB(t)
	s, e := GetState(db)
	must(t, e)
	bank, wx := s.Accounts[3], s.Accounts[1]
	bank.OpeningBalance = "10000"
	wx.OpeningBalance = "500"
	for _, a := range []Account{bank, wx, {Name: "信用卡", Kind: "credit", OpeningDate: "2024-01-01", IncludeInAssets: true}} {
		must(t, write(db, func(tx *sql.Tx) error { return saveAccount(tx, a) }))
	}
	book(t, db, Transaction{Type: "income", Amount: "5000", CategoryID: cat(t, db, "工资"), AccountID: 4})
	verify(t, report(t, db).Net, "15500.00")
	meal := book(t, db, Transaction{Type: "expense", Amount: "100", CategoryID: cat(t, db, "餐饮"), AccountID: 2})
	verify(t, report(t, db).Net, "15400.00")
	book(t, db, Transaction{Type: "transfer", Amount: "1000", AccountID: 4, ToAccountID: 2})
	r := report(t, db)
	verify(t, r.Net, "15400.00")
	verify(t, r.Expense, "100.00")
	shopping := book(t, db, Transaction{Type: "expense", Amount: "300", CategoryID: cat(t, db, "购物"), AccountID: 6})
	verify(t, report(t, db).Liabilities, "300.00")
	book(t, db, Transaction{Type: "transfer", Amount: "200", AccountID: 4, ToAccountID: 6})
	verify(t, report(t, db).Expense, "400.00")
	book(t, db, Transaction{Type: "refund", Amount: "20", OriginalTransactionID: meal.ID})
	r = report(t, db)
	for _, a := range r.Accounts {
		if v, ok := map[int64]string{4: "13800.00", 2: "1420.00", 6: "-100.00"}[a.ID]; ok {
			verify(t, a.Balance, v)
		}
	}
	verify(t, r.Assets, "15220.00")
	verify(t, r.Liabilities, "100.00")
	verify(t, r.Net, "15120.00")
	verify(t, r.Income, "5000.00")
	verify(t, r.Expense, "380.00")
	verify(t, Money(cents(r.Income)-cents(r.Expense)), "4620.00")
	book(t, db, Transaction{Type: "refund", Amount: "100", OriginalTransactionID: shopping.ID})
	verify(t, report(t, db).Liabilities, "0.00")
}
