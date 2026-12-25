package finance

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func goalFixture(t *testing.T) (*sql.DB, goalInput, string) {
	t.Helper()
	db := testDB(t)
	s, err := GetState(db)
	must(t, err)
	for _, a := range s.Accounts[:2] {
		a.OpeningBalance = "100"
		must(t, writeFunds(db, func(tx *sql.Tx) error { return saveAccount(tx, a) }))
	}
	return db, goalInput{Name: "旅行", Target: "100", Start: "2024-01-01", Due: "2030-12-31", Status: "active", AccountID: 1, Initial: "70", RequestID: "first"}, s.Today
}

func TestSavingProgress(t *testing.T) {
	for _, tc := range []struct {
		start, due, now          string
		saved, initial           int64
		days                     int
		daily, monthly, estimate string
	}{
		{"2024-02-19", "2024-03-01", "2024-02-29", 5000, 0, 1, "25.00", "25.00", "2024-03-10"},
		{"2024-02-19", "2024-03-01", "2024-02-29", 5000, 2500, 1, "25.00", "25.00", "2024-03-20"},
		{"2024-02-01", "2024-03-02", "2024-02-29", 0, 0, 2, "33.34", "50.00", ""},
		{"2024-02-01", "2024-02-29", "2024-02-29", 9999, 9999, 0, "0.01", "0.01", ""},
		{"2024-02-01", "2024-02-29", "2024-03-01", 4000, 5000, 0, "", "", ""},
		{"2024-03-01", "2024-03-04", "2024-02-29", 0, 0, 4, "25.00", "100.00", ""},
		{"2024-02-01", "2024-02-29", "2024-02-29", 11000, 5000, 0, "0.00", "0.00", ""},
	} {
		g := SavingGoal{Start: tc.start, Due: tc.due, Status: "active"}
		savingProgress(&g, tc.now, 10000, tc.saved, tc.initial)
		verify(t, g.Days, tc.days)
		verify(t, g.Daily, tc.daily)
		verify(t, g.Monthly, tc.monthly)
		verify(t, g.EstimatedDate, tc.estimate)
		verify(t, g.Completed, tc.saved >= 10000)
		verify(t, g.Remaining, Money(max(0, 10000-tc.saved)))
		verify(t, g.Percent, float64(min(tc.saved, 10000))/100)
	}
}

func TestSavingsReservation(t *testing.T) {
	db, p, day := goalFixture(t)
	g, err := saveGoal(db, p)
	must(t, err)
	retry, err := saveGoal(db, p)
	must(t, err)
	verify(t, retry.ID, g.ID)
	second := p
	second.Name, second.RequestID, second.Initial = "应急", "second", "30.01"
	_, err = saveGoal(db, second)
	verify(t, err, goalFunds)
	d, err := Savings(db)
	must(t, err)
	verify(t, len(d.Goals), 1)
	verify(t, d.Funds[0].Available, "30.00")
	p.ID, p.Version, p.Initial, p.Status = g.ID, g.Version, "", "archived"
	g, err = saveGoal(db, p)
	must(t, err)
	_, err = saveGoal(db, second)
	verify(t, err, goalFunds)
	m := savingMove{ID: g.ID, Version: g.Version, AccountID: 1, Kind: "deposit", Amount: "20", Date: day, RequestID: "take"}
	if _, err = moveSaving(db, m); err == nil {
		t.Fatal("归档目标不允许继续存入")
	}
	m.Kind = "withdraw"
	g, err = moveSaving(db, m)
	must(t, err)
	verify(t, g.Saved, "50.00")
	_, err = saveGoal(db, second)
	must(t, err)
	expense := Transaction{AccountID: 1, Type: "expense", Date: day, CategoryID: cat(t, db, "午餐"), Amount: "20", RequestID: "expense"}
	_, err = Save(db, expense, "web")
	verify(t, err, goalFunds)
	_, err = adjust(db, adjustment{AccountID: 1, Amount: "80", Date: day, RequestID: "adjust"})
	verify(t, err, goalFunds)
	a, err := active(db, 1)
	must(t, err)
	a.OpeningBalance = "80"
	verify(t, writeFunds(db, func(tx *sql.Tx) error { return saveAccount(tx, a) }), goalFunds)
	d, err = Savings(db)
	must(t, err)
	verify(t, d.Funds[0].Available, "19.99")
	verify(t, d.Funds[0].Reserved, "80.01")
	verify(t, len(d.Goals), 2)
}

func TestSavingsTransferAndBackup(t *testing.T) {
	db, p, day := goalFixture(t)
	g, err := saveGoal(db, p)
	must(t, err)
	m := savingMove{ID: g.ID, Version: g.Version, AccountID: 1, FromAccountID: 2, Kind: "transfer", Amount: "100.01", Date: day, RequestID: "transfer", Note: "跨账户"}
	_, err = moveSaving(db, m)
	verify(t, err, goalFunds)
	before, err := Report(db, day, day)
	must(t, err)
	verify(t, len(before.Items), 0)
	m.Amount = "30"
	for range 2 {
		g, err = moveSaving(db, m)
		must(t, err)
		verify(t, g.Completed, true)
		verify(t, g.Saved, "100.00")
	}
	s, err := GetState(db)
	must(t, err)
	verify(t, strings.Contains(strings.Join(s.Alerts, " "), "旅行 · 储蓄目标已达成"), true)
	after, err := Report(db, day, day)
	must(t, err)
	verify(t, after.Assets, before.Assets)
	verify(t, after.Net, "200.00")
	verify(t, after.Income, "0.00")
	verify(t, after.Expense, "0.00")
	verify(t, after.Accounts[0].Balance, "130.00")
	verify(t, after.Accounts[1].Balance, "70.00")
	verify(t, len(after.Items), 1)
	v := after.Items[0]
	verify(t, Change(db, v.ID, v.Version, true), savingLocked)
	v.Amount = "40"
	_, err = Save(db, v, "web")
	verify(t, err, savingLocked)
	w := httptest.NewRecorder()
	must(t, backup(db, w))
	m.Kind, m.FromAccountID, m.Version, m.RequestID = "withdraw", 0, g.Version, "withdraw"
	g, err = moveSaving(db, m)
	must(t, err)
	verify(t, g.Completed, false)
	s, err = GetState(db)
	must(t, err)
	verify(t, len(s.Alerts), 0)
	must(t, restore(db, encoded(w.Body.Bytes())))
	h, err := savingHistory(db, g.ID)
	must(t, err)
	verify(t, len(h), 2)
	verify(t, h[1].TransactionID, v.ID)
	verify(t, h[1].Balance, "100.00")
	verify(t, h[1].Note, "跨账户")
	_, err = db.Exec("UPDATE finance_savings SET delta=3100 WHERE kind='transfer'")
	must(t, err)
	bad := httptest.NewRecorder()
	must(t, backup(db, bad))
	must(t, restore(db, encoded(w.Body.Bytes())))
	verify(t, restore(db, encoded(bad.Body.Bytes())), badBackup)
	data, err := Savings(db)
	must(t, err)
	verify(t, data.Goals[0].Saved, "100.00")
}

func TestSavingsFlexibleAndDated(t *testing.T) {
	db, p, _ := goalFixture(t)
	p.AccountID, p.Initial = 0, ""
	g, err := saveGoal(db, p)
	must(t, err)
	m := savingMove{ID: g.ID, Version: g.Version, Kind: "deposit", Amount: "80", Date: "2024-02-10", AccountID: 1, RequestID: "a"}
	g, err = moveSaving(db, m)
	must(t, err)
	m.AccountID, m.RequestID = 2, "b"
	_, err = moveSaving(db, m)
	verify(t, err, goalStale)
	m.Version = g.Version
	g, err = moveSaving(db, m)
	must(t, err)
	verify(t, len(g.Allocations), 2)
	m.Version, m.Kind, m.Amount, m.RequestID = g.Version, "withdraw", "90", "c"
	if _, err = moveSaving(db, m); err == nil {
		t.Fatal("超出单个账户占用")
	}
	m.Amount, m.Date = "80", "2024-02-09"
	if _, err = moveSaving(db, m); err == nil {
		t.Fatal("取出时间早于存入")
	}
	m.Date = "2024-02-15"
	g, err = moveSaving(db, m)
	must(t, err)
	verify(t, g.Saved, "80.00")
	// 事后补录在当时会占用已分配资金，不能只检查今天。
	_, err = Save(db, Transaction{AccountID: 2, Type: "expense", Amount: "21", CategoryID: cat(t, db, "早餐"), Date: "2024-02-12", RequestID: "retro"}, "web")
	verify(t, err, goalFunds)
	verify(t, report(t, db).Expense, "0.00")
}

func TestSavingsUpgradeAndV1Backup(t *testing.T) {
	empty, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	must(t, err)
	defer empty.Close()
	_, err = empty.Exec(schema)
	must(t, err)
	must(t, Init(empty))
	must(t, Init(empty))
	var v int
	must(t, empty.QueryRow("SELECT max(version) FROM finance_migrations").Scan(&v))
	verify(t, v, 2)
	db, p, _ := goalFixture(t)
	var buf bytes.Buffer
	zipFile := zip.NewWriter(&buf)
	must(t, zipFile.SetComment("daybook-finance-v1"))
	must(t, write(db, func(tx *sql.Tx) error {
		for _, name := range legacyBackupTables {
			if err := dumpTable(tx, zipFile, name); err != nil {
				return err
			}
		}
		return nil
	}))
	must(t, zipFile.Close())
	_, err = saveGoal(db, p)
	must(t, err)
	must(t, restore(db, encoded(buf.Bytes())))
	d, err := Savings(db)
	must(t, err)
	verify(t, len(d.Goals), 0)
	verify(t, d.Funds[0].Available, "100.00")
}

func TestSavingsCompetingClaims(t *testing.T) {
	db, p, _ := goalFixture(t)
	out := make(chan error, 2)
	for _, name := range []string{"应急", "旅行"} {
		go func(x goalInput) { x.Name, x.RequestID = name, name; _, err := saveGoal(db, x); out <- err }(p)
	}
	a, b := <-out, <-out
	if a == nil {
		a, b = b, a
	}
	verify(t, a, goalFunds)
	must(t, b)
}

func TestSavingHTTPValidation(t *testing.T) {
	db, p, day := goalFixture(t)
	for _, bad := range []string{`{"saved":"999"}`, `{"version":1}`} {
		w := httptest.NewRecorder()
		ServeHTTP(db, true, w, httptest.NewRequest("POST", "/api/finance/savings/save", strings.NewReader(bad)))
		verify(t, w.Code, 400)
	}
	g, err := saveGoal(db, p)
	must(t, err)
	now, _ := time.Parse(time.DateOnly, day)
	for i, m := range []savingMove{
		{Kind: "deposit", Amount: "1.001", Date: day},
		{Kind: "deposit", Amount: "1", Date: now.AddDate(0, 0, 1).Format(time.DateOnly)},
		{Kind: "deposit", Amount: "-1", Date: day},
		{Kind: "transfer", Amount: "1", Date: day, FromAccountID: 1},
		{Kind: "transfer", Amount: "1", Date: day, FromAccountID: 5},
		{Kind: "deposit", Amount: "1", Date: day, AccountID: 2},
	} {
		m.ID, m.Version, m.RequestID = g.ID, g.Version, "bad"
		if _, err = moveSaving(db, m); err == nil {
			t.Fatalf("invalid move %d", i)
		}
	}
}

func TestSavingAccountHistory(t *testing.T) {
	db, p, day := goalFixture(t)
	g, err := saveGoal(db, p)
	must(t, err)
	g, err = moveSaving(db, savingMove{ID: g.ID, Version: g.Version, Kind: "withdraw", Amount: p.Initial, Date: day, RequestID: "release"})
	must(t, err)
	p.ID, p.Version, p.Initial, p.Status = g.ID, g.Version, "", "archived"
	_, err = saveGoal(db, p)
	must(t, err)
	a, err := active(db, 1)
	must(t, err)
	kind := a.Kind
	a.Kind = "liability"
	if err = writeFunds(db, func(tx *sql.Tx) error { return saveAccount(tx, a) }); err == nil {
		t.Fatal("已有储蓄历史的账户不能改为负债")
	}
	a.Kind, a.OpeningDate = kind, "2099-01-01"
	if err = writeFunds(db, func(tx *sql.Tx) error { return saveAccount(tx, a) }); err == nil {
		t.Fatal("期初日期晚于首笔储蓄")
	}
	w := httptest.NewRecorder()
	must(t, backup(db, w))
	must(t, restore(db, encoded(w.Body.Bytes())))
	history, err := savingHistory(db, g.ID)
	must(t, err)
	verify(t, len(history), 2)
	verify(t, history[1].Balance, "0.00")
}

func TestSavingTransferReservedSource(t *testing.T) {
	db, p, day := goalFixture(t)
	_, err := saveGoal(db, p)
	must(t, err)
	p.Name, p.RequestID, p.AccountID, p.Initial = "购车", "car", 2, ""
	g, err := saveGoal(db, p)
	must(t, err)
	m := savingMove{ID: g.ID, Version: g.Version, Kind: "transfer", FromAccountID: 1, Amount: "30.01", Date: day, RequestID: "to-car"}
	_, err = moveSaving(db, m)
	verify(t, err, goalFunds)
	r, err := Report(db, day, day)
	must(t, err)
	verify(t, len(r.Items), 0)
	verify(t, r.Accounts[0].Balance, "100.00")
	verify(t, r.Accounts[1].Balance, "100.00")
	m.Amount = "30"
	g, err = moveSaving(db, m)
	must(t, err)
	verify(t, g.Saved, "30.00")
}
