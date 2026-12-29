package backend

import (
	"context"
	"database/sql"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/finance"
)

type calendarFinance struct {
	Kind    string `json:"kind"`
	Count   int    `json:"count,omitempty"`
	Income  string `json:"income,omitempty"`
	Expense string `json:"expense,omitempty"`
	Amount  string `json:"amount,omitempty"`
}

func readCalendarFinance(ctx context.Context, tx *sql.Tx, f calendarFilter) (calendarProjection, error) {
	if !finance.Ready(tx) {
		return nil, errLayerUnavailable
	}
	entries, err := finance.Calendar(ctx, tx, f.window.From, f.window.Until, f.showAmounts)
	if err == finance.ErrCalendarLimit {
		return nil, calendar.ErrLimit
	}
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, limit int) ([]calendarItem, error) {
		titles := map[string]string{"daily": "当日收支", "schedule": "周期记账", "subscription": "订阅续费", "repay": "还款到期", "collect": "收款到期", "goal": "储蓄目标到期"}
		var items []calendarItem
		for _, e := range entries {
			if f.density != nil {
				f.density[e.Day]++
				continue
			}
			if len(items) >= limit {
				return nil, calendar.ErrLimit
			}
			timeKind := "planned"
			if e.Kind == "daily" {
				timeKind = "business"
			}
			items = append(items, calendarItem{
				Source: "financeSummary", SourceID: e.ID, OccurrenceID: e.Day, Key: "financeSummary:" + e.Kind + ":" + e.ID + ":" + e.Day,
				StartDate: e.Day, day: e.Day, AllDay: true, TimeKind: timeKind, Title: titles[e.Kind], Icon: "wallet", Version: e.Version,
				Finance:    &calendarFinance{Kind: e.Kind, Count: e.Count, Income: e.Income, Expense: e.Expense, Amount: e.Amount},
				Navigation: calendarNavigation{"ledger", e.ID}, Capabilities: calendarCapabilities{View: true, OpenSource: true},
			})
		}
		return items, ctx.Err()
	}, nil
}
