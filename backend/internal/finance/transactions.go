package finance

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
)

func Save(db *sql.DB, t Transaction, source string) (Transaction, error) {
	out, e := SaveMany(db, []Transaction{t}, source)
	if e != nil {
		return Transaction{}, e
	}
	return out[0], nil
}
func SaveMany(db *sql.DB, ts []Transaction, source string) ([]Transaction, error) {
	if !Ready(db) {
		return nil, ErrMigration
	}
	var out []Transaction
	err := writeFunds(db, func(tx *sql.Tx) error {
		for _, t := range ts {
			v, e := post(tx, t, source, 0)
			if e != nil {
				return e
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}
func checkRelations(q reader, t Transaction) error {
	// 修改原交易时不允许让任何已生效的退款或还款失去依据。
	var sum int64
	var first string
	e := q.QueryRow(`SELECT coalesce(sum(amount),0),coalesce(min(day),'') FROM finance_transactions WHERE (original=? OR loan=?) AND deleted=0`, t.ID, t.ID).Scan(&sum, &first)
	if e != nil {
		return e
	}
	if sum > 0 && (t.Deleted || cents(t.Amount) < sum || first < t.Date) {
		return errors.New("请先处理关联退款或还款，原金额、日期或删除状态与其冲突")
	}
	return nil
}
func related(q reader, t *Transaction, amount int64) error {
	id, kind := t.OriginalTransactionID, "expense"
	if t.Type != "refund" {
		id = t.LoanID
		kind = map[string]string{"repay": "borrow", "collect": "lend"}[t.Type]
	}
	root, e := get(q, id, false)
	if e != nil || root.Deleted || root.Type != kind || root.Date > t.Date || id == t.ID {
		return errors.New("请关联有效且不晚于本笔的原始账单")
	}
	var sum int64
	if e = q.QueryRow("SELECT coalesce(sum(amount),0) FROM finance_transactions WHERE (original=? OR loan=?) AND deleted=0 AND id!=?", id, id, t.ID).Scan(&sum); e != nil {
		return e
	}
	if sum+amount > cents(root.Amount) {
		return errors.New("累计退款或归还金额超过原始本金")
	}
	if t.Type == "refund" {
		t.CategoryID = root.CategoryID
		t.IncludeInStats = root.IncludeInStats
		t.IncludeInBudget = root.IncludeInBudget
		if t.AccountID == 0 {
			t.AccountID = root.AccountID
		}
		var nature string
		if e = q.QueryRow("SELECT json_extract(info,'$.nature') FROM finance_accounts WHERE id=?", root.AccountID).Scan(&nature); e != nil {
			return e
		}
		if nature == "liability" && t.AccountID != root.AccountID {
			return errors.New("信用消费退款应退回原信用账户")
		}
	} else {
		t.Party = root.Party
	}
	return nil
}

func normalize(q reader, t *Transaction, source string) (int64, int64, int64, error) {
	amount, e := ParseMoney(t.Amount)
	if e != nil || amount <= 0 || amount > 100000000000 {
		return 0, 0, 0, errors.New("金额须在 0.01 至 10 亿元之间，最多两位小数")
	}
	fee, e := optMoney(t.Fee)
	if e != nil || fee < 0 || fee > 100000000000 || fee != 0 && t.Type != "transfer" {
		return 0, 0, 0, invalid
	}
	interest, e := optMoney(t.Interest)
	if e != nil || interest < 0 || interest > 100000000000 || interest != 0 && !oneOf(t.Type, "repay collect") {
		return 0, 0, 0, invalid
	}
	if !validDate(t.Date) || t.Time != "" && !validTime(t.Time) || len(t.Note) > 60000 || len(t.Merchant) > 500 || len(t.Tags) > 50 || len(t.Party) > 300 || len(t.Title) > 500 || !oneOf(t.Type, "income expense transfer adjustment borrow lend repay collect refund") {
		return 0, 0, 0, invalid
	}
	if t.Time == "" && source != "legacy" && source != "records" {
		t.Time = "00:00"
	}
	if t.Title == "" {
		t.Title = map[string]string{"expense": "支出", "income": "收入", "transfer": "转账", "adjustment": "余额校准", "borrow": "借入", "lend": "借出", "repay": "还款", "collect": "收回借款", "refund": "退款"}[t.Type]
	}
	if t.Tags == nil {
		t.Tags = []string{}
	}
	for _, tag := range t.Tags {
		if !validName(tag) {
			return 0, 0, 0, invalid
		}
	}
	if t.Type != "refund" {
		t.OriginalTransactionID = 0
	}
	if !oneOf(t.Type, "repay collect") {
		t.LoanID = 0
	}
	if !oneOf(t.Type, "income expense") {
		t.CategoryID = 0
		t.IncludeInStats = false
		t.IncludeInBudget = false
	}
	if t.Type != "transfer" {
		t.ToAccountID = 0
	}
	if t.Type != "expense" {
		t.IncludeInBudget = false
	}
	switch t.Type {
	case "refund", "repay", "collect":
		if e = related(q, t, amount); e != nil {
			return 0, 0, 0, e
		}
	case "expense", "income":
		if !categoryOK(q, t.CategoryID, t.Type) {
			return 0, 0, 0, errors.New("请选择对应的有效收支分类")
		}
	case "borrow", "lend":
		if !validName(t.Party) || t.DueDate != "" && (!validDate(t.DueDate) || t.DueDate < t.Date) {
			return 0, 0, 0, errors.New("请检查借贷对象和到期日期")
		}
	case "transfer":
		if t.ToAccountID == 0 || t.ToAccountID == t.AccountID {
			return 0, 0, 0, errors.New("请选择两个不同的转账账户")
		}
	case "adjustment":
		if source != "adjust" {
			return 0, 0, 0, invalid
		}
	}
	for _, id := range []int64{t.AccountID, t.ToAccountID} {
		if id == 0 && t.AccountID != 0 {
			continue
		}
		a, e := active(q, id)
		if e != nil || t.Date < a.OpeningDate || a.Kind == "history" && source != "legacy" && t.Source != "legacy" {
			return 0, 0, 0, errors.New("账户不可用或账单早于期初日期")
		}
	}
	t.Amount = Money(amount)
	t.Fee = Money(fee)
	t.Interest = Money(interest)
	return amount, fee, interest, nil
}

func post(tx *sql.Tx, t Transaction, source string, batch int64) (Transaction, error) {
	t.SubscriptionID = 0
	if t.ID == 0 {
		if !validName(t.RequestID) || source == "" {
			return t, errors.New("缺少请求编号")
		}
		var id int64
		e := tx.QueryRow("SELECT id FROM finance_transactions WHERE source=? AND request=?", source, t.RequestID).Scan(&id)
		if e == nil {
			return get(tx, id, false)
		}
		if e != sql.ErrNoRows {
			return t, e
		}
		t.Source = source
		t.Version = 1
	} else {
		old, e := get(tx, t.ID, false)
		if e != nil || old.Version != t.Version || old.Deleted || old.Type == "adjustment" {
			return t, stale
		}
		if old.Source == "savings" {
			return t, savingLocked
		}
		if e = checkRelations(tx, t); e != nil {
			return t, e
		}
		if old.Type != t.Type || old.AccountID != t.AccountID {
			var linked bool
			if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM finance_schedule_runs r JOIN finance_schedules s ON s.id=r.schedule WHERE r.tx=? AND json_extract(s.info,'$.subscription') IS NOT NULL)`, t.ID).Scan(&linked); err != nil {
				return t, err
			}
			if linked {
				return t, errors.New("已关联订阅付款，不能更换交易类型或账户")
			}
			var count int
			if e = tx.QueryRow("SELECT count(*) FROM finance_transactions WHERE original=? OR loan=?", t.ID, t.ID).Scan(&count); e != nil || count != 0 {
				return t, errors.New("存在关联交易，不能更换原交易类型或账户")
			}
		}
		t.HasAttachment = old.HasAttachment && t.HasAttachment
		t.Source = old.Source
		t.RequestID = old.RequestID
		t.Version++
	}
	t.Deleted = false
	n, fee, interest, e := normalize(tx, &t, source)
	if e != nil {
		return t, e
	}
	delta := n
	switch t.Type {
	case "expense", "lend":
		delta = -n
	case "transfer":
		delta = -n - fee
	case "repay":
		delta = -n - interest
	case "collect":
		delta = n + interest
	case "adjustment":
		if len(t.Entries) != 1 || abs(cents(t.Entries[0].Delta)) != n {
			return t, invalid
		}
		delta = cents(t.Entries[0].Delta)
	}
	t.Entries = []Entry{{t.AccountID, Money(delta)}}
	if t.Type == "transfer" {
		t.Entries = append(t.Entries, Entry{t.ToAccountID, Money(n)})
	}
	image, keyword := t.Attachment, t.RuleKeyword
	t.Attachment = ""
	t.RuleKeyword = ""
	if image != "" {
		t.HasAttachment = true
	} else if t.ID == 0 {
		t.HasAttachment = false
	}
	args := []any{t.Type, t.Date, t.Time, n, fee, interest, ref(t.CategoryID), t.AccountID, ref(t.ToAccountID), ref(t.OriginalTransactionID), ref(t.LoanID), t.IncludeInStats, t.IncludeInBudget, encode(t)}
	if t.ID == 0 {
		e = tx.QueryRow(`INSERT INTO finance_transactions(kind,day,clock,amount,fee,interest,category,account,destination,original,loan,stats,budget,info,source,request,batch) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) RETURNING id`, append(args, source, t.RequestID, ref(batch))...).Scan(&t.ID)
	} else {
		e = updated(tx.Exec(`UPDATE finance_transactions SET kind=?,day=?,clock=?,amount=?,fee=?,interest=?,category=?,account=?,destination=?,original=?,loan=?,stats=?,budget=?,info=?,version=version+1,updated=unixepoch() WHERE id=? AND version=?`, append(args, t.ID, t.Version-1)...))
		if e == nil {
			_, e = tx.Exec("DELETE FROM finance_entries WHERE tx=?", t.ID)
		}
		if e == nil && oneOf(t.Type, "borrow lend") {
			_, e = tx.Exec("UPDATE finance_transactions SET info=json_set(info,'$.party',?),version=version+1,updated=unixepoch() WHERE loan=?", t.Party, t.ID)
		}
		if e == nil && t.Type == "expense" {
			_, e = tx.Exec("UPDATE finance_transactions SET category=?,stats=?,budget=?,version=version+1,updated=unixepoch() WHERE original=?", t.CategoryID, t.IncludeInStats, t.IncludeInBudget, t.ID)
		}
	}
	if e != nil {
		return t, e
	}
	for _, entry := range t.Entries {
		if _, e = tx.Exec("INSERT INTO finance_entries VALUES(?,?,?)", t.ID, entry.AccountID, cents(entry.Delta)); e != nil {
			return t, e
		}
	}
	if keyword != "" {
		if e = saveRule(tx, Rule{Keyword: keyword, Direction: t.Type, CategoryID: t.CategoryID, Enabled: true, Priority: 100}); e != nil {
			return t, e
		}
	}
	if image != "" {
		header, data, ok := strings.Cut(image, ",")
		buf, err := base64.StdEncoding.DecodeString(data)
		if !ok || err != nil || len(buf) > 2<<20 || !oneOf(header, "data:image/png;base64 data:image/jpeg;base64 data:image/webp;base64") || header != "data:"+http.DetectContentType(buf)+";base64" {
			return t, errors.New("图片仅支持 2 MB 内 PNG、JPEG 或 WebP")
		}
		_, e = tx.Exec("INSERT OR REPLACE INTO finance_attachments VALUES(?,?)", t.ID, image)
	} else if !t.HasAttachment {
		_, e = tx.Exec("DELETE FROM finance_attachments WHERE tx=?", t.ID)
	}
	return t, e
}
func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
func Change(db *sql.DB, id, version int64, deleted bool) error {
	return writeFunds(db, func(tx *sql.Tx) error { return change(tx, id, version, deleted) })
}
func change(tx *sql.Tx, id, version int64, deleted bool) error {
	t, e := get(tx, id, false)
	if e != nil {
		return e
	}
	if t.Deleted == deleted {
		return nil
	}
	if version != t.Version {
		return stale
	}
	if t.Source == "savings" {
		return savingLocked
	}
	t.Deleted = deleted
	if e = checkRelations(tx, t); e != nil {
		return e
	}
	if !deleted && oneOf(t.Type, "refund repay collect") {
		if e = related(tx, &t, cents(t.Amount)); e != nil {
			return e
		}
	}
	var stamp int64
	if deleted {
		stamp = time.Now().Unix()
	}
	return updated(tx.Exec("UPDATE finance_transactions SET deleted=?,version=version+1,updated=unixepoch() WHERE id=? AND version=?", stamp, id, version))
}

type adjustment struct {
	AccountID                     int64
	Amount, Date, Note, RequestID string
}

func adjust(db *sql.DB, p adjustment) (Transaction, error) {
	var out Transaction
	target, err := ParseMoney(p.Amount)
	if err != nil || !validDate(p.Date) || !validName(p.RequestID) {
		return out, invalid
	}
	err = writeFunds(db, func(tx *sql.Tx) error {
		var id int64
		e := tx.QueryRow("SELECT id FROM finance_transactions WHERE source='adjust' AND request=?", p.RequestID).Scan(&id)
		if e == nil {
			out, e = get(tx, id, false)
			return e
		}
		if e != sql.ErrNoRows {
			return e
		}
		accounts, e := balances(tx, p.Date, false)
		if e != nil {
			return e
		}
		for _, a := range accounts {
			if a.ID != p.AccountID {
				continue
			}
			delta := target - cents(a.Balance)
			if delta == 0 {
				return errors.New("当日余额已经与目标一致，无需校准")
			}
			out, e = post(tx, Transaction{Type: "adjustment", Amount: Money(abs(delta)), AccountID: p.AccountID, Date: p.Date, Note: p.Note, RequestID: p.RequestID, Entries: []Entry{{p.AccountID, Money(delta)}}}, "adjust", 0)
			return e
		}
		return invalid
	})
	return out, err
}
