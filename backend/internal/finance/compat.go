package finance

import (
	"crypto/rand"
	"database/sql"
)

// 旧版只接收正数 ID。新账使用 JS 安全整数内的独立编号段，迁移的账目仍可用原编号访问。
const RecordOffset int64 = 1 << 42

// DisplaySettings 供首页、搜索和全局统计在启动时读取显示偏好，避免加载所有账本数据。
func DisplaySettings(db *sql.DB) (privacy bool, precision int64) {
	s, err := settings(db)
	if err != nil {
		return Ready(db), 2
	}
	return s.Privacy, s.Precision
}

func recordID(tx *sql.Tx, id int64) (int64, error) {
	if id > RecordOffset {
		return id - RecordOffset, nil
	}
	var tid int64
	e := tx.QueryRow("SELECT m.tx FROM finance_legacy_map m JOIN records r ON r.id=m.record AND r.kind IN ('income','expense') WHERE m.record=?", id).Scan(&tid)
	return tid, e
}
func SaveRecord(db *sql.DB, id int64, t Transaction, tag string) (Transaction, error) {
	var out Transaction
	err := writeFunds(db, func(tx *sql.Tx) error {
		if !Ready(tx) {
			return ErrMigration
		}
		s, e := settings(tx)
		if e != nil {
			return e
		}
		if id == 0 {
			t.RequestID = rand.Text()
			t.AccountID = s.DefaultAccountID
			if t.Type == "income" {
				t.AccountID = s.IncomeAccountID
			}
			t.IncludeInStats = true
			t.IncludeInBudget = t.Type == "expense"
		} else {
			tid, e := recordID(tx, id)
			if e != nil {
				return stale
			}
			old, e := get(tx, tid, false)
			if e != nil || old.Type != t.Type {
				return stale
			}
			old.Date, old.Time, old.Amount, old.Title, old.Note = t.Date, t.Time, t.Amount, t.Title, t.Note
			t = old
		}
		t.CategoryID, e = LegacyCategory(tx, t.Type, tag, false)
		if e != nil {
			return e
		}
		out, e = post(tx, t, "records", 0)
		return e
	})
	return out, err
}
func DeleteRecord(db *sql.DB, id int64) error {
	return writeFunds(db, func(tx *sql.Tx) error {
		if !Ready(tx) {
			var money bool
			if e := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM records WHERE id=? AND kind IN ('income','expense'))", id).Scan(&money); e != nil {
				return e
			}
			if money {
				return ErrMigration
			}
			_, e := tx.Exec("DELETE FROM records WHERE id=? AND kind NOT IN ('task','habit','health','med','water','weight','sport')", id)
			return e
		}
		tid, e := recordID(tx, id)
		if e == sql.ErrNoRows {
			_, e = tx.Exec("DELETE FROM records WHERE id=? AND kind NOT IN ('income','expense','task','habit','health','med','water','weight','sport')", id)
			return e
		}
		if e != nil {
			return e
		}
		v, e := get(tx, tid, false)
		if e != nil || !oneOf(v.Type, "income expense") {
			return invalid
		}
		return change(tx, v.ID, v.Version, true)
	})
}
