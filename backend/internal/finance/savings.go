package finance

import (
	"database/sql"
	"errors"
	"time"
)

// 已存只从分配流水汇总，不能作为独立资产或由客户端直接覆盖。
type SavingGoal struct {
	ID            int64        `json:"id"`
	Version       int64        `json:"version"`
	Name          string       `json:"name"`
	Target        string       `json:"target"`
	Saved         string       `json:"saved"`
	Start         string       `json:"start"`
	Due           string       `json:"due"`
	AccountID     int64        `json:"accountId"`
	Icon          string       `json:"icon"`
	Note          string       `json:"note"`
	Status        string       `json:"status"`
	Completed     bool         `json:"completed"`
	Percent       float64      `json:"percent"`
	Remaining     string       `json:"remaining"`
	Days          int          `json:"days"`
	Daily         string       `json:"daily"`
	Monthly       string       `json:"monthly"`
	EstimatedDate string       `json:"estimatedDate"`
	Allocations   []allocation `json:"allocations"`
}

type allocation struct {
	AccountID int64  `json:"accountId"`
	Amount    string `json:"amount"`
}
type savingFund struct {
	AccountID int64  `json:"accountId"`
	Available string `json:"available"`
	Reserved  string `json:"reserved"`
}
type SavingsData struct {
	Goals []SavingGoal `json:"goals"`
	Funds []savingFund `json:"funds"`
}

type savingRecord struct {
	ID            int64  `json:"id"`
	Kind          string `json:"kind"`
	Date          string `json:"date"`
	Amount        string `json:"amount"`
	Balance       string `json:"balance"`
	AccountID     int64  `json:"accountId"`
	FromAccountID int64  `json:"fromAccountId"`
	TransactionID int64  `json:"transactionId"`
	Note          string `json:"note"`
}

func savingHistory(q reader, id int64) ([]savingRecord, error) {
	if id <= 0 {
		return nil, invalid
	}
	var sum int64
	return rowsOf(q, `SELECT m.id,m.kind,m.day,m.delta,m.account,coalesce(t.account,0),coalesce(m.tx,0),m.note
 FROM finance_savings m LEFT JOIN finance_transactions t ON t.id=m.tx WHERE m.goal=? ORDER BY m.day,m.id`, func(r *sql.Rows, m *savingRecord) error {
		var delta int64
		if err := r.Scan(&m.ID, &m.Kind, &m.Date, &delta, &m.AccountID, &m.FromAccountID, &m.TransactionID, &m.Note); err != nil {
			return err
		}
		sum += delta
		m.Amount, m.Balance = Money(abs(delta)), Money(sum)
		return nil
	}, id)
}

func savingProgress(g *SavingGoal, day string, target, saved, initial int64) {
	gap := max(0, target-saved)
	g.Target, g.Saved, g.Remaining = Money(target), Money(saved), Money(gap)
	g.Completed = gap == 0
	// 未达标的进度向下截取两位，不能将差一分钱的目标显示成已达成。
	g.Percent = float64(min(target, saved)*10000/target) / 100
	now, _ := time.Parse(time.DateOnly, day)
	start, _ := time.Parse(time.DateOnly, g.Start)
	due, _ := time.Parse(time.DateOnly, g.Due)
	g.Days = max(0, int((due.Unix()-now.Unix())/86400))
	if g.Completed {
		g.Daily, g.Monthly = "0.00", "0.00"
		return
	}
	if day <= g.Due {
		first := now
		if start.After(now) {
			first = start
		}
		days := (due.Unix()-first.Unix())/86400 + 1
		months := int64((due.Year()-first.Year())*12 + int(due.Month()-first.Month()) + 1)
		g.Daily = Money((gap + days - 1) / days)
		g.Monthly = Money((gap + months - 1) / months)
	}
	// 初始存量不是新增储蓄。按经过的自然日计算净存入速度，不足一天不预测。
	elapsed := (now.Unix() - start.Unix()) / 86400
	if speed := saved - initial; elapsed > 0 && speed > 0 && g.Status == "active" {
		days := 1 + (gap*elapsed-1)/speed
		if days <= int64(366*(9999-now.Year())) {
			estimate := now.AddDate(0, 0, int(days))
			if estimate.Year() <= 9998 {
				g.EstimatedDate = estimate.Format(time.DateOnly)
			}
		}
	}
}

func savingGoals(q reader, day string, id int64) ([]SavingGoal, error) {
	goals, err := rowsOf(q, `SELECT g.id,g.version,g.name,g.target,g.start,g.due,coalesce(g.account,0),g.icon,g.note,g.status,
 coalesce(sum(m.delta),0),coalesce(sum(CASE WHEN m.kind='initial' THEN m.delta ELSE 0 END),0)
 FROM finance_goals g LEFT JOIN finance_savings m ON g.id=m.goal AND m.day<=?
 WHERE (?=0 OR g.id=?) GROUP BY g.id ORDER BY g.status='archived',g.due,g.id`, func(r *sql.Rows, g *SavingGoal) error {
		var target, saved, initial int64
		if err := r.Scan(&g.ID, &g.Version, &g.Name, &target, &g.Start, &g.Due, &g.AccountID, &g.Icon, &g.Note, &g.Status, &saved, &initial); err != nil {
			return err
		}
		g.Allocations = []allocation{}
		savingProgress(g, day, target, saved, initial)
		return nil
	}, day, id, id)
	if err != nil || len(goals) == 0 {
		return goals, err
	}
	byID := make(map[int64]*SavingGoal, len(goals))
	for i := range goals {
		byID[goals[i].ID] = &goals[i]
	}
	rows, err := q.Query(`SELECT goal,account,sum(delta) FROM finance_savings WHERE day<=? AND (?=0 OR goal=?) GROUP BY goal,account HAVING sum(delta)>0 ORDER BY goal,account`, day, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var goal, account, n int64
		if err = rows.Scan(&goal, &account, &n); err != nil {
			return nil, err
		}
		g := byID[goal]
		if g == nil {
			return nil, invalid
		}
		g.Allocations = append(g.Allocations, allocation{account, Money(n)})
	}
	return goals, rows.Err()
}

func savingAccount(a Account, day string) bool {
	return !a.Archived && a.Nature == "asset" && a.Kind != "history" && a.OpeningDate <= day
}

// Savings 在同一快照内查询目标和各账户可用余额，不修改账本。
func Savings(db *sql.DB) (SavingsData, error) {
	data := SavingsData{Funds: []savingFund{}}
	tx, err := db.Begin()
	if err != nil {
		return data, err
	}
	defer tx.Rollback()
	s, err := settings(tx)
	if err != nil {
		return data, err
	}
	day := today(s)
	if data.Goals, err = savingGoals(tx, day, 0); err != nil {
		return data, err
	}
	accounts, err := balances(tx, day, false)
	if err != nil {
		return data, err
	}
	reserved := map[int64]int64{}
	for _, g := range data.Goals {
		for _, v := range g.Allocations {
			reserved[v.AccountID] += cents(v.Amount)
		}
	}
	for _, a := range accounts {
		if !savingAccount(a, day) {
			continue
		}
		n, err := ParseMoney(a.Balance)
		if err != nil {
			return data, errors.New("账户余额超出可分配范围")
		}
		held := reserved[a.ID]
		data.Funds = append(data.Funds, savingFund{a.ID, Money(max(0, n-held)), Money(held)})
	}
	return data, nil
}
