package finance

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func categoryName(items []Category, id int64) string {
	for _, c := range items {
		if c.ID == id {
			if c.ParentID != 0 {
				for _, p := range items {
					if p.ID == c.ParentID {
						return p.Name + "/" + c.Name
					}
				}
			}
			return c.Name
		}
	}
	return ""
}
func accountName(items []Account, id int64) string {
	for _, a := range items {
		if a.ID == id {
			return a.Name
		}
	}
	return ""
}
func undoBatch(db *sql.DB, id int64) error {
	return writeFunds(db, func(tx *sql.Tx) error {
		var undone bool
		if tx.QueryRow("SELECT undone FROM finance_import_batches WHERE id=?", id).Scan(&undone) != nil || undone {
			return invalid
		}
		var refs int
		if e := tx.QueryRow("SELECT count(*) FROM finance_transactions t JOIN finance_transactions x ON x.id=t.original OR x.id=t.loan WHERE x.batch=? AND t.batch IS NOT ? AND t.deleted=0", id, id).Scan(&refs); e != nil || refs > 0 {
			return errors.New("批次账单已有外部关联，无法撤销")
		}
		if _, e := tx.Exec("UPDATE finance_transactions SET deleted=unixepoch(),updated=unixepoch(),version=version+1 WHERE batch=? AND deleted=0", id); e != nil {
			return e
		}
		_, e := tx.Exec("UPDATE finance_import_batches SET undone=1 WHERE id=?", id)
		return e
	})
}

type preview struct {
	Subscription string      `json:"subscription,omitempty"`
	Conflict     bool        `json:"conflict,omitempty"`
	Transaction  Transaction `json:"transaction"`
	Error        string      `json:"error"`
	Duplicate    bool        `json:"duplicate"`
}
type importData struct {
	Separate              map[int]bool
	Name, Data, RequestID string
	Mapping               map[string]string
}
type imported struct {
	Headers []string          `json:"headers"`
	Mapping map[string]string `json:"mapping"`
	Rows    []preview         `json:"rows"`
	Count   int64             `json:"count"`
	Skipped int64             `json:"skipped"`
}

func importHTTP(db *sql.DB, r *http.Request) (imported, error) {
	var v importData
	if e := decode(r, &v); e != nil {
		return imported{}, e
	}
	raw, e := base64.StdEncoding.DecodeString(v.Data)
	if e != nil || len(raw) > 8<<20 || !validName(v.Name) || strings.HasSuffix(r.URL.Path, "commit") && (!validName(v.RequestID) || len(v.RequestID) > 140) {
		return imported{}, invalid
	}
	file := strings.TrimPrefix(filepath.Ext(v.Name), ".")
	var records [][]string
	if strings.EqualFold(file, "csv") {
		if !utf8.Valid(raw) {
			return imported{}, errors.New("请使用 UTF-8 编码的 CSV")
		}
		cr := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})))
		cr.FieldsPerRecord = -1
		for len(records) <= 10001 {
			row, err := cr.Read()
			if err == io.EOF {
				break
			}
			if err != nil || len(row) > 100 {
				return imported{}, errors.New("CSV 格式有误或超过 100 列")
			}
			records = append(records, row)
		}
	} else if strings.EqualFold(file, "xlsx") {
		records, e = readXLSX(raw)
	} else {
		return imported{}, errors.New("仅支持 CSV 或 XLSX")
	}
	if e != nil || len(records) < 2 || len(records) > 10001 {
		return imported{}, errors.New("文件内容无效或超过10000行")
	}
	headers := records[0]
	if len(headers) == 0 {
		return imported{}, invalid
	}
	names := map[string]bool{}
	for i, h := range headers {
		h = strings.TrimSpace(h)
		if !validName(h) || names[h] {
			return imported{}, errors.New("首行列名不能为空或重复")
		}
		headers[i] = h
		names[h] = true
	}
	if v.Mapping == nil {
		v.Mapping = map[string]string{}
	}
	out := imported{Headers: headers, Mapping: v.Mapping, Rows: []preview{}}
	if len(v.Mapping) == 0 {
		for key, label := range fieldLabels {
			if names[label] {
				v.Mapping[key] = label
			} else if names[key] {
				v.Mapping[key] = key
			}
		}
	}
	indices := map[string]int{}
	for k, h := range v.Mapping {
		for i, x := range headers {
			if x == h {
				indices[k] = i
			}
		}
	}
	getCell := func(row []string, k string) string {
		i, ok := indices[k]
		if !ok || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}
	state, e := GetState(db)
	if e != nil {
		return out, e
	}
	commit := strings.HasSuffix(r.URL.Path, "commit")
	e = writeFunds(db, func(tx *sql.Tx) error {
		var bid int64
		if commit {
			err := tx.QueryRow("SELECT n FROM finance_import_batches WHERE request=?", v.RequestID).Scan(&out.Count)
			if err == nil {
				out.Skipped = int64(len(records)-1) - out.Count
				return nil
			}
			if err != sql.ErrNoRows {
				return err
			}
			if err = tx.QueryRow("INSERT INTO finance_import_batches(name,day,n,request) VALUES(?,?,0,?) RETURNING id", v.Name, today(state.Settings), v.RequestID).Scan(&bid); err != nil {
				return err
			}
		}
		subscriptions, err := importSubscriptions(tx)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for i, row := range records[1:] {
			t, err := mapCSV(tx, row, getCell, state)
			p := preview{Transaction: t}
			if err != nil {
				p.Error = err.Error()
			} else {
				key := encode([]any{t.Date, t.Time, t.Type, t.Amount, t.AccountID, t.ToAccountID, t.Title, t.Merchant, t.Note, t.Party})
				p.Duplicate = seen[key]
				if !p.Duplicate {
					err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM finance_transactions WHERE book=1 AND deleted=0 AND day=? AND coalesce(nullif(clock,''),'00:00')=? AND kind=? AND amount=? AND account=? AND coalesce(destination,0)=? AND json_extract(info,'$.title')=? AND json_extract(info,'$.merchant')=? AND json_extract(info,'$.note')=? AND json_extract(info,'$.party')=?)`, t.Date, t.Time, t.Type, cents(t.Amount), t.AccountID, t.ToAccountID, t.Title, t.Merchant, t.Note, t.Party).Scan(&p.Duplicate)
					if err != nil {
						return err
					}
				}
				seen[key] = true
			}
			var link importSubscription
			if p.Error == "" && !p.Duplicate {
				link, p.Subscription = subscriptions.match(t)
				if p.Subscription != "" {
					p.Conflict = true
					p.Duplicate = !v.Separate[i+2]
				} else if link.schedule != 0 {
					p.Subscription = "将关联订阅「" + link.payment.Title + "」的待确认付款"
				}
			}
			if !commit {
				if err = subscriptions.link(nil, link, t); err != nil {
					return err
				}
				out.Rows = append(out.Rows, p)
				continue
			}
			if p.Error != "" || p.Duplicate {
				out.Skipped++
				continue
			}
			t.RequestID = v.RequestID + "/" + strconv.Itoa(i)
			saved, err := post(tx, t, "import", bid)
			if err != nil {
				return err
			}
			if err = subscriptions.link(tx, link, saved); err != nil {
				return err
			}
			out.Count++
		}
		if commit {
			return updated(tx.Exec("UPDATE finance_import_batches SET n=? WHERE id=?", out.Count, bid))
		}
		return nil
	})
	return out, e
}

func mapCSV(q reader, row []string, get func([]string, string) string, state State) (Transaction, error) {
	t := Transaction{Date: get(row, "date"), Time: get(row, "time"), Type: get(row, "type"), Amount: get(row, "amount"), Title: get(row, "title"), Merchant: get(row, "merchant"), Note: get(row, "note"), IncludeInStats: true, IncludeInBudget: true}
	if v := map[string]string{"支出": "expense", "收入": "income", "转账": "transfer", "借入": "borrow", "借出": "lend"}[t.Type]; v != "" {
		t.Type = v
	}
	if !oneOf(t.Type, "income expense transfer borrow lend") {
		return t, errors.New("请使用收支、转账、借入或借出，关联交易需在账本内办理")
	}
	t.Fee = get(row, "fee")
	t.Party = get(row, "party")
	t.DueDate = get(row, "dueDate")
	if n, e := strconv.Atoi(t.Date); e == nil && n >= 61 && n <= 2958100 {
		t.Date = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n).Format(time.DateOnly)
	}
	if d, e := time.Parse("2006/1/2", t.Date); e == nil {
		t.Date = d.Format(time.DateOnly)
	}
	if strings.HasPrefix(t.Time, "0.") {
		if fraction, e := strconv.ParseFloat(t.Time, 64); e == nil && fraction >= 0 && fraction < 1 {
			t.Time = time.Unix(int64(fraction*86400+0.5), 0).UTC().Format("15:04")
		}
	}
	for key, flag := range map[string]*bool{"stats": &t.IncludeInStats, "budget": &t.IncludeInBudget} {
		switch get(row, key) {
		case "", "是", "1", "true":
		case "否", "0", "false":
			*flag = false
		default:
			return t, errors.New("统计或预算开关请填是或否")
		}
	}
	find := func(s string) int64 {
		for _, a := range state.Accounts {
			if a.Name == s {
				return a.ID
			}
		}
		return 0
	}
	t.AccountID = find(get(row, "account"))
	if t.AccountID == 0 && get(row, "account") == "" {
		if t.Type == "income" {
			t.AccountID = state.Settings.IncomeAccountID
		} else {
			t.AccountID = state.Settings.DefaultAccountID
		}
	}
	t.ToAccountID = find(get(row, "toAccount"))
	if oneOf(t.Type, "expense income") {
		name := get(row, "category")
		for _, c := range state.Categories {
			if c.Direction == t.Type && (c.Name == name || categoryName(state.Categories, c.ID) == name) {
				if t.CategoryID != 0 {
					return t, errors.New("重名分类请使用一级/二级名称")
				}
				t.CategoryID = c.ID
			}
		}
		if t.CategoryID == 0 {
			return t, errors.New("分类无法匹配，请检查收支方向和分类名称")
		}
	}
	if raw := get(row, "tags"); raw != "" {
		t.Tags = strings.Split(raw, ",")
	}
	if t.AccountID == 0 {
		return t, errors.New("账户无法匹配")
	}
	if _, _, _, e := normalize(q, &t, "import"); e != nil {
		return t, e
	}
	return t, nil
}
