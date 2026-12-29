package finance

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"daybook/backend/internal/jobs"
)

func planning(tx *sql.Tx, s *State, day string) error {
	done, err := rowsOf(tx, `SELECT g.name FROM finance_goals g JOIN finance_savings m ON m.goal=g.id WHERE g.status='active' AND m.day<=? GROUP BY g.id HAVING sum(m.delta)>=g.target ORDER BY g.id`, func(r *sql.Rows, name *string) error { return r.Scan(name) }, day)
	if err != nil {
		return err
	}
	s.Alerts = []string{}
	for _, name := range done {
		s.Alerts = append(s.Alerts, name+" · 储蓄目标已达成")
	}
	s.Budgets, err = rowsOf(tx, `SELECT b.id,b.info,b.amount,coalesce((SELECT sum(CASE WHEN t.kind='refund' AND t.budget THEN -t.amount WHEN t.kind='expense' AND t.budget THEN t.amount WHEN b.category IS NULL AND t.kind='repay' THEN t.interest WHEN b.category IS NULL THEN t.fee ELSE 0 END) FROM finance_transactions t WHERE t.deleted=0 AND t.book=1 AND t.day BETWEEN json_extract(b.info,'$.from') AND json_extract(b.info,'$.to') AND (b.category IS NULL OR t.category=b.category OR t.category IN (SELECT id FROM finance_categories WHERE parent=b.category))),0) FROM finance_budgets b ORDER BY b.id DESC`, func(r *sql.Rows, b *Budget) error {
		var id, n, used int64
		var info string
		if e := r.Scan(&id, &info, &n, &used); e != nil {
			return e
		}
		if e := json.Unmarshal([]byte(info), b); e != nil {
			return e
		}
		b.ID = id
		b.Amount = Money(n)
		b.Used = Money(used)
		if s.Settings.BudgetAlerts && b.From <= day && day <= b.To && used >= (n*b.Threshold+99)/100 {
			state := "接近预算"
			if used > n {
				state = "已超支"
			} else if used == n {
				state = "预算用尽"
			}
			s.Alerts = append(s.Alerts, b.Name+" · "+state)
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.Templates, err = rowsOf(tx, "SELECT id,info FROM finance_templates ORDER BY id DESC", func(r *sql.Rows, t *Template) error {
		var id int64
		var info string
		if e := r.Scan(&id, &info); e != nil {
			return e
		}
		e := json.Unmarshal([]byte(info), t)
		t.ID = id
		return e
	})
	if err != nil {
		return err
	}
	s.Schedules, err = rowsOf(tx, "SELECT id,info FROM finance_schedules ORDER BY id DESC", scanSchedule)
	if err != nil {
		return err
	}
	s.Runs, err = rowsOf(tx, "SELECT schedule,day,status,coalesce(tx,0) FROM finance_schedule_runs ORDER BY day DESC,schedule DESC", func(r *sql.Rows, x *Run) error { return r.Scan(&x.ScheduleID, &x.Date, &x.Status, &x.TransactionID) })
	if err != nil {
		return err
	}
	names := make(map[int64]string)
	for _, plan := range s.Schedules {
		if sub := plan.Subscription; sub != nil {
			names[plan.ID] = plan.Name
			if subscriptionSoon(plan, day) {
				message := " 到期，未开启自动续费"
				if sub.AutoRenew {
					message = " 预计扣费"
				}
				s.Alerts = append(s.Alerts, plan.Name+" · "+plan.Next+message)
			}
		}
		if !plan.Paused && plan.Next != "" && plan.Next+" "+plan.Time < day+" "+s.Clock {
			s.Alerts = append(s.Alerts, plan.Name+" · 周期任务待补记，若持续未执行请检查账户、分类或剩余本金")
		}
	}
	for _, l := range s.Loans {
		if l.DueDate != "" && l.DueDate <= day && cents(l.Remaining) > 0 {
			s.Alerts = append(s.Alerts, l.Party+" · 借贷已到期")
		}
	}
	pending := map[int64]bool{}
	for i := range s.Runs {
		run := &s.Runs[i]
		if name, ok := names[run.ScheduleID]; ok {
			run.Status, _ = subscriptionRunStatus(run.Status)
			if !pending[run.ScheduleID] && run.Status == "pending" {
				s.Alerts = append(s.Alerts, name+" · 有订阅付款待核对")
				pending[run.ScheduleID] = true
			}
			if run.Status == "expired" && run.Date == day {
				s.Alerts = append(s.Alerts, name+" · 订阅已到期")
			}
			continue
		}
		if run.Status == "remind" && run.Date == day {
			for _, v := range s.Schedules {
				if v.ID == run.ScheduleID {
					s.Alerts = append(s.Alerts, v.Name+" · 今天需要记账")
				}
			}
		}
	}
	for _, a := range s.Accounts {
		if !a.Archived && a.RepaymentDay > 0 && cents(a.Balance) < 0 && monthDay(day, a.RepaymentDay) == day {
			s.Alerts = append(s.Alerts, a.Name+" · 今天是还款日")
		}
	}
	if s.Settings.Reminders {
		var n int
		if e := tx.QueryRow("SELECT count(*) FROM finance_transactions WHERE deleted=0 AND day=?", day).Scan(&n); e != nil {
			return e
		}
		if n == 0 {
			s.Alerts = append(s.Alerts, "今天尚未记账")
		}
	}
	return nil
}
func saveBudget(tx *sql.Tx, b Budget) error {
	n, e := ParseMoney(b.Amount)
	if e != nil || n <= 0 || n > 100000000000 || !validName(b.Name) || !validDate(b.From) || !validDate(b.To) || b.From > b.To || !oneOf(b.Kind, "month year category custom") || b.Threshold < 1 || b.Threshold > 100 || b.Kind == "category" && b.CategoryID == 0 || b.CategoryID != 0 && !categoryOK(tx, b.CategoryID, "expense") {
		return invalid
	}
	b.Used = ""
	b.Amount = Money(n)
	if b.ID != 0 {
		return updated(tx.Exec("UPDATE finance_budgets SET info=?,category=?,amount=?,updated=unixepoch() WHERE id=?", encode(b), ref(b.CategoryID), n, b.ID))
	}
	_, e = tx.Exec("INSERT INTO finance_budgets(info,category,amount) VALUES(?,?,?)", encode(b), ref(b.CategoryID), n)
	return e
}
func savePlan(tx *sql.Tx, table string, id int64, x any) error {
	if id != 0 {
		return updated(tx.Exec("UPDATE finance_"+table+" SET info=?,updated=unixepoch() WHERE id=?", encode(x), id))
	}
	_, e := tx.Exec("INSERT INTO finance_"+table+"(info) VALUES(?)", encode(x))
	return e
}
func prepare(tx *sql.Tx, t *Transaction, date string) error {
	t.ID = 0
	t.Version = 0
	t.RequestID = ""
	t.Source = ""
	t.Attachment = ""
	t.HasAttachment = false
	t.RuleKeyword = ""
	t.Date = date
	t.Entries = nil
	if !oneOf(t.Type, "expense income transfer repay collect") {
		return errors.New("请选择收支、转账或归还本金")
	}
	_, _, _, e := normalize(tx, t, "schedule")
	return e
}
func saveTemplate(tx *sql.Tx, v Template) error {
	if !validName(v.Name) {
		return invalid
	}
	s, e := settings(tx)
	if e != nil {
		return e
	}
	if e := prepare(tx, &v.Transaction, today(s)); e != nil {
		return e
	}
	return savePlan(tx, "templates", v.ID, v)
}
func scanSchedule(r *sql.Rows, s *Schedule) error {
	var id int64
	var info string
	if e := r.Scan(&id, &info); e != nil {
		return e
	}
	e := json.Unmarshal([]byte(info), s)
	s.ID = id
	return e
}
func monthDay(day string, n int64) string {
	first, _ := time.Parse(time.DateOnly, day[:7]+"-01")
	return first.AddDate(0, 0, min(int(n), first.AddDate(0, 1, -1).Day())-1).Format(time.DateOnly)
}
func advance(s Schedule) string {
	anchor := s.Start
	if s.Subscription != nil && s.Subscription.Anchor != "" {
		anchor = s.Subscription.Anchor
	}
	start, _ := time.Parse(time.DateOnly, anchor)
	day, _ := time.Parse(time.DateOnly, s.Next)
	step := int(s.Interval)
	switch s.Unit {
	case "day":
		day = day.AddDate(0, 0, step)
	case "week":
		day = day.AddDate(0, 0, 7*step)
	default:
		months := map[string]int{"month": 1, "quarter": 3, "year": 12}[s.Unit] * step
		day = day.AddDate(0, months, 1-day.Day())
		day = day.AddDate(0, 0, min(start.Day(), day.AddDate(0, 1, -1).Day())-1)
	}
	next := day.Format(time.DateOnly)
	if !validDate(next) || s.End != "" && next > s.End {
		return ""
	}
	return next
}
func validSchedule(v Schedule) bool {
	return validName(v.Name) && validDate(v.Start) && (v.End == "" || validDate(v.End) && v.End >= v.Start) &&
		validTime(v.Time) && oneOf(v.Unit, "day week month quarter year") && v.Interval >= 1 && v.Interval <= 1000 && oneOf(v.Mode, "auto remind")
}
func saveSchedule(tx *sql.Tx, v Schedule) error {
	if v.Subscription != nil || !validSchedule(v) {
		return invalid
	}
	if v.ID != 0 {
		old, err := loadSchedule(tx, v.ID)
		if err != nil || old.Subscription != nil {
			return invalid
		}
	}
	if !v.Paused || v.ID == 0 {
		if e := prepare(tx, &v.Transaction, v.Start); e != nil {
			return e
		}
	}
	v.Next = v.Start
	var last string
	if e := tx.QueryRow("SELECT coalesce(max(day),'') FROM finance_schedule_runs WHERE schedule=?", v.ID).Scan(&last); e != nil {
		return e
	}
	for v.Next != "" && v.Next <= last {
		v.Next = advance(v)
	}
	if err := checkAutoPlan(tx, v); err != nil {
		return err
	}
	return savePlan(tx, "schedules", v.ID, v)
}

// 自动记账与人工确认共用同一周期请求编号，重试不能重复入账。
func postOccurrence(tx *sql.Tx, s Schedule, paidDate string) (int64, error) {
	t := s.Transaction
	t.ID, t.Version = 0, 0
	t.Date, t.Time = paidDate, s.Time
	t.RequestID = fmt.Sprintf("%d/%s", s.ID, s.Next)
	saved, err := post(tx, t, "schedule", 0)
	return saved.ID, err
}

// 每个到期日独立提交，失败保留该日等待修正。任务不依赖通知渠道。
func tick(db *sql.DB, id int64, now time.Time) (bool, error) {
	ran := false
	err := writeFunds(db, func(tx *sql.Tx) error {
		rows, e := rowsOf(tx, "SELECT id,info FROM finance_schedules WHERE id=?", scanSchedule, id)
		if e != nil || len(rows) == 0 {
			return e
		}
		s := rows[0]
		if s.Paused || s.Next == "" || s.Next+" "+s.Time > now.Format("2006-01-02 15:04") {
			return nil
		}
		status, tid := s.Mode, int64(0)
		if s.Subscription != nil {
			status, tid, e = subscriptionDue(tx, s)
			if e != nil {
				return e
			}
		}
		if status == "auto" {
			tid, e = postOccurrence(tx, s, s.Next)
			if e != nil {
				return e
			}
		}
		if s.Subscription != nil {
			status = subscriptionSnapshot(status, s.Transaction)
			s.Subscription.Version++
		}
		if _, e = tx.Exec("INSERT INTO finance_schedule_runs(schedule,day,status,tx) VALUES(?,?,?,?)", id, s.Next, status, ref(tid)); e != nil {
			return e
		}
		s.Next = advance(s)
		if s.Subscription != nil && (!s.Subscription.AutoRenew || s.Next == "") {
			s.Next, s.Subscription.Status, s.Paused = "", "expired", true
		}
		ran = true
		return savePlan(tx, "schedules", s.ID, s)
	})
	return ran, err
}
func RunDue(db *sql.DB, now time.Time) error {
	return runDue(context.Background(), db, now)
}

func runDue(ctx context.Context, db *sql.DB, now time.Time) error {
	s, e := settings(db)
	if e != nil {
		return e
	}
	ids, e := rowsOf(db, "SELECT id FROM finance_schedules WHERE NOT json_extract(info,'$.paused') AND json_extract(info,'$.next')!='' AND json_extract(info,'$.next')<=?", func(r *sql.Rows, id *int64) error { return r.Scan(id) }, now.In(location(s)).Format(time.DateOnly))
	if e != nil {
		return e
	}
	var failures error
	for _, id := range ids {
		for i := 0; i < 100; i++ {
			// 已开始的日期仍独立提交，停服时不再开始下一个到期日。
			if ctx.Err() != nil {
				return errors.Join(failures, ctx.Err())
			}
			ran, e := tick(db, id, now.In(location(s)))
			if e != nil {
				failures = errors.Join(failures, e)
				break
			}
			if !ran {
				break
			}
		}
	}
	return failures
}
func Scheduler(ctx context.Context, db *sql.DB, job *jobs.Job) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	defer job.Stop()
	for ctx.Err() == nil {
		scheduleOnce(ctx, db, job, time.Now)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func scheduleOnce(ctx context.Context, db *sql.DB, job *jobs.Job, clock func() time.Time) {
	now := clock()
	ready, err := checkReady(ctx, db)
	if ctx.Err() != nil || err == nil && !ready {
		return
	}
	job.Start(now)
	if err == nil {
		err = runDue(ctx, db, now)
		if ctx.Err() != nil {
			return
		}
	}
	job.Finish(clock(), err)
}
