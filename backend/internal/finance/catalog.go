package finance

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

func settings(q reader) (Settings, error) {
	var s Settings
	var data string
	if err := q.QueryRow("SELECT settings FROM finance_books WHERE id=1").Scan(&data); err != nil {
		return s, ErrMigration
	}
	return s, json.Unmarshal([]byte(data), &s)
}
func location(s Settings) *time.Location {
	l, e := time.LoadLocation(s.Timezone)
	if e != nil {
		return time.Local
	}
	return l
}
func today(s Settings) string { return time.Now().In(location(s)).Format(time.DateOnly) }
func active(q reader, id int64) (Account, error) {
	var a Account
	var data string
	if q.QueryRow("SELECT info FROM finance_accounts WHERE id=?", id).Scan(&data) != nil || json.Unmarshal([]byte(data), &a) != nil || a.Archived {
		return a, invalid
	}
	a.ID = id
	return a, nil
}

var color = regexp.MustCompile("^#[a-fA-F0-9]{6}$")

func saveSettings(tx *sql.Tx, s Settings) error {
	if s.MonthStart < 1 || s.MonthStart > 31 || s.WeekStart < 1 || s.WeekStart > 7 || s.Precision < 0 || s.Precision > 2 || !oneOf(s.DefaultType, "expense income transfer") || !color.MatchString(s.IncomeColor) || !color.MatchString(s.ExpenseColor) {
		return invalid
	}
	if _, e := time.LoadLocation(s.Timezone); e != nil || s.Timezone == "" {
		return errors.New("时区无效")
	}
	for _, id := range []int64{s.DefaultAccountID, s.IncomeAccountID} {
		if a, e := active(tx, id); e != nil || a.Kind == "history" {
			return errors.New("请选择有效的默认账户")
		}
	}
	_, e := tx.Exec("UPDATE finance_books SET settings=?,updated=unixepoch() WHERE id=1", encode(s))
	return e
}
func updated(r sql.Result, e error) error {
	if e != nil {
		return e
	}
	if n, e := r.RowsAffected(); e != nil || n != 1 {
		return stale
	}
	return nil
}
func validName(s string) bool {
	return len(s) <= 160 && strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "\r\n\x00")
}
func optMoney(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	return ParseMoney(s)
}
func saveAccount(tx *sql.Tx, a Account) error {
	a.Name = strings.TrimSpace(a.Name)
	if !validName(a.Name) || !validDate(a.OpeningDate) || !oneOf(a.Kind, "cash bank wechat alipay saving investment other credit huabei baitiao loan liability") || a.Color != "" && !color.MatchString(a.Color) || a.BillingDay < 0 || a.BillingDay > 31 || a.RepaymentDay < 0 || a.RepaymentDay > 31 {
		return invalid
	}
	a.Nature = "asset"
	if oneOf(a.Kind, "credit huabei baitiao loan liability") {
		a.Nature = "liability"
	}
	n, e := optMoney(a.OpeningBalance)
	if e != nil || n < 0 || n > 10000000000000 {
		return errors.New("期初余额或欠款请输入非负金额")
	}
	limit, e := optMoney(a.CreditLimit)
	if e != nil || limit < 0 {
		return invalid
	}
	a.CreditLimit = Money(limit)
	a.OpeningBalance = Money(n)
	a.Balance = ""
	if a.Nature == "liability" {
		n = -n
	}
	if a.ID == 0 {
		_, e = tx.Exec("INSERT INTO finance_accounts(name,opening,credit,info) VALUES(?,?,?,?)", a.Name, n, limit, encode(a))
		return e
	}
	if a.ID == 5 {
		return invalid
	}
	s, e := settings(tx)
	if e != nil {
		return e
	}
	if e = checkGoalAccount(tx, a, today(s)); e != nil {
		return e
	}
	if a.Archived && (s.DefaultAccountID == a.ID || s.IncomeAccountID == a.ID) {
		return errors.New("请先更换默认账户")
	}
	var first, old string
	if e = tx.QueryRow(`SELECT coalesce(min(t.day),''),json_extract(a.info,'$.nature') FROM finance_accounts a LEFT JOIN finance_entries e ON a.id=e.account LEFT JOIN finance_transactions t ON e.tx=t.id WHERE a.id=? GROUP BY a.id`, a.ID).Scan(&first, &old); e != nil {
		return invalid
	}
	if first != "" && (a.OpeningDate > first || a.Nature != old) {
		return errors.New("已有流水，不能改变账户性质或将期初日期移到首笔交易后")
	}
	return updated(tx.Exec("UPDATE finance_accounts SET name=?,opening=?,credit=?,info=?,updated=unixepoch() WHERE id=?", a.Name, n, limit, encode(a), a.ID))
}
func categoryOK(q reader, id int64, dir string) bool {
	var n int
	return q.QueryRow(`SELECT count(*) FROM finance_categories c LEFT JOIN finance_categories p ON c.parent=p.id WHERE c.id=? AND c.direction=? AND json_extract(c.info,'$.enabled') AND coalesce(json_extract(p.info,'$.enabled'),1)`, id, dir).Scan(&n) == nil && n == 1
}
func saveCategory(tx *sql.Tx, c Category) (int64, error) {
	c.Name = strings.TrimSpace(c.Name)
	if !validName(c.Name) || !oneOf(c.Direction, "income expense") || c.Color != "" && !color.MatchString(c.Color) {
		return 0, invalid
	}
	if c.ParentID != 0 {
		var n int
		if c.ParentID == c.ID || !categoryOK(tx, c.ParentID, c.Direction) || tx.QueryRow("SELECT count(*) FROM finance_categories WHERE (id=? AND parent IS NOT NULL) OR parent=?", c.ParentID, c.ID).Scan(&n) != nil || n > 0 {
			return 0, errors.New("分类最多两级，父分类须有效且同方向")
		}
	}
	if c.ID > 0 {
		return c.ID, updated(tx.Exec("UPDATE finance_categories SET name=?,parent=?,info=?,updated=unixepoch() WHERE id=? AND direction=?", c.Name, ref(c.ParentID), encode(c), c.ID, c.Direction))
	}
	var id int64
	e := tx.QueryRow("INSERT INTO finance_categories(parent,direction,name,info) VALUES(?,?,?,?) RETURNING id", ref(c.ParentID), c.Direction, c.Name, encode(c)).Scan(&id)
	return id, e
}
func merge(tx *sql.Tx, id, target int64) error {
	var dir string
	var children, parent int64
	if id == target || tx.QueryRow("SELECT direction,(SELECT count(*) FROM finance_categories WHERE parent=?) FROM finance_categories WHERE id=?", id, id).Scan(&dir, &children) != nil || !categoryOK(tx, target, dir) {
		return invalid
	}
	if e := tx.QueryRow("SELECT coalesce(parent,0) FROM finance_categories WHERE id=?", target).Scan(&parent); e != nil || parent == id || children > 0 && parent != 0 {
		return invalid
	}
	for _, sqlText := range []string{
		"UPDATE finance_transactions SET category=?,version=version+1 WHERE category=?",
		"UPDATE finance_categories SET parent=?1,info=json_set(info,'$.parentId',?1) WHERE parent=?2",
		"UPDATE finance_rules SET category=? WHERE category=?",
		"UPDATE finance_budgets SET category=?1,info=json_set(info,'$.categoryId',?1) WHERE category=?2",
		"UPDATE finance_templates SET info=json_set(info,'$.transaction.categoryId',?1) WHERE json_extract(info,'$.transaction.categoryId')=?2",
		"UPDATE finance_schedules SET info=json_set(info,'$.transaction.categoryId',?1) WHERE json_extract(info,'$.transaction.categoryId')=?2",
	} {
		if _, e := tx.Exec(sqlText, target, id); e != nil {
			return e
		}
	}
	if err := mergePendingCategories(tx, id, target); err != nil {
		return err
	}
	return updated(tx.Exec("DELETE FROM finance_categories WHERE id=?", id))
}
func saveRule(tx *sql.Tx, r Rule) error {
	r.Keyword = strings.TrimSpace(r.Keyword)
	if !validName(r.Keyword) || !categoryOK(tx, r.CategoryID, r.Direction) {
		return invalid
	}
	if r.AccountID != 0 {
		if a, e := active(tx, r.AccountID); e != nil || a.Kind == "history" {
			return invalid
		}
	}
	if r.ID != 0 {
		return updated(tx.Exec("UPDATE finance_rules SET keyword=?,direction=?,category=?,account=?,priority=?,enabled=?,updated=unixepoch() WHERE id=?", r.Keyword, r.Direction, r.CategoryID, ref(r.AccountID), r.Priority, r.Enabled, r.ID))
	}
	_, e := tx.Exec(`INSERT INTO finance_rules(keyword,direction,category,account,priority,enabled) VALUES(?,?,?,?,?,?) ON CONFLICT(book,keyword,direction) DO UPDATE SET category=excluded.category,account=excluded.account,priority=excluded.priority,enabled=excluded.enabled,updated=unixepoch()`, r.Keyword, r.Direction, r.CategoryID, ref(r.AccountID), r.Priority, r.Enabled)
	return e
}
