package records_test

import (
	"math"
	"slices"
	"testing"

	"daybook/backend/internal/records"
	"daybook/backend/internal/testutil"
)

func TestLedgerValidation(t *testing.T) {
	db := testutil.Open(t)
	const day = "2024-02-29"
	for _, kind := range []string{"expense", "income"} {
		for _, amount := range []float64{-1, 0, 0.001, 1.005, 1e9 + 0.01, math.NaN(), math.Inf(1)} {
			r := records.Record{Kind: kind, Date: day, Title: "账目", Amount: amount}
			if records.Save(db, &r) == nil {
				t.Errorf("接受了无效金额 %s %v", kind, amount)
			}
		}
		for _, amount := range []float64{0.01, 0.29, 1e9} {
			r := testutil.Save(t, db, records.Record{Kind: kind, Date: day, Title: "账目", Amount: amount, Tag: "  "})
			if r.Tag != "其他" || r.Amount != amount {
				t.Errorf("分类或金额错误 %+v", r)
			}
		}
	}
	for _, r := range []records.Record{
		{Kind: "expense", Amount: 1, Time: "08:30", Remind: true},
		{Kind: "income", Amount: 1, Done: true},
		{Kind: "expense", Amount: 1, Tag: "餐\n饮"},
		{Kind: "water", Amount: 1e6 + 1},
	} {
		r.Date, r.Title = day, "测试"
		if records.Save(db, &r) == nil {
			t.Errorf("接受了无效记录 %+v", r)
		}
	}
}

func TestLedgerSummaryCents(t *testing.T) {
	db := testutil.Open(t)
	const first, last = "2024-02-01", "2024-02-29"
	for _, r := range []records.Record{
		{Kind: "expense", Date: first, Amount: 0.1, Tag: " 餐饮 "},
		{Kind: "expense", Date: first, Amount: 0.2, Tag: "餐饮"},
		{Kind: "expense", Date: last, Amount: 0.29, Tag: "交通"},
		{Kind: "income", Date: last, Amount: 0.58, Tag: "餐饮"},
		{Kind: "water", Date: last, Amount: 250},
		{Kind: "expense", Date: "2024-01-31", Amount: 1},
		{Kind: "income", Date: "2024-03-01", Amount: 1},
	} {
		r.Title = "测试"
		testutil.Save(t, db, r)
	}
	got, err := records.Summary(db, first, last)
	want := []records.LedgerTagSummary{
		{Kind: "expense", Tag: "餐饮", Amount: 0.30, Count: 2},
		{Kind: "expense", Tag: "交通", Amount: 0.29, Count: 1},
		{Kind: "income", Tag: "餐饮", Amount: 0.58, Count: 1},
	}
	if err != nil || got.Expense != 0.59 || got.Income != 0.58 || got.Balance != -0.01 || !slices.Equal(got.ByTag, want) {
		t.Fatalf("整月汇总错误 %+v %v", got, err)
	}
	metrics, err := records.Metrics(db, first, first)
	if err != nil || len(metrics) != 1 || metrics[0].Amount != 0.30 || metrics[0].N != 2 {
		t.Fatalf("每日统计错误 %+v %v", metrics, err)
	}
}
