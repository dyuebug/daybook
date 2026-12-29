package finance

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"
)

var ErrCalendarLimit = errors.New("账本日历条目过多，请缩小范围")

// CalendarEntry 只含业务日、原件标识和允许展示的金额，不传递账单、计划或借贷方名称。
type CalendarEntry struct {
	Day, Kind, ID, Income, Expense, Amount string
	Count                                  int
	Version                                int64
}

type calendarView struct {
	from, until string
	show        bool
	limit       int
	items       []CalendarEntry
}

// Calendar 在同一读事务内按账本业务日取 [from, until)，不触发周期调度或迁移。
func Calendar(ctx context.Context, tx *sql.Tx, from, until string, show bool) ([]CalendarEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validDate(from) || (!validDate(until) && until != "9999-01-01") || from >= until {
		return nil, invalid
	}
	cfg, err := settings(tx)
	if err != nil {
		return nil, err
	}
	v := calendarView{from: from, until: until, show: show && !cfg.Privacy, limit: 10000}
	start, _ := time.Parse(time.DateOnly, from)
	if until > start.AddDate(0, 0, 42).Format(time.DateOnly) {
		v.limit = 100000
	}
	if err = v.daily(ctx, tx); err != nil {
		return nil, err
	}
	if err = v.deadlines(ctx, tx, today(cfg)); err != nil {
		return nil, err
	}
	if err = v.plans(ctx, tx); err != nil {
		return nil, err
	}
	return v.items, ctx.Err()
}

func (v *calendarView) add(item CalendarEntry, amount int64) error {
	if len(v.items) >= v.limit {
		return ErrCalendarLimit
	}
	if v.show && item.Kind != "daily" {
		item.Amount = Money(amount)
	}
	v.items = append(v.items, item)
	return nil
}

func (v *calendarView) daily(ctx context.Context, tx *sql.Tx) error {
	// 与 list 的 scope=stats、Totals 一致，退款冲减发生日支出，借贷本金不计收支。
	totals := "0,0"
	if v.show {
		totals = `sum(CASE WHEN stats AND kind='income' THEN amount WHEN kind='collect' THEN interest ELSE 0 END),
		 sum(CASE WHEN stats AND kind='expense' THEN amount WHEN stats AND kind='refund' THEN -amount WHEN kind='repay' THEN interest ELSE fee END)`
	}
	rows, err := tx.QueryContext(ctx, `SELECT day,count(*),`+totals+` FROM finance_transactions
	 WHERE book=1 AND deleted=0 AND day>=? AND day<? AND (stats OR fee>0 OR interest>0) GROUP BY day`, v.from, v.until)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		e := CalendarEntry{Kind: "daily"}
		var income, expense int64
		if err := rows.Scan(&e.Day, &e.Count, &income, &expense); err != nil {
			return err
		}
		e.ID = e.Day
		if v.show {
			e.Income, e.Expense = Money(income), Money(expense)
		}
		if err := v.add(e, 0); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (v *calendarView) deadlines(ctx context.Context, tx *sql.Tx, day string) error {
	// 复用 loans 与 savingGoals 的当前余额口径，切换显示时区或翻月不改变剩余金额。
	rows, err := tx.QueryContext(ctx, `SELECT t.id,t.version,json_extract(t.info,'$.dueDate') AS due,
	 CASE t.kind WHEN 'borrow' THEN 'repay' ELSE 'collect' END, t.amount-coalesce(sum(p.amount),0) AS remaining
	 FROM finance_transactions t LEFT JOIN finance_transactions p ON p.loan=t.id AND p.deleted=0 AND p.day<=?3
	 WHERE t.book=1 AND t.deleted=0 AND t.day<=?3 AND t.kind IN ('borrow','lend') AND due>=?1 AND due<?2
	 GROUP BY t.id HAVING remaining>0
	 UNION ALL
	 SELECT g.id,g.version,g.due,'goal',g.target-coalesce(sum(m.delta),0) AS remaining
	 FROM finance_goals g LEFT JOIN finance_savings m ON m.goal=g.id AND m.day<=?3
	 WHERE g.status='active' AND g.due>=?1 AND g.due<?2 GROUP BY g.id HAVING remaining>0`, v.from, v.until, day)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e CalendarEntry
		var remaining int64
		if err := rows.Scan(&e.ID, &e.Version, &e.Day, &e.Kind, &remaining); err != nil {
			return err
		}
		if err := v.add(e, remaining); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (v *calendarView) plans(ctx context.Context, tx *sql.Tx) error {
	if err := v.pending(ctx, tx); err != nil {
		return err
	}
	// Next 在过账事务内推进。已处理的期次不再按当前计划金额反推。
	rows, err := tx.QueryContext(ctx, `SELECT id,info FROM finance_schedules
	 WHERE book=1 AND NOT json_extract(info,'$.paused') AND json_extract(info,'$.next')>'' AND json_extract(info,'$.next')<?2
	 AND coalesce(nullif(json_extract(info,'$.end'),''),?1)>=?1`, v.from, v.until)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var s Schedule
		if err := scanSchedule(rows, &s); err != nil {
			return err
		}
		if !validSchedule(s) || !validDate(s.Next) || s.Next < s.Start || s.End != "" && s.Next > s.End {
			continue
		}
		e := CalendarEntry{ID: strconv.FormatInt(s.ID, 10), Kind: "schedule"}
		if sub := s.Subscription; sub != nil {
			if !validSubscription(s) || sub.Status != "active" || !sub.AutoRenew {
				continue
			}
			e.Kind, e.Version = "subscription", sub.Version
		}
		amount, err := ParseMoney(s.Transaction.Amount)
		if err != nil || amount <= 0 {
			continue
		}
		s.Next = calendarFirst(s, v.from)
		for s.Next != "" && s.Next < v.until {
			if err := ctx.Err(); err != nil {
				return err
			}
			e.Day = s.Next
			if err := v.add(e, amount); err != nil {
				return err
			}
			s.Next = advance(s)
		}
	}
	return rows.Err()
}

// 已生成的待确认付款按原始应付日和快照金额展示。已过账、已跳过、已到期的期次不重复展示。
func (v *calendarView) pending(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT r.schedule,r.day,r.status,json_extract(s.info,'$.subscription.version')
	 FROM finance_schedules s JOIN finance_schedule_runs r ON r.schedule=s.id
	 WHERE s.book=1 AND json_extract(s.info,'$.subscription') IS NOT NULL AND r.tx IS NULL
	 AND r.day>=? AND r.day<? AND r.status LIKE 'pending:%'`, v.from, v.until)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		e := CalendarEntry{Kind: "subscription"}
		var status string
		if err := rows.Scan(&e.ID, &e.Day, &status, &e.Version); err != nil {
			return err
		}
		p, err := pendingPayment(status)
		if err != nil {
			return err
		}
		if err := v.add(e, cents(p.Amount)); err != nil {
			return err
		}
	}
	return rows.Err()
}

// 跳过窗口之前的完整周期，最后一步用原业务 advance 校正月末、闰日和结束边界。
func calendarFirst(s Schedule, from string) string {
	if s.Next >= from {
		return s.Next
	}
	first, _ := time.Parse(time.DateOnly, from)
	next, _ := time.Parse(time.DateOnly, s.Next)
	step := int(s.Interval)
	if s.Unit == "day" || s.Unit == "week" {
		if s.Unit == "week" {
			step *= 7
		}
		days := int((first.Unix() - next.Unix()) / 86400)
		next = next.AddDate(0, 0, (days-1)/step*step)
	} else {
		step *= map[string]int{"month": 1, "quarter": 3, "year": 12}[s.Unit]
		months := (first.Year()-next.Year())*12 + int(first.Month()-next.Month())
		next = next.AddDate(0, max(0, months-1)/step*step, 1-next.Day())
	}
	s.Next = next.Format(time.DateOnly)
	for s.Next != "" && s.Next < from {
		s.Next = advance(s)
	}
	return s.Next
}
