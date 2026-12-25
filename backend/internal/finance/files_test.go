package finance

import (
	"database/sql"
	"encoding/base64"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func encoded(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
func TestImportExportBackup(t *testing.T) {
	db := testDB(t)
	data := importData{Name: "账单.二月.csv", Data: encoded([]byte("\ufeff日期,类型,金额,事项,账户,分类\n2024-02-29,支出,2.31,苹果,现金,餐饮/午餐\n2024-02-29,支出,2.31,苹果,现金,餐饮/午餐\n2024-02-29,支出,2.312,错误,现金,餐饮\n"))}
	run := func(path string) imported {
		p, e := importHTTP(db, httptest.NewRequest("POST", "/api/finance/import/"+path, strings.NewReader(encode(data))))
		must(t, e)
		return p
	}
	p := run("preview")
	verify(t, len(p.Rows), 3)
	verify(t, p.Rows[1].Duplicate, true)
	verify(t, p.Rows[2].Error != "", true)
	data.RequestID = "batch"
	for range 2 {
		p = run("commit")
		verify(t, p.Count, int64(1))
		verify(t, p.Skipped, int64(2))
	}
	for _, format := range []string{"xlsx", "csv"} {
		w := httptest.NewRecorder()
		must(t, exportFile(db, url.Values{"format": {format}}, w))
		data.Name = "export." + format
		data.Data = encoded(w.Body.Bytes())
		p = run("preview")
		verify(t, len(p.Rows), 1)
		verify(t, p.Rows[0].Error, "")
		verify(t, p.Rows[0].Duplicate, true)
	}
	w := httptest.NewRecorder()
	must(t, backup(db, w))
	must(t, undoBatch(db, 1))
	verify(t, report(t, db).Expense, "0.00")
	must(t, restore(db, encoded(w.Body.Bytes())))
	verify(t, report(t, db).Expense, "2.31")
	book(t, db, Transaction{Type: "refund", OriginalTransactionID: 1, Amount: "1"})
	if undoBatch(db, 1) == nil {
		t.Fatal("撤销被外部引用的账单")
	}
	if restore(db, encoded(w.Body.Bytes()[:120])) == nil {
		t.Fatal("损坏备份")
	}
	verify(t, report(t, db).Expense, "1.31")
}

func TestMigration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "old.db")
	db, e := sql.Open("sqlite", file)
	must(t, e)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, e = db.Exec("CREATE TABLE records(id INTEGER PRIMARY KEY,kind TEXT,title TEXT,date TEXT,time TEXT,body TEXT,tag TEXT,amount REAL);INSERT INTO records VALUES(7,'expense','测试','2024-02-29','','','居住',0.291),(9,'income','工资','2024-02-01','','','工资',1000000000)")
	must(t, e)
	must(t, Init(db))
	verify(t, Ready(db), false)
	verify(t, DeleteRecord(db, 7), ErrMigration)
	if Migrate(db) == nil || Ready(db) {
		t.Fatal("无效金额迁移应回滚")
	}
	_, e = db.Exec("UPDATE records SET amount=0.29 WHERE id=7")
	must(t, e)
	must(t, Migrate(db))
	must(t, Migrate(db))
	files, e := filepath.Glob(file + ".before-finance-*")
	must(t, e)
	verify(t, len(files), 1)
	r := report(t, db)
	verify(t, r.Expense, "0.29")
	verify(t, r.Income, "1000000000.00")
	verify(t, r.Net, "0.00")
	verify(t, len(r.Items), 2)
}

func TestBackupConsentAndRollback(t *testing.T) {
	db := testDB(t)
	s, e := settings(db)
	must(t, e)
	s.AllowModel = true
	must(t, write(db, func(tx *sql.Tx) error { return saveSettings(tx, s) }))
	image := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="
	v := book(t, db, Transaction{Type: "expense", Amount: "12", CategoryID: cat(t, db, "午餐"), AccountID: 1, Attachment: image})
	book(t, db, Transaction{Type: "transfer", Amount: "100", Fee: "1.50", AccountID: 1, ToAccountID: 2})
	must(t, write(db, func(tx *sql.Tx) error {
		return saveBudget(tx, Budget{Name: "本月", Kind: "month", Amount: "750", From: "2024-02-01", To: "2024-02-29", Threshold: 80})
	}))
	good := httptest.NewRecorder()
	must(t, backup(db, good))
	// 构造 ZIP 结构完整但图表金额与实际账户变动不一致的备份。
	_, e = db.Exec("UPDATE finance_transactions SET info=json_set(info,'$.entries[0].delta','999.00') WHERE id=?", v.ID)
	must(t, e)
	bad := httptest.NewRecorder()
	must(t, backup(db, bad))
	must(t, restore(db, encoded(good.Body.Bytes())))
	s, e = settings(db)
	must(t, e)
	verify(t, s.AllowModel, false)
	v, e = Get(db, v.ID)
	must(t, e)
	verify(t, v.Attachment, image)
	book(t, db, Transaction{Type: "income", Amount: "120", CategoryID: cat(t, db, "工资"), AccountID: 2})
	verify(t, restore(db, encoded(bad.Body.Bytes())), badBackup)
	r := report(t, db)
	verify(t, r.Income, "120.00")
	verify(t, r.Expense, "13.50")
	verify(t, r.Accounts[0].Balance, "-113.50")
}
func TestLinkedBatchOrder(t *testing.T) {
	db := testDB(t)
	v := book(t, db, Transaction{Type: "expense", Amount: "25", AccountID: 2, CategoryID: cat(t, db, "午餐")})
	refund := book(t, db, Transaction{Type: "refund", Amount: "5", OriginalTransactionID: v.ID})
	must(t, write(db, func(tx *sql.Tx) error { return changeBatch(tx, []batchItem{{v.ID, 1}, {refund.ID, 1}}, true) }))
	verify(t, report(t, db).Expense, "0.00")
	must(t, write(db, func(tx *sql.Tx) error { return changeBatch(tx, []batchItem{{refund.ID, 2}, {v.ID, 2}}, false) }))
	verify(t, report(t, db).Expense, "20.00")
}
func TestTimezoneAndPendingSchedule(t *testing.T) {
	db := testDB(t)
	prefs, e := settings(db)
	must(t, e)
	prefs.Timezone = "Asia/Shanghai"
	v := Schedule{Name: "晨间", Start: "2024-03-01", Unit: "day", Interval: 1, Time: "00:01", Mode: "auto", Transaction: Transaction{Type: "expense", AccountID: 1, Amount: "5.25", CategoryID: cat(t, db, "早餐")}}
	must(t, write(db, func(tx *sql.Tx) error {
		if e := saveSettings(tx, prefs); e != nil {
			return e
		}
		return saveSchedule(tx, v)
	}))
	now := time.Date(2024, 2, 29, 16, 3, 0, 0, time.UTC)
	state, e := StateAt(db, now)
	must(t, e)
	verify(t, state.Today, "2024-03-01")
	verify(t, state.Clock, "00:03")
	verify(t, len(state.Alerts), 1)
	must(t, RunDue(db, now))
	state, e = StateAt(db, now)
	must(t, e)
	verify(t, len(state.Alerts), 0)
	verify(t, state.Accounts[0].Balance, "-5.25")
}

func TestBreakdownScope(t *testing.T) {
	db := testDB(t)
	for i, flags := range [][2]bool{{true, false}, {false, true}, {false, false}} {
		_, e := Save(db, Transaction{Type: "expense", Date: "2024-02-10", AccountID: 1, CategoryID: cat(t, db, "午餐"), Amount: Money(int64(100 + i)), RequestID: Money(int64(i)), IncludeInStats: flags[0], IncludeInBudget: flags[1]}, "test")
		must(t, e)
	}
	book(t, db, Transaction{Date: "2024-02-10", Type: "transfer", AccountID: 1, ToAccountID: 2, Amount: "150", Fee: "0.50"})
	for scope, expected := range map[string]string{"stats": "1.50", "budget": "1.51"} {
		p, e := list(db, url.Values{"scope": {scope}}, false)
		must(t, e)
		verify(t, len(p.Items), 2)
		verify(t, p.Days[0].Expense, expected)
	}
}
