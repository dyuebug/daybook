package finance

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

type goalInput struct {
	ID, Version, AccountID, InitialAccountID                         int64
	Name, Target, Start, Due, Icon, Note, Status, Initial, RequestID string
}
type savingMove struct {
	ID, Version, AccountID, FromAccountID int64
	Kind, Amount, Date, Note, RequestID   string
}

var savingLocked = errors.New("储蓄转账关联目标历史，请在储蓄目标中取出，再按需转回原账户")
var goalStale = errors.New("储蓄目标已变更，请刷新后再试")
var goalFunds = errors.New("账户可用余额不足或已分配给储蓄目标，请先取出对应金额并核对日期")
var goalAccount = errors.New("请选择在此日期已启用的资产账户")

func validGoal(name, icon, note, start, due string) bool {
	return validName(name) && len(icon) <= 32 && len(note) <= 3000 && validDate(start) && validDate(due) && start <= due
}

func getSavingGoal(tx *sql.Tx, day string, id int64) (SavingGoal, error) {
	if id <= 0 {
		return SavingGoal{}, goalStale
	}
	goals, err := savingGoals(tx, day, id)
	if err != nil {
		return SavingGoal{}, err
	}
	if len(goals) != 1 {
		return SavingGoal{}, goalStale
	}
	return goals[0], nil
}

func saveGoal(db *sql.DB, p goalInput) (SavingGoal, error) {
	var result SavingGoal
	err := writeFunds(db, func(tx *sql.Tx) error {
		s, err := settings(tx)
		if err != nil {
			return err
		}
		day := today(s)
		p.Name = strings.TrimSpace(p.Name)
		if p.Status == "" {
			p.Status = "active"
		}
		target, err := ParseMoney(p.Target)
		if err != nil || target < 1 || target > 100000000000 {
			return errors.New("目标金额须在 0.01 至 10 亿元之间")
		}
		if !validGoal(p.Name, p.Icon, p.Note, p.Start, p.Due) || !oneOf(p.Status, "active paused archived") || !validName(p.RequestID) {
			return errors.New("请检查目标名称、起止日期、图标或备注")
		}
		if p.AccountID != 0 {
			a, err := active(tx, p.AccountID)
			if err != nil || !savingAccount(a, day) {
				return goalAccount
			}
		}
		if p.ID == 0 {
			if p.Status != "active" || p.Version != 0 {
				return invalid
			}
			var existing int64
			err = tx.QueryRow("SELECT id FROM finance_goals WHERE request=?", p.RequestID).Scan(&existing)
			if err == nil {
				result, err = getSavingGoal(tx, day, existing)
				if err == nil && result.Name != p.Name {
					return goalStale
				}
				return err
			}
			if err != sql.ErrNoRows {
				return err
			}
			if err = createGoal(tx, &p, target, day); err != nil {
				return err
			}
		} else {
			if err = updateGoal(tx, p, target, day); err != nil {
				return err
			}
		}
		result, err = getSavingGoal(tx, day, p.ID)
		return err
	})
	return result, err
}

func createGoal(tx *sql.Tx, p *goalInput, target int64, day string) error {
	n, err := optMoney(p.Initial)
	if err != nil || n < 0 || n > 100000000000 {
		return errors.New("初始已存金额须在 0 至 10 亿元之间")
	}
	err = tx.QueryRow(`INSERT INTO finance_goals(name,target,start,due,account,icon,note,status,request) VALUES(?,?,?,?,?,?,?,?,?) RETURNING id`, p.Name, target, p.Start, p.Due, ref(p.AccountID), p.Icon, p.Note, p.Status, p.RequestID).Scan(&p.ID)
	if err != nil || n == 0 {
		return err
	}
	if p.Start > day {
		return errors.New("尚未开始的目标不能设置已存金额")
	}
	account := p.InitialAccountID
	if account == 0 {
		account = p.AccountID
	}
	if p.AccountID != 0 && account != p.AccountID {
		return goalAccount
	}
	a, err := active(tx, account)
	if err != nil || !savingAccount(a, day) {
		return goalAccount
	}
	_, err = tx.Exec("INSERT INTO finance_savings(goal,account,day,kind,delta,note,request) VALUES(?,?,?,'initial',?,'',?)", p.ID, account, day, n, p.RequestID)
	return err
}

func updateGoal(tx *sql.Tx, p goalInput, target int64, day string) error {
	prev, err := getSavingGoal(tx, day, p.ID)
	if err != nil {
		return err
	}
	if prev.Version != p.Version {
		return goalStale
	}
	if p.Initial != "" && p.Initial != "0" && p.Initial != "0.00" {
		return errors.New("请通过存入或取出调整已存金额")
	}
	var first string
	var held int64
	if err = tx.QueryRow("SELECT coalesce(min(day),''),coalesce(sum(delta),0) FROM finance_savings WHERE goal=?", p.ID).Scan(&first, &held); err != nil {
		return err
	}
	if prev.AccountID != p.AccountID && (held > 0 || len(prev.Allocations) > 0) {
		return errors.New("请先取出已分配金额再更换关联账户")
	}
	if first != "" && first < p.Start {
		return errors.New("开始日期不能晚于首笔储蓄记录")
	}
	return updated(tx.Exec(`UPDATE finance_goals SET name=?,target=?,start=?,due=?,account=?,icon=?,note=?,status=?,version=version+1 WHERE id=? AND version=?`, p.Name, target, p.Start, p.Due, ref(p.AccountID), p.Icon, p.Note, p.Status, p.ID, p.Version))
}

func moveSaving(db *sql.DB, p savingMove) (SavingGoal, error) {
	var result SavingGoal
	n, err := ParseMoney(p.Amount)
	if err != nil || n <= 0 || n > 100000000000 {
		return result, errors.New("存取金额须在 0.01 至 10 亿元之间")
	}
	if !oneOf(p.Kind, "deposit withdraw transfer") || !validName(p.RequestID) || !validDate(p.Date) || len(p.Note) > 3000 {
		return result, invalid
	}
	err = writeFunds(db, func(tx *sql.Tx) error {
		s, err := settings(tx)
		if err != nil {
			return err
		}
		now := time.Now().In(location(s))
		day := now.Format(time.DateOnly)
		g, err := getSavingGoal(tx, day, p.ID)
		if err != nil {
			return err
		}
		if p.AccountID == 0 {
			p.AccountID = g.AccountID
		}
		if p.Kind == "withdraw" {
			n = -n
		}
		// 网络重试在版本校验前去重，不能借用别的请求编号再次分配。
		var same bool
		err = tx.QueryRow(`SELECT m.goal=? AND m.kind=? AND m.delta=? AND m.day=? AND m.account=? AND coalesce(t.account,0)=? AND m.note=?
 FROM finance_savings m LEFT JOIN finance_transactions t ON t.id=m.tx WHERE m.request=?`, p.ID, p.Kind, n, p.Date, p.AccountID, p.FromAccountID, p.Note, p.RequestID).Scan(&same)
		if err == nil {
			if !same {
				return goalStale
			}
			result = g
			return nil
		}
		if err != sql.ErrNoRows {
			return err
		}
		if g.Version != p.Version {
			return goalStale
		}
		if p.Date < g.Start || p.Date > day {
			return errors.New("存取日期须在目标开始日至今天之间")
		}
		if g.Status != "active" && n > 0 {
			return errors.New("请先恢复目标再存入")
		}
		if err = recordSaving(tx, g, p, n, now.Format("15:04")); err != nil {
			return err
		}
		result, err = getSavingGoal(tx, day, p.ID)
		return err
	})
	return result, err
}

func recordSaving(tx *sql.Tx, g SavingGoal, p savingMove, n int64, clock string) error {
	account, err := active(tx, p.AccountID)
	if err != nil || !savingAccount(account, p.Date) || g.AccountID != 0 && p.AccountID != g.AccountID {
		return goalAccount
	}
	var tid int64
	if p.Kind == "transfer" {
		if g.AccountID == 0 || p.FromAccountID == p.AccountID {
			return errors.New("请选择与目标关联账户不同的转出账户")
		}
		source, err := active(tx, p.FromAccountID)
		if err != nil || !savingAccount(source, p.Date) {
			return goalAccount
		}
		if source.IncludeInAssets != account.IncludeInAssets {
			return errors.New("转出和转入账户的计入总资产设置需相同")
		}
		// 转账与分配共用事务和幂等键，转账的两条分录由统一记账服务生成。
		v, err := post(tx, Transaction{Type: "transfer", AccountID: p.FromAccountID, ToAccountID: p.AccountID, Amount: p.Amount, Date: p.Date, Time: clock, Title: "储蓄转入 · " + g.Name, Note: p.Note, RequestID: p.RequestID}, "savings", 0)
		if err != nil {
			return err
		}
		tid = v.ID
	} else if p.FromAccountID != 0 {
		return invalid
	}
	if _, err = tx.Exec("INSERT INTO finance_savings(goal,account,day,kind,delta,tx,note,request) VALUES(?,?,?,?,?,?,?,?)", g.ID, p.AccountID, p.Date, p.Kind, n, ref(tid), p.Note, p.RequestID); err != nil {
		return err
	}
	var negative bool
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM (SELECT sum(delta) OVER (ORDER BY day,id) AS balance FROM finance_savings WHERE goal=? AND account=?) WHERE balance<0)`, g.ID, p.AccountID).Scan(&negative)
	if err != nil {
		return err
	}
	if negative {
		return errors.New("取出金额超过该目标在所选账户的已存余额，请核对日期")
	}
	return updated(tx.Exec("UPDATE finance_goals SET version=version+1 WHERE id=? AND version=?", g.ID, g.Version))
}
