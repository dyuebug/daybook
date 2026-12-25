package finance

import (
	"cmp"
	"database/sql"
	"math/big"
	"slices"
	"strconv"
	"time"
)

type SubscriptionReport struct {
	Items       []subscriptionItem     `json:"items"`
	Monthly     string                 `json:"monthly"`
	Yearly      string                 `json:"yearly"`
	ActiveCount int                    `json:"activeCount"`
	Upcoming    string                 `json:"upcoming"`
	MonthDue    string                 `json:"monthDue"`
	YearDue     string                 `json:"yearDue"`
	MonthPaid   string                 `json:"monthPaid"`
	YearPaid    string                 `json:"yearPaid"`
	Categories  []subscriptionCategory `json:"categories"`
	Runs        []subscriptionRun      `json:"runs"`
}

type subscriptionItem struct {
	Plan    Schedule `json:"plan"`
	Monthly string   `json:"monthly"`
	Yearly  string   `json:"yearly"`
	Active  bool     `json:"active"`
	Soon    bool     `json:"soon"`
}

type subscriptionCategory struct {
	CategoryID int64   `json:"categoryId"`
	Monthly    string  `json:"monthly"`
	Percent    float64 `json:"percent"`
}

type subscriptionRun struct {
	Run
	Title     string `json:"title,omitempty"`
	AccountID int64  `json:"accountId,omitempty"`
	Amount    string `json:"amount"`
	PaidDate  string `json:"paidDate"`
}

func subscriptionSoon(s Schedule, day string) bool {
	if s.Subscription == nil || s.Subscription.Status != "active" || s.Paused || s.Next < day {
		return false
	}
	next, err := time.Parse(time.DateOnly, s.Next)
	return err == nil && next.AddDate(0, 0, -int(s.Subscription.RemindDays)).Format(time.DateOnly) <= day
}

// Subscriptions 在同一快照读取计划、执行记录和实际支出，不触发周期任务。
func Subscriptions(db *sql.DB) (SubscriptionReport, error) {
	tx, err := db.Begin()
	if err != nil {
		return SubscriptionReport{}, err
	}
	defer tx.Rollback()
	s, err := settings(tx)
	if err != nil {
		return SubscriptionReport{}, err
	}
	return subscriptionsAt(tx, today(s))
}

type subscriptionTotals struct {
	day                                              string
	monthDue, yearDue, monthPaid, yearPaid, upcoming int64
}

// 计划按应付日归属，实际支出按关联账单的交易日归属。
func (t *subscriptionTotals) due(date string, amount int64, unpaid bool) {
	if date[:4] == t.day[:4] {
		t.yearDue += amount
	}
	if date[:7] == t.day[:7] {
		t.monthDue += amount
		if unpaid && date >= t.day {
			t.upcoming += amount
		}
	}
}

func (t *subscriptionTotals) forecast(s Schedule, months, amount int64) {
	// 只枚举今年的计划。多年未运行时先跨过完整周期，再由 advance 恢复月末锚点。
	first, _ := time.Parse(time.DateOnly, t.day[:4]+"-01-01")
	next, _ := time.Parse(time.DateOnly, s.Next)
	diff := (first.Year()-next.Year())*12 + 1 - int(next.Month())
	if skip := (diff - 1) / int(months); skip > 0 {
		s.Next = next.AddDate(0, skip*int(months), 1-next.Day()).Format(time.DateOnly)
		s.Next = advance(s)
	}
	for s.Next != "" && s.Next <= t.day[:4]+"-12-31" {
		t.due(s.Next, amount, true)
		s.Next = advance(s)
	}
}

func (t *subscriptionTotals) scanRun(r *sql.Rows, run *subscriptionRun) error {
	var deleted bool
	var actual int64
	if err := r.Scan(&run.ScheduleID, &run.Date, &run.Status, &run.TransactionID, &run.PaidDate, &actual, &deleted); err != nil {
		return err
	}
	status, planned := subscriptionRunStatus(run.Status)
	if !validDate(run.Date) || planned <= 0 {
		return invalid
	}
	if status == "pending" {
		p, err := pendingPayment(run.Status)
		if err != nil {
			return err
		}
		run.Title, run.AccountID = p.Title, p.AccountID
	}
	run.Status, run.Amount = status, Money(planned)
	if deleted {
		run.Status, run.PaidDate = "removed", ""
		return nil
	}
	if status == "skipped" || status == "expired" {
		return nil
	}
	t.due(run.Date, planned, run.TransactionID == 0)
	if run.TransactionID == 0 {
		return nil
	}
	run.Amount = Money(actual)
	if !validDate(run.PaidDate) || run.PaidDate > t.day {
		return nil
	}
	if run.PaidDate[:4] == t.day[:4] {
		t.yearPaid += actual
	}
	if run.PaidDate[:7] == t.day[:7] {
		t.monthPaid += actual
	}
	return nil
}

// 用有理数累计月均成本，最后统一舍入到分，避免按月均反推年均产生误差。
func subscriptionCosts(monthly *big.Rat) (string, string) {
	return monthly.FloatString(2), new(big.Rat).Mul(monthly, big.NewRat(12, 1)).FloatString(2)
}

func subscriptionsAt(q reader, day string) (SubscriptionReport, error) {
	out := SubscriptionReport{Items: []subscriptionItem{}, Categories: []subscriptionCategory{}}
	if !validDate(day) {
		return out, invalid
	}
	plans, err := rowsOf(q, `SELECT id,info FROM finance_schedules WHERE json_extract(info,'$.subscription') IS NOT NULL ORDER BY id DESC`, scanSchedule)
	if err != nil {
		return out, err
	}
	totals := subscriptionTotals{day: day}
	total := new(big.Rat)
	groups := make(map[int64]*big.Rat)
	for _, s := range plans {
		sub := s.Subscription
		months := s.Interval * map[string]int64{"month": 1, "quarter": 3, "year": 12}[s.Unit]
		amount := cents(s.Transaction.Amount)
		if !validSubscription(s) || months <= 0 {
			return out, invalid
		}
		cost := big.NewRat(amount, months*100)
		monthly, yearly := subscriptionCosts(cost)
		running := sub.Status == "active" && !s.Paused && s.Next != ""
		active := running && s.Start <= day && (sub.AutoRenew || s.Next >= day)
		out.Items = append(out.Items, subscriptionItem{s, monthly, yearly, active, subscriptionSoon(s, day)})
		if running && sub.AutoRenew {
			totals.forecast(s, months, amount)
		}
		if active {
			out.ActiveCount++
			total.Add(total, cost)
			id := s.Transaction.CategoryID
			if groups[id] == nil {
				groups[id] = new(big.Rat)
			}
			groups[id].Add(groups[id], cost)
		}
	}
	out.Monthly, out.Yearly = subscriptionCosts(total)
	for id, cost := range groups {
		ratio := new(big.Rat).Quo(cost, total)
		percent, _ := strconv.ParseFloat(ratio.Mul(ratio, big.NewRat(100, 1)).FloatString(2), 64)
		out.Categories = append(out.Categories, subscriptionCategory{id, cost.FloatString(2), percent})
	}
	slices.SortFunc(out.Categories, func(a, b subscriptionCategory) int {
		return cmp.Or(groups[b.CategoryID].Cmp(groups[a.CategoryID]), cmp.Compare(a.CategoryID, b.CategoryID))
	})
	out.Runs, err = rowsOf(q, `SELECT r.schedule,r.day,r.status,coalesce(r.tx,0),coalesce(t.day,''),coalesce(t.amount,0),coalesce(t.deleted,0)!=0 OR coalesce(t.kind,'expense')!='expense'
 FROM finance_schedule_runs r JOIN finance_schedules s ON s.id=r.schedule
 LEFT JOIN finance_transactions t ON t.id=r.tx WHERE json_extract(s.info,'$.subscription') IS NOT NULL
 ORDER BY r.day DESC,r.schedule DESC`, totals.scanRun)
	out.Upcoming = Money(totals.upcoming)
	out.MonthDue, out.YearDue = Money(totals.monthDue), Money(totals.yearDue)
	out.MonthPaid, out.YearPaid = Money(totals.monthPaid), Money(totals.yearPaid)
	return out, err
}
