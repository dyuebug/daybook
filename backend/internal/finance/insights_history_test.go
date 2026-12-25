package finance

import (
	"database/sql"
	"net/url"
	"strconv"
	"testing"
)

func historyResult(t *testing.T, db *sql.DB, q InsightQuery) Insight {
	t.Helper()
	s, err := GetState(db)
	must(t, err)
	s.Today = "2024-03-15"
	result, err := Analyze(db, s, q)
	must(t, err)
	return result
}

func historyDetails(t *testing.T, db *sql.DB, filter map[string]string, count int) []Transaction {
	t.Helper()
	values := url.Values{}
	for k, v := range filter {
		values.Set(k, v)
	}
	p, err := list(db, values, true)
	must(t, err)
	verify(t, len(p.Items), count)
	return p.Items
}

func TestHistoryFixedSavings(t *testing.T) {
	db := testDB(t)
	meal := cat(t, db, "餐饮")
	q := InsightQuery{Kind: "fixed", From: "2024-02-01", To: "2024-02-29"}
	verify(t, historyResult(t, db, q).Signal, "insufficient")
	recurring := Transaction{Type: "expense", Date: q.From, AccountID: 2, CategoryID: meal, Amount: "100", IncludeInStats: true, RequestID: "scheduled"}
	v, err := Save(db, recurring, "schedule")
	must(t, err)
	book(t, db, Transaction{Type: "income", Amount: "1000", AccountID: 4, CategoryID: cat(t, db, "工资")})
	book(t, db, Transaction{Type: "expense", Amount: "98", AccountID: 2, CategoryID: meal})
	book(t, db, Transaction{Type: "refund", Amount: "16", OriginalTransactionID: v.ID})
	book(t, db, Transaction{Type: "transfer", Amount: "66", AccountID: 2, ToAccountID: 4, Fee: "2"})
	recurring.RequestID, recurring.IncludeInStats = "skipped", false
	_, err = Save(db, recurring, "schedule")
	must(t, err)
	deleted := book(t, db, Transaction{Type: "expense", Amount: "300", AccountID: 2, CategoryID: meal})
	must(t, Change(db, deleted.ID, deleted.Version, true))
	result := historyResult(t, db, q)
	verify(t, result.Metrics[0].Value, "100.00")
	verify(t, result.Metrics[1].Value, "200.00")
	verify(t, result.Metrics[2].Value, "50.0%")
	verify(t, historyDetails(t, db, result.Rows[0].Filter, 1)[0].ID, v.ID)
	historyDetails(t, db, result.Metrics[0].Filter, 1)
	historyDetails(t, db, result.Metrics[1].Filter, 3)
	q.Kind = "savings"
	verify(t, historyResult(t, db, q).Signal, "insufficient")
	q.Target = 100000
	result = historyResult(t, db, q)
	verify(t, result.Metrics[0].Value, "816.00")
	verify(t, result.Metrics[1].Value, "1000.00")
	verify(t, result.Metrics[2].Value, "184.00")
	verify(t, result.Metrics[3].Value, "81.6%")
	historyDetails(t, db, result.Metrics[0].Filter, 5)
	q.AccountID = 2
	result = historyResult(t, db, q)
	verify(t, result.Metrics[0].Value, "-184.00")
	verify(t, result.Metrics[2].Value, "1184.00")
	verify(t, result.Metrics[3].Value, "0.0%")
	q.AccountID = 4
	result = historyResult(t, db, q)
	verify(t, result.Signal, "reached")
	verify(t, result.Metrics[0].Value, "1000.00")
	historyDetails(t, db, result.Metrics[0].Filter, 1)
}

func TestHistoryAnomaly(t *testing.T) {
	db := testDB(t)
	q := InsightQuery{Kind: "anomaly", From: "2024-03-01", To: "2024-03-15", CategoryID: cat(t, db, "餐饮")}
	meal := cat(t, db, "早餐")
	charge := func(day, amount string, account int64) Transaction {
		return book(t, db, Transaction{Type: "expense", Date: day, AccountID: account, CategoryID: meal, Amount: amount})
	}
	charge("2024-03-01", "30.01", 2)
	charge("2024-03-01", "1000", 1)
	for _, amount := range []string{"10", "10", "10.01", "60"} {
		charge("2024-02-29", amount, 2)
	}
	charge("2023-12-01", "300", 2) // 已超过对照期
	q.AccountID = 2
	verify(t, historyResult(t, db, q).Signal, "insufficient")
	charge("2024-02-29", "10.01", 2)
	charge("2024-02-29", "8", 2)
	verify(t, historyResult(t, db, q).Signal, "normal")
	flagged := charge("2024-03-02", "30.02", 2)
	result := historyResult(t, db, q)
	verify(t, result.Signal, "anomaly")
	verify(t, result.Metrics[0].Value, "30.02")
	verify(t, result.Rows[0].Cells[3], "30.02")
	verify(t, historyDetails(t, db, result.Rows[0].Filter, 1)[0].ID, flagged.ID)
}

func TestHistoryManyDetails(t *testing.T) {
	db := testDB(t)
	q := InsightQuery{Kind: "anomaly", From: "2024-03-01", To: "2024-03-15", CategoryID: cat(t, db, "餐饮")}
	charges := make([]Transaction, 106)
	for i := range charges {
		charges[i] = Transaction{Type: "expense", Date: q.From, Amount: "4", AccountID: 2, CategoryID: q.CategoryID, IncludeInStats: true, RequestID: "bulk-" + strconv.Itoa(i)}
		if i < 5 {
			charges[i].Date, charges[i].Amount = "2024-02-28", "1"
		}
	}
	_, err := SaveMany(db, charges, "schedule")
	must(t, err)
	result := historyResult(t, db, q)
	verify(t, len(result.Rows), 20)
	verify(t, result.Metrics[0].Value, "404.00")
	verify(t, len(result.Chart), 2)
	verify(t, result.Chart[0].Value, "400.00")
	verify(t, result.Chart[1].Value, "4.00")
	historyDetails(t, db, result.Chart[0].Filter, 100)
	historyDetails(t, db, result.Chart[1].Filter, 1)
	q.Kind = "fixed"
	book(t, db, Transaction{Type: "expense", Date: q.From, Amount: "3", AccountID: 2, CategoryID: q.CategoryID})
	result = historyResult(t, db, q)
	verify(t, result.Metrics[0].Value, "404.00")
	verify(t, result.Metrics[1].Value, "407.00")
	verify(t, len(result.Chart), 4)
	historyDetails(t, db, result.Chart[1].Filter, 1)
	historyDetails(t, db, result.Chart[3].Filter, 2)
}

func TestHistoryForecast(t *testing.T) {
	verify(t, forecastDates("2024-03-15", 31), [4]string{"2023-11-30", "2023-12-31", "2024-01-31", "2024-02-29"})
	db := testDB(t)
	q := InsightQuery{Kind: "forecast", From: "2024-04-01", To: "2024-04-30", AccountID: 2}
	meal := cat(t, db, "餐饮")
	charge := func(day, amount string, account int64) Transaction {
		return book(t, db, Transaction{Type: "expense", Date: day, AccountID: account, Amount: amount, CategoryID: meal})
	}
	charge("2023-12-01", "10.02", 2)
	charge("2024-01-31", "20", 2)
	charge("2024-02-01", "40", 1)
	charge("2024-03-01", "200", 2)
	result := historyResult(t, db, q)
	verify(t, result.Signal, "insufficient")
	verify(t, len(result.Metrics), 0)
	v := charge("2024-02-29", "35", 2)
	book(t, db, Transaction{Type: "refund", OriginalTransactionID: v.ID, Amount: "5"})
	result = historyResult(t, db, q)
	verify(t, result.Estimated, true)
	verify(t, result.Metrics[0].Value, "20.01")
	verify(t, result.Rows[2].Cells[2], "30.00")
	verify(t, result.From, q.From)
	verify(t, result.To, q.To)
	historyDetails(t, db, result.Metrics[0].Filter, 4)
	historyDetails(t, db, result.Rows[2].Filter, 2)
}
