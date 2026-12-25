package finance

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

var legacyBackupTables = []string{"finance_books", "finance_accounts", "finance_categories", "finance_rules", "finance_import_batches", "finance_transactions", "finance_entries", "finance_attachments", "finance_budgets", "finance_templates", "finance_schedules", "finance_schedule_runs", "finance_legacy_map"}

var backupTables = append(legacyBackupTables, "finance_goals", "finance_savings")

const backupVersion = "daybook-finance-v2"
const maxArchive = 64 << 20
const maxExpanded = 256 << 20

var badBackup = errors.New("账本备份格式、版本或数据校验失败，未替换原账本")

func backup(db *sql.DB, w http.ResponseWriter) error {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	z.SetComment(backupVersion)
	e := write(db, func(tx *sql.Tx) error {
		for _, table := range backupTables {
			if err := dumpTable(tx, z, table); err != nil {
				return err
			}
		}
		return nil
	})
	if e != nil {
		return e
	}
	if e = z.Close(); e != nil {
		return e
	}
	if _, e = verifyArchive(b.Bytes()); e != nil {
		return errors.New("备份超过 64 MB 或解压超过 256 MB，请保留完整本机数据库")
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="daybook-finance.zip"`)
	_, e = w.Write(b.Bytes())
	return e
}
func dumpTable(tx *sql.Tx, z *zip.Writer, table string) error {
	r, e := tx.Query("SELECT * FROM " + table)
	if e != nil {
		return e
	}
	defer r.Close()
	columns, e := r.Columns()
	if e != nil {
		return e
	}
	f, e := z.Create(table + ".jsonl")
	if e != nil {
		return e
	}
	writer := json.NewEncoder(f)
	if e = writer.Encode(columns); e != nil {
		return e
	}
	values := make([]any, len(columns))
	ptr := make([]any, len(columns))
	for i := range ptr {
		ptr[i] = &values[i]
	}
	for r.Next() {
		if e = r.Scan(ptr...); e != nil {
			return e
		}
		if e = writer.Encode(values); e != nil {
			return e
		}
	}
	return r.Err()
}
func verifyArchive(data []byte) ([]*zip.File, error) {
	if len(data) > maxArchive {
		return nil, badBackup
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return nil, badBackup
	}
	legacy := z.Comment == "daybook-finance-v1" && len(z.File) == len(legacyBackupTables)
	if !legacy && (z.Comment != backupVersion || len(z.File) != len(backupTables)) {
		return nil, badBackup
	}
	left := uint64(maxExpanded)
	for i, f := range z.File {
		if f.Name != backupTables[i]+".jsonl" || f.UncompressedSize64 > left {
			return nil, badBackup
		}
		left -= f.UncompressedSize64
	}
	return z.File, nil
}
func restore(db *sql.DB, data string) error {
	raw, e := base64.StdEncoding.DecodeString(data)
	if e != nil {
		return badBackup
	}
	files, e := verifyArchive(raw)
	if e != nil {
		return e
	}
	e = write(db, func(tx *sql.Tx) error {
		if _, x := tx.Exec("PRAGMA defer_foreign_keys=ON"); x != nil {
			return x
		}
		for i := len(backupTables) - 1; i >= 0; i-- {
			if _, x := tx.Exec("DELETE FROM " + backupTables[i]); x != nil {
				return x
			}
		}
		for i, f := range files {
			if x := restoreTable(tx, backupTables[i], f); x != nil {
				return x
			}
		}
		if err := checkBackup(tx); err != nil {
			return err
		}
		return checkSavingsBackup(tx)
	})
	if e != nil {
		return badBackup
	}
	return nil
}

func restoreTable(tx *sql.Tx, table string, f *zip.File) error {
	r, e := tx.Query("SELECT * FROM " + table + " LIMIT 0")
	if e != nil {
		return e
	}
	cols, e := r.Columns()
	r.Close()
	if e != nil {
		return e
	}
	file, e := f.Open()
	if e != nil {
		return e
	}
	defer file.Close()
	d := json.NewDecoder(io.LimitReader(file, int64(f.UncompressedSize64)+1))
	d.UseNumber()
	var header []string
	if d.Decode(&header) != nil || encode(header) != encode(cols) {
		return badBackup
	}
	// 只用本地模式决定列及顺序，文件内容一律作为绑定值。
	stmt, e := tx.Prepare("INSERT INTO " + table + " VALUES(?" + strings.Repeat(",?", len(cols)-1) + ")")
	if e != nil {
		return e
	}
	defer stmt.Close()
	for {
		var row []any
		if e = d.Decode(&row); e == io.EOF {
			return nil
		}
		if e != nil || len(row) != len(cols) {
			return badBackup
		}
		for i, v := range row {
			switch x := v.(type) {
			case json.Number:
				row[i], e = x.Int64()
				if e != nil {
					return e
				}
			case string, nil:
			default:
				return badBackup
			}
		}
		if _, e = stmt.Exec(row...); e != nil {
			return e
		}
	}
}

func checkBackup(tx *sql.Tx) error {
	s, e := settings(tx)
	// 备份中的旧授权不能替本机用户决定是否向模型提供财务信息。
	s.AllowModel = false
	if e != nil || saveSettings(tx, s) != nil {
		return badBackup
	}
	for _, check := range []string{
		"SELECT count(*) FROM pragma_foreign_key_check WHERE [table] LIKE 'finance_%'",
		"SELECT count(*)!=1 FROM finance_books",
		"SELECT count(*)!=1 FROM finance_accounts WHERE id=5 AND json_extract(info,'$.kind')='history'",
		"SELECT count(*) FROM finance_accounts WHERE name IS NOT json_extract(info,'$.name') OR NOT json_valid(info)",
		"SELECT count(*) FROM finance_categories WHERE name IS NOT json_extract(info,'$.name') OR direction IS NOT json_extract(info,'$.direction') OR ifnull(parent,0) IS NOT json_extract(info,'$.parentId')",
		"SELECT count(*) FROM finance_schedules WHERE NOT json_valid(info) OR length(json_extract(info,'$.start'))!=10",
		"SELECT count(*) FROM finance_templates WHERE NOT json_valid(info)",
		`SELECT count(*) FROM finance_budgets WHERE NOT json_valid(info) OR ifnull(category,0) IS NOT json_extract(info,'$.categoryId')
        OR printf('%d.%02d',amount/100,amount%100) IS NOT json_extract(info,'$.amount')`,
		`SELECT count(*) FROM finance_accounts WHERE
        printf('%d.%02d',abs(opening)/100,abs(opening)%100) IS NOT json_extract(info,'$.openingBalance')
        OR printf('%d.%02d',credit/100,credit%100) IS NOT json_extract(info,'$.creditLimit')
        OR (opening<0 AND json_extract(info,'$.nature')!='liability')
        OR (opening>0 AND json_extract(info,'$.nature')!='asset')`,
		`SELECT count(*) FROM finance_transactions t WHERE t.deleted=0 AND
        (SELECT coalesce(sum(amount),0) FROM finance_transactions WHERE deleted=0 AND (original=t.id OR loan=t.id))>t.amount`,
		`SELECT count(*) FROM finance_transactions t JOIN finance_transactions r ON r.id=coalesce(t.original,t.loan)
        WHERE t.deleted=0 AND (r.deleted!=0 OR t.day<r.day OR
        (t.kind='refund' AND (r.kind!='expense' OR t.category IS NOT r.category OR t.stats!=r.stats OR t.budget!=r.budget)) OR
        (t.kind='repay' AND r.kind!='borrow') OR (t.kind='collect' AND r.kind!='lend'))`,
		`SELECT count(*) FROM finance_transactions t WHERE
 kind IS NOT json_extract(info,'$.type') OR day IS NOT json_extract(info,'$.date') OR clock IS NOT json_extract(info,'$.time')
 OR account IS NOT json_extract(info,'$.accountId') OR ifnull(destination,0) IS NOT json_extract(info,'$.toAccountId')
 OR ifnull(original,0) IS NOT json_extract(info,'$.originalTransactionId') OR ifnull(loan,0) IS NOT json_extract(info,'$.loanId')
 OR source IS NOT json_extract(info,'$.source') OR request IS NOT json_extract(info,'$.requestId')
 OR version<1 OR fee<0 OR interest<0 OR fee>100000000000 OR interest>100000000000
 OR (fee!=0 AND kind!='transfer') OR (interest!=0 AND kind NOT IN ('repay','collect'))
 OR (kind='refund')!=(original IS NOT NULL) OR (kind IN ('repay','collect'))!=(loan IS NOT NULL)
 OR (kind='transfer')!=(destination IS NOT NULL) OR destination=account
 OR (kind IN ('income','expense','refund'))!=(category IS NOT NULL)
 OR (SELECT count(*) FROM finance_entries WHERE tx=t.id)!=CASE WHEN kind='transfer' THEN 2 ELSE 1 END
 OR (SELECT count(*) FROM finance_attachments WHERE tx=t.id) IS NOT json_extract(info,'$.hasAttachment')
 OR (SELECT delta FROM finance_entries WHERE tx=t.id AND account=t.account) IS NOT
 CASE kind WHEN 'expense' THEN -amount WHEN 'lend' THEN -amount WHEN 'repay' THEN -amount-interest
 WHEN 'collect' THEN amount+interest WHEN 'transfer' THEN -amount-fee WHEN 'adjustment' THEN (SELECT delta FROM finance_entries WHERE tx=t.id AND abs(delta)=t.amount) ELSE amount END
 OR (kind='transfer' AND (SELECT delta FROM finance_entries WHERE tx=t.id AND account=t.destination) IS NOT amount)`,
	} {
		var n int
		if e = tx.QueryRow(check).Scan(&n); e != nil || n != 0 {
			return badBackup
		}
	}
	if e = checkBackupPlans(tx); e != nil {
		return e
	}
	rows, e := tx.Query(`SELECT t.info,t.amount,t.fee,t.interest,e.delta FROM finance_transactions t JOIN finance_entries e ON e.tx=t.id AND e.account=t.account`)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var data string
		var n, fee, interest, delta int64
		var t Transaction
		if rows.Scan(&data, &n, &fee, &interest, &delta) != nil || json.Unmarshal([]byte(data), &t) != nil || !validDate(t.Date) || t.Time != "" && !validTime(t.Time) || Money(n) != t.Amount || Money(fee) != t.Fee || Money(interest) != t.Interest || !oneOf(t.Type, "income expense refund transfer lend borrow collect repay adjustment") {
			return badBackup
		}
		// 图表读取 JSON，余额读取变动表。两种表示必须完全一致。
		if len(t.Entries) == 0 || t.Entries[0] != (Entry{t.AccountID, Money(delta)}) {
			return badBackup
		}
		if t.Type == "transfer" {
			if len(t.Entries) != 2 || t.Entries[1] != (Entry{t.ToAccountID, t.Amount}) {
				return badBackup
			}
		} else if len(t.Entries) != 1 {
			return badBackup
		}
	}
	return rows.Err()
}

func checkBackupPlans(tx *sql.Tx) error {
	plans, e := rowsOf(tx, "SELECT id,info FROM finance_schedules", scanSchedule)
	if e != nil {
		return e
	}
	for _, s := range plans {
		if s.Subscription != nil && !validSubscription(s) || !validSchedule(s) || s.Next != "" && (!validDate(s.Next) || s.Next < s.Start || s.End != "" && s.Next > s.End) || s.Transaction.ID != 0 {
			return badBackup
		}
	}
	return checkSubscriptionBackup(tx)
}

func checkSubscriptionBackup(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT r.schedule,r.day,r.status,coalesce(r.tx,0),json_extract(s.info,'$.next'),
        coalesce(t.kind,''),coalesce(t.source,''),coalesce(t.request,'')
        FROM finance_schedule_runs r JOIN finance_schedules s ON s.id=r.schedule
        LEFT JOIN finance_transactions t ON t.id=r.tx
        WHERE json_extract(s.info,'$.subscription') IS NOT NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := map[int64]bool{}
	for rows.Next() {
		var id, tid int64
		var day, raw, next, kind, source, request string
		if rows.Scan(&id, &day, &raw, &tid, &next, &kind, &source, &request) != nil || !validDate(day) || next != "" && day >= next {
			return badBackup
		}
		state, n := subscriptionRunStatus(raw)
		if n <= 0 || n > 100000000000 || !oneOf(state, "auto paid matched expired skipped pending") {
			return badBackup
		}
		if state == "pending" {
			if _, err := pendingPayment(raw); err != nil {
				return badBackup
			}
		} else if raw != fmt.Sprintf("%s:%d", state, n) {
			return badBackup
		}
		if !oneOf(state, "auto paid matched") {
			if tid != 0 {
				return badBackup
			}
			continue
		}
		if tid <= 0 || seen[tid] || kind != "expense" {
			return badBackup
		}
		seen[tid] = true
		if state != "matched" && (source != "schedule" || request != fmt.Sprintf("%d/%s", id, day)) {
			return badBackup
		}
	}
	return rows.Err()
}
