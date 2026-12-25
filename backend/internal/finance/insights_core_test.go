package finance

import (
	"database/sql"
	"net/url"
	"strings"
	"testing"
)

func runCore(t *testing.T, db *sql.DB, q InsightQuery) Insight {
	t.Helper()
	s, err := GetState(db)
	must(t, err)
	s.Today = "2025-12-31"
	out, err := Analyze(db, s, q)
	must(t, err)
	return out
}

func countDetails(t *testing.T, db *sql.DB, filter map[string]string) int {
	t.Helper()
	v := url.Values{}
	for k, value := range filter {
		v.Set(k, value)
	}
	p, err := list(db, v, true)
	must(t, err)
	return len(p.Items)
}

func TestInsightSummaryAndAccount(t *testing.T) {
	db := testDB(t)
	meal := book(t, db, Transaction{Type: "expense", AccountID: 1, Amount: "15.06", CategoryID: cat(t, db, "午餐")})
	book(t, db, Transaction{Type: "refund", Amount: "0.03", OriginalTransactionID: meal.ID})
	book(t, db, Transaction{Type: "income", Amount: "5000", AccountID: 1, CategoryID: cat(t, db, "工资"), Date: "2024-02-02"})
	book(t, db, Transaction{Type: "transfer", Amount: "200", AccountID: 1, ToAccountID: 2, Fee: "0.11"})
	book(t, db, Transaction{Type: "transfer", Amount: "100", AccountID: 2, ToAccountID: 1})
	_, err := Save(db, Transaction{Type: "expense", AccountID: 1, Amount: "20", CategoryID: meal.CategoryID, RequestID: "excluded", Date: "2024-02-14"}, "test")
	must(t, err)
	deleted := book(t, db, Transaction{Type: "expense", Amount: "20", AccountID: 1, CategoryID: meal.CategoryID})
	must(t, Change(db, deleted.ID, deleted.Version, true))
	book(t, db, Transaction{Type: "expense", Amount: "40", AccountID: 1, CategoryID: meal.CategoryID, Date: "2024-03-01"})
	q := InsightQuery{Kind: "summary", Period: "month", From: "2024-02-01", To: "2024-02-29"}
	// 所有计算路径须在只读连接上可用。
	_, err = db.Exec("PRAGMA query_only=ON")
	must(t, err)
	out := runCore(t, db, q)
	verify(t, out.Metrics[0].Value, "5000.00")
	verify(t, out.Metrics[1].Value, "15.14")
	verify(t, out.Metrics[2].Value, "4984.86")
	verify(t, countDetails(t, db, out.Metrics[1].Filter), 3)
	verify(t, len(out.Rows), 2)
	verify(t, out.Rows[0].Cells[0], "2024-02-29")
	verify(t, countDetails(t, db, out.Rows[0].Filter), 3)
	q.ByCategory = true
	byCategory := runCore(t, db, q)
	verify(t, len(byCategory.Metrics), 1)
	verify(t, byCategory.Metrics[0].Value, out.Metrics[1].Value)
	verify(t, byCategory.Rows[0].Cells[0], "餐饮")
	verify(t, byCategory.Rows[0].Cells[2], "15.03")
	verify(t, countDetails(t, db, byCategory.Chart[0].Filter), 2)
	verify(t, countDetails(t, db, byCategory.Rows[1].Filter), 1)
	q.ByCategory = false
	q.CategoryID = cat(t, db, "餐饮")
	out = runCore(t, db, q)
	verify(t, out.Metrics[1].Value, "15.03")
	verify(t, countDetails(t, db, out.Metrics[1].Filter), 2)
	q.CategoryID, q.AccountID, q.Kind = 0, 1, "account"
	out = runCore(t, db, q)
	verify(t, out.Metrics[0].Value, "4864.86")
	verify(t, out.Metrics[1].Value, "5100.03")
	verify(t, out.Metrics[2].Value, "235.17")
	verify(t, len(out.Rows), 6)
	verify(t, countDetails(t, db, out.Metrics[0].Filter), 6)
	verify(t, countDetails(t, db, out.Metrics[1].Filter), 3)
	verify(t, countDetails(t, db, out.Metrics[2].Filter), 3)
	verify(t, countDetails(t, db, out.Rows[0].Filter), 1)
	q.AccountID = 2
	out = runCore(t, db, q)
	verify(t, out.Metrics[0].Value, "100.00")
	verify(t, out.Metrics[1].Value, "200.00")
	verify(t, out.Metrics[2].Value, "100.00")
	verify(t, countDetails(t, db, out.Metrics[1].Filter), 1)
	verify(t, countDetails(t, db, out.Metrics[2].Filter), 1)
	// 转入的手续费仅由付款账户承担。
	q.Kind = "summary"
	out = runCore(t, db, q)
	verify(t, len(out.Metrics), 0)
	verify(t, countDetails(t, db, statFilter(q, "expense")), 0)
	q.Kind, q.AccountID, q.To, q.Period = "summary", 0, "2024-12-31", "year"
	out = runCore(t, db, q)
	verify(t, len(out.Rows), 2)
	verify(t, out.Rows[1].Cells[0], "2024-02")
	verify(t, countDetails(t, db, out.Rows[1].Filter), 4)
	q.From, q.To = "2025-03-01", "2025-03-10"
	out = runCore(t, db, q)
	verify(t, len(out.Metrics), 0)
	verify(t, out.Notice != "", true)
}

func TestInsightComparisonAndBudget(t *testing.T) {
	db := testDB(t)
	category := cat(t, db, "餐饮")
	must(t, write(db, func(tx *sql.Tx) error {
		return saveBudget(tx, Budget{Name: "餐费", From: "2024-02-01", To: "2024-02-29", Kind: "category", CategoryID: category, Threshold: 80, Amount: "100"})
	}))
	for date, amount := range map[string]string{"2023-02-01": "100", "2024-01-15": "50", "2024-01-16": "20", "2024-02-15": "100"} {
		tx := book(t, db, Transaction{Type: "expense", AccountID: 1, CategoryID: cat(t, db, "午餐"), Amount: amount, Date: date})
		if date == "2024-02-15" {
			book(t, db, Transaction{Type: "refund", OriginalTransactionID: tx.ID, Amount: "20", Date: date})
		}
	}
	q := InsightQuery{Kind: "comparison", Period: "month", From: "2024-02-01", To: "2024-02-15", Compare: "both", CategoryID: category}
	out := runCore(t, db, q)
	verify(t, len(out.Rows), 2)
	verify(t, out.Rows[0].Cells[3], "—")
	verify(t, out.Rows[0].Cells[5], "60.0%")
	verify(t, out.Rows[1].Cells[5], "-20.0%")
	verify(t, countDetails(t, db, out.Rows[0].Filter), 1)
	q.Kind = "budget"
	out = runCore(t, db, q)
	verify(t, out.Rows[0].Cells[3], "80.00")
	verify(t, out.Rows[0].Cells[5], "80.0%")
	verify(t, out.Rows[0].Cells[6], "接近预算")
	verify(t, countDetails(t, db, out.Rows[0].Filter), 2)
	q.CategoryID = cat(t, db, "交通")
	out = runCore(t, db, q)
	verify(t, strings.Contains(out.Notice, "预算"), true)
}

func TestInsightComparisonDates(t *testing.T) {
	for _, c := range []struct {
		from, to, unit string
		anchor         int64
		yearly         bool
		first, last    string
	}{
		{"2024-03-01", "2024-03-22", "month", 1, false, "2024-02-01", "2024-02-22"},
		{"2024-03-01", "2024-03-31", "month", 1, false, "2024-02-01", "2024-02-29"},
		{"2025-02-01", "2025-02-28", "month", 1, true, "2024-02-01", "2024-02-29"},
		{"2025-02-28", "2025-03-30", "month", 31, true, "2024-02-29", "2024-03-30"},
		{"2024-03-31", "2024-04-05", "month", 31, false, "2024-02-29", "2024-03-05"},
		{"2025-01-01", "2025-03-28", "year", 1, true, "2024-01-01", "2024-03-28"},
		{"2025-01-01", "2025-03-31", "quarter", 1, false, "2024-10-01", "2024-12-31"},
		{"2024-03-04", "2024-03-05", "week", 1, false, "2024-02-26", "2024-02-27"},
		{"2024-03-01", "2024-03-03", "custom", 1, false, "2024-02-27", "2024-02-29"},
		{"2024-02-29", "2024-02-29", "day", 1, true, "2023-02-28", "2023-02-28"},
	} {
		first, last := comparisonDates(c.from, c.to, c.unit, c.anchor, c.yearly)
		if first != c.first || last != c.last {
			t.Errorf("%+v 得到 %s 至 %s", c, first, last)
		}
	}
}
