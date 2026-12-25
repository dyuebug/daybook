package finance

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// 订阅沿用周期任务的执行游标。商家续费与本地记账是两个独立选项。
type Subscription struct {
	Status     string `json:"status"`
	AutoRenew  bool   `json:"autoRenew"`
	RemindDays int64  `json:"remindDays"`
	Version    int64  `json:"version"`
	Anchor     string `json:"anchor"`
}

type subscriptionResolution struct {
	ID, TransactionID      int64
	Date, Action, PaidDate string
	Separate               bool
}

var subscriptionChanged = errors.New("订阅或本期付款已变更，请刷新后重试")

func loadSchedule(tx *sql.Tx, id int64) (Schedule, error) {
	rows, err := rowsOf(tx, "SELECT id,info FROM finance_schedules WHERE id=?", scanSchedule, id)
	if err != nil {
		return Schedule{}, err
	}
	if len(rows) != 1 {
		return Schedule{}, invalid
	}
	return rows[0], nil
}

func validSubscription(v Schedule) bool {
	sub := v.Subscription
	t := v.Transaction
	n, err := ParseMoney(t.Amount)
	return sub != nil && validSchedule(v) && v.End == "" && oneOf(v.Unit, "month quarter year") && v.Interval <= 12 &&
		sub.RemindDays >= 0 && sub.RemindDays <= 365 && sub.Version > 0 && validDate(sub.Anchor) &&
		oneOf(sub.Status, "active paused cancelled expired") && v.Paused == (sub.Status != "active") &&
		(v.Next == "" && sub.Status == "expired" || validDate(v.Next) && v.Next >= v.Start && sub.Status != "expired") &&
		(sub.AutoRenew || v.Mode == "remind") && t.Type == "expense" && t.AccountID > 0 && t.CategoryID > 0 &&
		t.ID == 0 && t.Title == v.Name && t.IncludeInStats && t.IncludeInBudget && len(t.Note) <= 3000 &&
		err == nil && n > 0 && n <= 100000000000
}

func saveSubscription(db *sql.DB, v Schedule) (Schedule, error) {
	if v.Subscription == nil || v.Transaction.Type != "" && v.Transaction.Type != "expense" {
		return Schedule{}, invalid
	}
	sub := *v.Subscription
	v.Subscription = &sub
	v.Name = strings.TrimSpace(v.Name)
	if sub.Status == "" {
		sub.Status = "active"
	}
	if v.Time == "" {
		v.Time = "00:00"
	}
	if v.Mode == "" || !sub.AutoRenew {
		v.Mode = "remind"
	}
	if v.Interval == 0 {
		v.Interval = 1
	}
	v.Paused = sub.Status != "active"
	if v.ID < 0 || v.Next == "" || sub.Status == "expired" || v.Next < v.Start {
		return Schedule{}, errors.New("下次扣费或到期日期不得早于开始日期")
	}
	err := write(db, func(tx *sql.Tx) error {
		var stopOnly bool
		sub.Anchor = v.Next
		if v.ID == 0 && sub.Version != 0 {
			return subscriptionChanged
		}
		if v.ID != 0 {
			prev, err := loadSchedule(tx, v.ID)
			if err != nil || prev.Subscription == nil || prev.Subscription.Version != sub.Version {
				return subscriptionChanged
			}
			stopOnly = v.Paused && v.Next == prev.Next && v.Name == prev.Name && v.Start == prev.Start &&
				v.Unit == prev.Unit && v.Interval == prev.Interval && v.Time == prev.Time && v.Mode == prev.Mode &&
				sub.AutoRenew == prev.Subscription.AutoRenew && sub.RemindDays == prev.Subscription.RemindDays &&
				v.Transaction.AccountID == prev.Transaction.AccountID && v.Transaction.CategoryID == prev.Transaction.CategoryID &&
				v.Transaction.Amount == prev.Transaction.Amount && v.Transaction.Note == prev.Transaction.Note
			if v.Next == prev.Next {
				sub.Anchor = prev.Subscription.Anchor
			}
			var last string
			if err = tx.QueryRow("SELECT coalesce(max(day),'') FROM finance_schedule_runs WHERE schedule=?", v.ID).Scan(&last); err != nil {
				return err
			}
			if v.Next <= last {
				return errors.New("下次日期须晚于已处理的最后一期 " + last)
			}
			// 暂停期间不追扣。恢复时允许明确指定今天或以后的新扣费日。
			if prev.Paused && !v.Paused {
				cfg, err := settings(tx)
				if err != nil {
					return err
				}
				if v.Next < today(cfg) {
					return errors.New("恢复订阅时请将下次日期调整至今天或以后，避免补记暂停期间费用")
				}
			}
		}
		sub.Version++
		t := v.Transaction
		v.Transaction = Transaction{Type: "expense", AccountID: t.AccountID, CategoryID: t.CategoryID, Amount: t.Amount, Title: v.Name, Note: t.Note, Time: v.Time, IncludeInStats: true, IncludeInBudget: true}
		if !validSubscription(v) {
			return errors.New("请检查订阅名称、费用、周期、日期和提前提醒天数（0 至 365 天）")
		}
		if !stopOnly {
			if err := prepare(tx, &v.Transaction, v.Next); err != nil {
				return err
			}
		}
		if err := checkAutoPlan(tx, v); err != nil {
			return err
		}
		var exists bool
		err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM finance_schedules WHERE id!=? AND json_extract(info,'$.subscription') IS NOT NULL
            AND json_extract(info,'$.name')=? AND json_extract(info,'$.transaction.accountId')=? AND json_extract(info,'$.subscription.status') IN ('active','paused'))`, v.ID, v.Name, t.AccountID).Scan(&exists)
		if err != nil {
			return err
		}
		if exists && oneOf(sub.Status, "active paused") {
			return errors.New("该账户已有同名订阅，请编辑原订阅或使用不同名称")
		}
		if v.ID != 0 {
			return savePlan(tx, "schedules", v.ID, v)
		}
		return tx.QueryRow("INSERT INTO finance_schedules(info) VALUES(?) RETURNING id", encode(v)).Scan(&v.ID)
	})
	return v, err
}

// 沿用执行历史的状态列。保存到期时的金额和待确认的付款上下文，后续调价不回写历史。
type paymentSnapshot struct {
	Account, Category  int64
	Title, Note, Clock string
}

func subscriptionSnapshot(status string, t Transaction) string {
	raw := fmt.Sprintf("%s:%d", status, cents(t.Amount))
	if status == "pending" {
		raw += ":" + encode(paymentSnapshot{t.AccountID, t.CategoryID, t.Title, t.Note, t.Time})
	}
	return raw
}
func subscriptionRunStatus(raw string) (string, int64) {
	status, suffix, _ := strings.Cut(raw, ":")
	amount, _, _ := strings.Cut(suffix, ":")
	n, _ := strconv.ParseInt(amount, 10, 64)
	return status, n
}
func pendingPayment(raw string) (Transaction, error) {
	state, n := subscriptionRunStatus(raw)
	parts := strings.SplitN(raw, ":", 3)
	var v paymentSnapshot
	if state != "pending" || n <= 0 || n > 100000000000 || len(parts) != 3 || json.Unmarshal([]byte(parts[2]), &v) != nil || len(v.Note) > 3000 || !validName(v.Title) || !validTime(v.Clock) || v.Account <= 0 || v.Category <= 0 {
		return Transaction{}, subscriptionChanged
	}
	return Transaction{Type: "expense", Title: v.Title, Amount: Money(n), AccountID: v.Account, CategoryID: v.Category, Time: v.Clock, Note: v.Note, IncludeInStats: true, IncludeInBudget: true}, nil
}

func subscriptionDue(tx *sql.Tx, s Schedule) (string, int64, error) {
	if !validSubscription(s) {
		return "", 0, invalid
	}
	if !s.Subscription.AutoRenew {
		return "expired", 0, nil
	}
	id, possible, err := findPayment(tx, s.Transaction, s.Next)
	if err != nil {
		return "", 0, err
	}
	if id != 0 {
		return "matched", id, nil
	}
	if possible != "" || s.Mode == "remind" {
		return "pending", 0, nil
	}
	return "auto", 0, nil
}

func resolveSubscription(db *sql.DB, v subscriptionResolution) error {
	if !oneOf(v.Action, "pay skip") || !validDate(v.Date) || v.ID <= 0 || v.TransactionID < 0 || (v.TransactionID != 0 && v.Separate) {
		return invalid
	}
	return writeFunds(db, func(tx *sql.Tx) error {
		s, err := loadSchedule(tx, v.ID)
		if err != nil || s.Subscription == nil {
			return invalid
		}
		var raw string
		if err = tx.QueryRow("SELECT status FROM finance_schedule_runs WHERE schedule=? AND day=? AND tx IS NULL", v.ID, v.Date).Scan(&raw); err != nil {
			return subscriptionChanged
		}
		t, err := pendingPayment(raw)
		if err != nil {
			return err
		}
		s.Transaction, s.Next, s.Time = t, v.Date, t.Time
		status, id := "skipped", int64(0)
		if v.Action == "pay" {
			cfg, err := settings(tx)
			if err != nil {
				return err
			}
			if v.PaidDate == "" {
				v.PaidDate = v.Date
			}
			status, id, err = confirmPayment(tx, s, v, today(cfg))
			if err != nil {
				return err
			}
		}
		return updated(tx.Exec("UPDATE finance_schedule_runs SET status=?,tx=? WHERE schedule=? AND day=? AND status=? AND tx IS NULL", subscriptionSnapshot(status, t), ref(id), v.ID, v.Date, raw))
	})
}

func confirmPayment(tx *sql.Tx, s Schedule, v subscriptionResolution, day string) (string, int64, error) {
	if !validDate(v.PaidDate) || v.PaidDate > day {
		return "", 0, errors.New("付款日期不能晚于今天")
	}
	if v.TransactionID > 0 {
		t, err := get(tx, v.TransactionID, false)
		if err != nil || t.Deleted || t.Type != "expense" || t.AccountID != s.Transaction.AccountID || t.Date > day {
			return "", 0, errors.New("请选择该付款账户中已发生的有效支出")
		}
		var used bool
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM finance_schedule_runs WHERE tx=?)", t.ID).Scan(&used); err != nil {
			return "", 0, err
		}
		if used {
			return "", 0, errors.New("该笔付款已关联其他周期记录")
		}
		return "matched", t.ID, nil
	}
	if !v.Separate {
		id, possible, err := findPayment(tx, s.Transaction, v.PaidDate)
		if err != nil {
			return "", 0, err
		}
		if id != 0 {
			return "matched", id, nil
		}
		if possible != "" {
			return "", 0, errors.New("发现可能的已有付款 " + possible + "，请核对并指定账单编号，或确认是另一笔支出")
		}
	}
	id, err := postOccurrence(tx, s, v.PaidDate)
	return "paid", id, err
}

// 日期匹配采用账本自然日，跨午夜入账也能提示用户核对。
func paymentWindow(date string) (string, string) {
	d, _ := time.Parse(time.DateOnly, date)
	return d.AddDate(0, 0, -1).Format(time.DateOnly), d.AddDate(0, 0, 1).Format(time.DateOnly)
}

// 防止同一自动付款同时开在普通周期任务和订阅中。
func checkAutoPlan(tx *sql.Tx, v Schedule) error {
	if v.Mode != "auto" || v.Paused || v.Next == "" || v.Transaction.Type != "expense" {
		return nil
	}
	var conflict bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM finance_schedules WHERE id<>?
        AND NOT json_extract(info,'$.paused') AND json_extract(info,'$.mode')='auto'
        AND (json_extract(info,'$.subscription') IS NULL)=?
        AND json_extract(info,'$.transaction.type')='expense'
        AND json_extract(info,'$.transaction.accountId')=? AND json_extract(info,'$.next')=?
        AND json_extract(info,'$.name')=? )`, v.ID, v.Subscription != nil, v.Transaction.AccountID, v.Next, v.Name).Scan(&conflict)
	if err != nil {
		return err
	}
	if conflict {
		return errors.New("同账户同日已有同名自动记账，请先暂停原周期任务或订阅")
	}
	return nil
}

func mergePendingCategories(tx *sql.Tx, id, target int64) error {
	runs, err := rowsOf(tx, `SELECT schedule,day,status FROM finance_schedule_runs WHERE status LIKE 'pending:%'`, func(r *sql.Rows, x *Run) error { return r.Scan(&x.ScheduleID, &x.Date, &x.Status) })
	if err != nil {
		return err
	}
	for _, r := range runs {
		t, err := pendingPayment(r.Status)
		if err != nil {
			return err
		}
		if t.CategoryID != id {
			continue
		}
		t.CategoryID = target
		if _, err = tx.Exec("UPDATE finance_schedule_runs SET status=? WHERE schedule=? AND day=?", subscriptionSnapshot("pending", t), r.ScheduleID, r.Date); err != nil {
			return err
		}
	}
	return nil
}
