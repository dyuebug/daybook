package finance

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const txCols = "id,version,info,coalesce(category,0),stats,budget,deleted"

func scanTransaction(r *sql.Rows, t *Transaction) error {
	var data string
	var id, v, cat, deleted int64
	var stats, budget bool
	if e := r.Scan(&id, &v, &data, &cat, &stats, &budget, &deleted); e != nil {
		return e
	}
	if e := json.Unmarshal([]byte(data), t); e != nil {
		return e
	}
	t.ID = id
	t.Version = v
	t.CategoryID = cat
	t.IncludeInStats = stats
	t.IncludeInBudget = budget
	t.Deleted = deleted != 0
	return nil
}
func get(q reader, id int64, image bool) (Transaction, error) {
	ts, e := rowsOf(q, "SELECT "+txCols+" FROM finance_transactions WHERE id=?", scanTransaction, id)
	if e != nil {
		return Transaction{}, e
	}
	if len(ts) != 1 {
		return Transaction{}, errors.New("找不到该账单")
	}
	t := ts[0]
	if image && t.HasAttachment {
		e = q.QueryRow("SELECT image FROM finance_attachments WHERE tx=?", id).Scan(&t.Attachment)
	}
	return t, e
}
func Get(db *sql.DB, id int64) (Transaction, error) { return get(db, id, true) }

func balances(q reader, date string, exclusive bool) ([]Account, error) {
	cmp := "<="
	if exclusive {
		cmp = "<"
	}
	return rowsOf(q, `SELECT a.id,a.info,a.opening+coalesce((SELECT sum(e.delta) FROM finance_entries e JOIN finance_transactions t ON e.tx=t.id WHERE e.account=a.id AND t.deleted=0 AND t.day`+cmp+`?),0) FROM finance_accounts a ORDER BY json_extract(a.info,'$.sortOrder'),id`, func(r *sql.Rows, a *Account) error {
		var id, n int64
		var info string
		if e := r.Scan(&id, &info, &n); e != nil {
			return e
		}
		if e := json.Unmarshal([]byte(info), a); e != nil {
			return e
		}
		if a.OpeningDate > date || exclusive && a.OpeningDate == date {
			n = 0
		}
		a.ID = id
		a.Balance = Money(n)
		return nil
	}, date)
}
func loans(q reader, to string) ([]Loan, error) {
	return rowsOf(q, `SELECT t.id,t.kind,t.day,t.amount,t.account,t.info,coalesce((SELECT sum(p.amount) FROM finance_transactions p WHERE p.loan=t.id AND p.deleted=0 AND p.day<=?1),0) FROM finance_transactions t WHERE t.kind IN ('borrow','lend') AND t.deleted=0 AND t.day<=?1 ORDER BY t.day DESC,t.id DESC`, func(r *sql.Rows, l *Loan) error {
		var info string
		var amount, paid int64
		if e := r.Scan(&l.ID, &l.Type, &l.Date, &amount, &l.AccountID, &info, &paid); e != nil {
			return e
		}
		var t Transaction
		if e := json.Unmarshal([]byte(info), &t); e != nil {
			return e
		}
		l.Note = t.Note
		l.Party = t.Party
		l.DueDate = t.DueDate
		l.Amount = Money(amount)
		l.Paid = Money(paid)
		l.Remaining = Money(amount - paid)
		return nil
	}, to)
}

func totals(t Transaction) (income, expense int64) {
	if t.IncludeInStats {
		switch t.Type {
		case "income":
			income = cents(t.Amount)
		case "expense":
			expense = cents(t.Amount)
		case "refund":
			expense = -cents(t.Amount)
		}
	}
	expense += cents(t.Fee)
	if t.Type == "repay" {
		expense += cents(t.Interest)
	} else if t.Type == "collect" {
		income += cents(t.Interest)
	}
	return
}
func Report(db *sql.DB, from, to string) (ReportData, error) {
	var out ReportData
	if !Ready(db) {
		return out, ErrMigration
	}
	if !validDate(from) || !validDate(to) || from > to {
		return out, invalid
	}
	tx, e := db.Begin()
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	if out.Accounts, e = balances(tx, to, false); e != nil {
		return out, e
	}
	if out.Opening, e = balances(tx, from, true); e != nil {
		return out, e
	}
	ls, e := loans(tx, to)
	if e != nil {
		return out, e
	}
	out.Items, e = rowsOf(tx, "SELECT "+txCols+" FROM finance_transactions WHERE book=1 AND deleted=0 AND day BETWEEN ? AND ? ORDER BY day DESC,clock DESC,id DESC", scanTransaction, from, to)
	if e != nil {
		return out, e
	}
	if e = markSubscriptions(tx, out.Items, from, to); e != nil {
		return out, e
	}
	var assets, debt, income, expense int64
	for _, a := range out.Accounts {
		if !a.IncludeInAssets {
			continue
		}
		n := cents(a.Balance)
		if n < 0 {
			debt -= n
		} else {
			assets += n
		}
	}
	for _, l := range ls {
		if l.Type == "borrow" {
			debt += cents(l.Remaining)
		} else {
			assets += cents(l.Remaining)
		}
	}
	for _, t := range out.Items {
		i, x := totals(t)
		income += i
		expense += x
	}
	out.Assets = Money(assets)
	out.Liabilities = Money(debt)
	out.Net = Money(assets - debt)
	out.Income = Money(income)
	out.Expense = Money(expense)
	return out, nil
}

func filter(v url.Values) (string, []any, error) {
	if v.Get("to") != "" && v.Get("from") > v.Get("to") {
		return "", nil, invalid
	}
	if v.Get("min") != "" && v.Get("max") != "" && cents(v.Get("min")) > cents(v.Get("max")) {
		return "", nil, invalid
	}
	where := "book=1 AND deleted=0"
	if v.Get("deleted") == "1" {
		where = "book=1 AND deleted>0"
	}
	// 图表、预算、明细和导出使用同一组筛选条件。
	switch v.Get("scope") {
	case "stats":
		where += " AND (stats OR fee>0 OR interest>0)"
	case "budget":
		where += " AND (budget OR fee>0 OR (kind='repay' AND interest>0))"
	case "":
	default:
		return "", nil, invalid
	}
	var args []any
	// 明细跳转沿用统计的净支出、利息与手续费口径。
	switch v.Get("flow") {
	case "income":
		where += " AND ((stats AND kind='income') OR (kind='collect' AND interest>0))"
	case "expense":
		where += " AND ((stats AND kind IN ('expense','refund')) OR fee>0 OR (kind='repay' AND interest>0))"
	case "inflow", "outflow":
		account, err := strconv.ParseInt(v.Get("accountId"), 10, 64)
		if err != nil || account <= 0 || v.Get("scope") != "" {
			return "", nil, invalid
		}
		direction := "e.delta>0"
		if v.Get("flow") == "outflow" {
			direction = "e.delta<0"
		}
		where += " AND EXISTS(SELECT 1 FROM finance_entries e WHERE e.tx=finance_transactions.id AND e.account=? AND " + direction + ")"
		args = append(args, account)
	case "":
	default:
		return "", nil, invalid
	}
	if raw := v.Get("id") + v.Get("ids"); raw != "" {
		ids := strings.Split(raw, ",")
		if len(ids) > detailBatchSize || v.Get("id") != "" && (len(ids) != 1 || v.Get("ids") != "") {
			return "", nil, invalid
		}
		for _, id := range ids {
			n, err := strconv.ParseInt(id, 10, 64)
			if err != nil || n <= 0 {
				return "", nil, invalid
			}
			args = append(args, n)
		}
		where += " AND id IN (" + strings.Repeat("?,", len(ids)-1) + "?)"
	}
	for _, key := range []string{"from", "to", "min", "max", "type", "accountId", "categoryId", "tag", "merchant", "q"} {
		s := strings.TrimSpace(v.Get(key))
		if s == "" {
			continue
		}
		switch key {
		case "from", "to":
			if !validDate(s) {
				return "", nil, invalid
			}
			if key == "from" {
				where += " AND day>=?"
			} else {
				where += " AND day<=?"
			}
			args = append(args, s)
		case "min", "max":
			n, e := ParseMoney(s)
			if e != nil || n < 0 {
				return "", nil, invalid
			}
			if key == "min" {
				where += " AND amount>=?"
			} else {
				where += " AND amount<=?"
			}
			args = append(args, n)
		case "type":
			where += " AND kind=?"
			args = append(args, s)
		case "accountId":
			if v.Get("scope") != "" {
				// 转入方不承担手续费，按收支或预算统计时只计付款账户。
				where += " AND account=?"
				args = append(args, s)
			} else {
				where += " AND (account=? OR destination=?)"
				args = append(args, s, s)
			}
		case "categoryId":
			if s == "0" && v.Get("scope") == "stats" {
				where += " AND category IS NULL"
				continue
			}
			where += " AND (category=? OR category IN(SELECT id FROM finance_categories WHERE parent=?))"
			args = append(args, s, s)
		case "tag":
			where += " AND EXISTS(SELECT 1 FROM json_each(info,'$.tags') WHERE value=?)"
			args = append(args, s)
		case "merchant":
			where += " AND instr(lower(json_extract(info,'$.merchant')),lower(?))"
			args = append(args, s)
		case "q":
			where += ` AND (instr(lower(json_extract(info,'$.title','$.merchant','$.note','$.tags','$.party')),lower(?)) OR category IN (SELECT id FROM finance_categories WHERE instr(lower(name),lower(?))))`
			args = append(args, s, s)
		}
	}
	return where, args, nil
}
func list(q reader, v url.Values, all bool) (Page, error) {
	var p Page
	where, args, e := filter(v)
	if e != nil {
		return p, e
	}
	flag := "stats"
	if v.Get("scope") == "budget" {
		flag = "budget"
	}
	summary := `SELECT day,count(*),sum(CASE WHEN stats AND kind='income' THEN amount WHEN kind='collect' THEN interest ELSE 0 END),sum(CASE WHEN ` + flag + ` AND kind='expense' THEN amount WHEN ` + flag + ` AND kind='refund' THEN -amount WHEN kind='repay' THEN interest ELSE fee END) FROM finance_transactions WHERE `
	p.Days, e = rowsOf(q, summary+where+" GROUP BY day ORDER BY day DESC", func(r *sql.Rows, d *Day) error {
		var n, i, x int64
		if e := r.Scan(&d.Date, &n, &i, &x); e != nil {
			return e
		}
		d.Income = Money(i)
		d.Expense = Money(x)
		p.Total += n
		return nil
	}, args...)
	if e != nil {
		return p, e
	}
	query := "SELECT " + txCols + " FROM finance_transactions WHERE " + where + " ORDER BY day DESC,clock DESC,id DESC"
	if !all {
		limit, _ := strconv.Atoi(v.Get("limit"))
		offset, _ := strconv.Atoi(v.Get("offset"))
		if limit <= 0 {
			limit = 50
		}
		limit = min(limit, 500)
		query += " LIMIT ? OFFSET ?"
		args = append(args, limit, max(offset, 0))
	}
	p.Items, e = rowsOf(q, query, scanTransaction, args...)
	return p, e
}
func GetState(db *sql.DB) (State, error) { return StateAt(db, time.Now()) }
func StateAt(db *sql.DB, now time.Time) (State, error) {
	var s State
	var e error
	tx, e := db.Begin()
	if e != nil {
		return s, e
	}
	defer tx.Rollback()
	if s.Settings, e = settings(tx); e != nil {
		return s, e
	}
	now = now.In(location(s.Settings))
	day := now.Format(time.DateOnly)
	s.Today, s.Clock = day, now.Format("15:04")
	if s.Accounts, e = balances(tx, day, false); e != nil {
		return s, e
	}
	s.Categories, e = rowsOf(tx, "SELECT id,info FROM finance_categories ORDER BY json_extract(info,'$.sortOrder'),id", func(r *sql.Rows, c *Category) error {
		var id int64
		var data string
		if e := r.Scan(&id, &data); e != nil {
			return e
		}
		e := json.Unmarshal([]byte(data), c)
		c.ID = id
		return e
	})
	if e != nil {
		return s, e
	}
	s.Rules, e = rowsOf(tx, "SELECT id,keyword,direction,category,coalesce(account,0),priority,enabled FROM finance_rules ORDER BY priority DESC,length(keyword) DESC,id", func(r *sql.Rows, x *Rule) error {
		return r.Scan(&x.ID, &x.Keyword, &x.Direction, &x.CategoryID, &x.AccountID, &x.Priority, &x.Enabled)
	})
	if e != nil {
		return s, e
	}
	s.Batches, e = rowsOf(tx, "SELECT id,name,day,n,undone FROM finance_import_batches ORDER BY id DESC", func(r *sql.Rows, b *Batch) error { return r.Scan(&b.ID, &b.Name, &b.Date, &b.Count, &b.Undone) })
	if e != nil {
		return s, e
	}
	if s.Loans, e = loans(tx, day); e != nil {
		return s, e
	}
	e = planning(tx, &s, day)
	return s, e
}
