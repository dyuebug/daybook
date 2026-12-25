package finance

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

func sameMerchant(name string, t Transaction) bool {
	compact := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }
	label := compact(name)
	return label != "" && label != "支出" && (label == compact(t.Title) || label == compact(t.Merchant))
}

// 只复用唯一且明确的对应账单。相同金额、不同商家的支出不能自动认定为同一笔。
func findPayment(tx *sql.Tx, expected Transaction, day string) (int64, string, error) {
	from, to := paymentWindow(day)
	rows, err := rowsOf(tx, "SELECT "+txCols+` FROM finance_transactions
        WHERE book=1 AND deleted=0 AND kind='expense' AND account=? AND day BETWEEN ? AND ?
        AND NOT EXISTS(SELECT 1 FROM finance_schedule_runs WHERE tx=finance_transactions.id)
        ORDER BY day,id`, scanTransaction, expected.AccountID, from, to)
	if err != nil {
		return 0, "", err
	}
	var matched int64
	var candidates []string
	for _, t := range rows {
		same := sameMerchant(expected.Title, t)
		if !same && (t.Amount != expected.Amount || (t.Date != day && t.Source != "import")) {
			continue
		}
		if same && t.Amount == expected.Amount {
			if matched != 0 {
				matched = -1
			} else {
				matched = t.ID
			}
		}
		if len(candidates) < 5 {
			candidates = append(candidates, fmt.Sprintf("#%d %s %s 元", t.ID, t.Title, t.Amount))
		}
	}
	if matched > 0 {
		return matched, "", nil
	}
	return 0, strings.Join(candidates, "、"), nil
}

type importSubscription struct {
	schedule int64
	day, raw string
	payment  Transaction
	paid     bool
}

// 每个文件在事务内读取一次匹配索引，预览和提交各自重新构建，不以预览结果代替最终校验。
type subscriptionIndex map[int64]map[string][]importSubscription

func (idx subscriptionIndex) add(x importSubscription) {
	id := x.payment.AccountID
	if idx[id] == nil {
		idx[id] = make(map[string][]importSubscription)
	}
	idx[id][x.day] = append(idx[id][x.day], x)
}
func importSubscriptions(tx *sql.Tx) (subscriptionIndex, error) {
	idx := subscriptionIndex{}
	rows, err := tx.Query(`SELECT r.schedule,r.day,r.status,coalesce(t.info,'')
    FROM finance_schedule_runs r JOIN finance_schedules s ON s.id=r.schedule
    LEFT JOIN finance_transactions t ON t.id=r.tx
    WHERE json_extract(s.info,'$.subscription') IS NOT NULL AND (t.deleted=0 OR r.tx IS NULL)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x importSubscription
		var info string
		if err = rows.Scan(&x.schedule, &x.day, &x.raw, &info); err != nil {
			return nil, err
		}
		if info == "" {
			if status, _ := subscriptionRunStatus(x.raw); status != "pending" {
				continue
			}
			if x.payment, err = pendingPayment(x.raw); err != nil {
				return nil, err
			}
		} else {
			if err = json.Unmarshal([]byte(info), &x.payment); err != nil {
				return nil, err
			}
			x.paid = true
			if x.payment.Date != x.day {
				idx.add(x)
				x.day = x.payment.Date
			}
		}
		idx.add(x)
	}
	return idx, rows.Err()
}

func (idx subscriptionIndex) match(t Transaction) (importSubscription, string) {
	if t.Type != "expense" || len(idx[t.AccountID]) == 0 {
		return importSubscription{}, ""
	}
	from, to := paymentWindow(t.Date)
	var pending []importSubscription
	var warning string
	for _, day := range []string{t.Date, from, to} {
		for _, x := range idx[t.AccountID][day] {
			same := sameMerchant(x.payment.Title, t)
			equal := x.payment.Amount == t.Amount
			if x.paid && (same || equal) {
				warning = "疑似重复订阅「" + x.payment.Title + "」已入账，默认跳过"
				if same && equal {
					return importSubscription{}, warning
				}
			}
			if !x.paid && same && equal {
				pending = append(pending, x)
			}
		}
	}
	if len(pending) == 1 {
		return pending[0], ""
	}
	return importSubscription{}, warning
}

func (idx subscriptionIndex) link(tx *sql.Tx, x importSubscription, t Transaction) error {
	if x.schedule == 0 {
		return nil
	}
	if tx != nil {
		if err := updated(tx.Exec(`UPDATE finance_schedule_runs SET status=?,tx=? WHERE schedule=? AND day=? AND status=? AND tx IS NULL`,
			subscriptionSnapshot("matched", x.payment), t.ID, x.schedule, x.day, x.raw)); err != nil {
			return err
		}
	}
	list := idx[x.payment.AccountID][x.day]
	for i := range list {
		if list[i].schedule == x.schedule {
			list[i].paid = true
		}
	}
	return nil
}

// 固定开销报表按真实关联识别导入和手动支付，保留原有交易来源及导入批次。
func markSubscriptions(tx *sql.Tx, items []Transaction, from, to string) error {
	rows, err := tx.Query(`SELECT r.tx,r.schedule FROM finance_schedule_runs r
        JOIN finance_transactions t ON t.id=r.tx JOIN finance_schedules s ON s.id=r.schedule
        WHERE t.deleted=0 AND t.day BETWEEN ? AND ? AND json_extract(s.info,'$.subscription') IS NOT NULL`, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	linked := map[int64]int64{}
	for rows.Next() {
		var id, plan int64
		if err = rows.Scan(&id, &plan); err != nil {
			return err
		}
		linked[id] = plan
	}
	for i := range items {
		items[i].SubscriptionID = linked[items[i].ID]
	}
	return rows.Err()
}
