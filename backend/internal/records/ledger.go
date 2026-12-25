package records

import (
	"database/sql"
	"errors"
	"time"

	"daybook/backend/internal/storage"
)

type LedgerSummary struct {
	From    string             `json:"from"`
	To      string             `json:"to"`
	Expense float64            `json:"expense"`
	Income  float64            `json:"income"`
	Balance float64            `json:"balance"`
	ByTag   []LedgerTagSummary `json:"byTag"`
}

type LedgerTagSummary struct {
	Kind   string  `json:"kind"`
	Tag    string  `json:"tag"`
	Amount float64 `json:"amount"`
	Count  int     `json:"count"`
}

// Summary 兼容现有以元存储的记录，每笔先还原为整数分再合计和计算结余。
func Summary(db *sql.DB, from, to string) (LedgerSummary, error) {
	start, ok := parseDate(from)
	end, endOK := parseDate(to)
	if !ok || !endOK || end.Before(start) || end.Sub(start) > 366*24*time.Hour {
		return LedgerSummary{}, errors.New("范围须在 367 天内")
	}
	var expense, income int64
	items, err := storage.Query(db, `SELECT kind,tag,count(*),sum(CAST(round(amount*100) AS INTEGER)) AS cents
 FROM records WHERE kind IN ('expense','income') AND date BETWEEN ? AND ?
 GROUP BY kind,tag ORDER BY kind,cents DESC,tag`, func(rows *sql.Rows, item *LedgerTagSummary) error {
		var cents int64
		if err := rows.Scan(&item.Kind, &item.Tag, &item.Count, &cents); err != nil {
			return err
		}
		item.Amount = float64(cents) / 100
		if item.Kind == "expense" {
			expense += cents
		} else {
			income += cents
		}
		return nil
	}, from, to)
	if err != nil {
		return LedgerSummary{}, err
	}
	return LedgerSummary{
		From: from, To: to, ByTag: items,
		Expense: float64(expense) / 100, Income: float64(income) / 100, Balance: float64(income-expense) / 100,
	}, nil
}
