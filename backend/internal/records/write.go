package records

import (
	"database/sql"
	"errors"
	"strconv"
	"time"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/tasks"
)

// Save 在新增时回填 ID。更新须匹配原类别，习惯开始日不能晚于已有打卡。
func Save(db *sql.DB, r *Record) error {
	return save(db, r, false)
}

func save(db *sql.DB, r *Record, keepTag bool) error {
	if r.Kind == "count" {
		if r.ID != 0 {
			r.Updated = time.Now().Unix()
			return saveLegacyCountdown(db, r, keepTag)
		}
		if err := r.validateCountdown("none", 0); err != nil {
			return err
		}
	} else if e := r.validateAt(r.Date, time.Local); e != nil {
		return e
	}
	if r.Kind == "note" {
		return saveNote(db, r, keepTag)
	}
	r.Updated = time.Now().Unix()
	if r.Kind == "task" {
		saved, err := tasks.SaveLegacy(db, tasks.LegacyInput{
			ID: r.ID, Version: r.TaskVersion, Updated: r.Updated, Title: r.Title, Body: r.Body,
			Tag: r.Tag, KeepTag: keepTag, Date: r.Date, Time: r.Time,
			Remind: r.Remind, Done: r.Done, Amount: r.Amount, Distance: r.Distance, Kcal: r.Kcal,
		})
		if err == nil {
			r.ID, r.TaskVersion, r.Tag, r.Updated = saved.ID, saved.Version, saved.Tag, saved.Updated
		}
		return err
	}
	if r.Kind == "income" || r.Kind == "expense" {
		t, e := finance.SaveRecord(db, r.ID, finance.Transaction{Type: r.Kind, Date: r.Date, Time: r.Time, Title: r.Title, Amount: strconv.FormatFloat(r.Amount, 'f', -1, 64), Note: r.Body}, r.Tag)
		if e == nil {
			r.ID = finance.RecordOffset + t.ID
			r.FinanceID = t.ID
		}
		return e
	}
	return writeRecord(db, r)
}

type recordWriter interface {
	QueryRow(string, ...any) *sql.Row
	Exec(string, ...any) (sql.Result, error)
}

func writeRecord(db recordWriter, r *Record) error {
	args := []any{r.Title, r.Date, r.Time, r.Body, r.Tag, r.Amount, r.Distance, r.Kcal, r.Done, r.Remind, r.Updated, r.Kind}
	if r.ID == 0 {
		return db.QueryRow(`INSERT INTO records(title,date,time,body,tag,amount,distance,kcal,done,remind,updated,kind)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?) RETURNING id`, args...).Scan(&r.ID)
	}
	result, e := db.Exec(`UPDATE records SET title=?,date=?,time=?,body=?,tag=?,amount=?,distance=?,kcal=?,done=?,remind=?,updated=?
 WHERE kind=? AND id=? AND NOT EXISTS (SELECT 1 FROM checks WHERE record=records.id AND date<?)`, append(args, r.ID, r.Date)...)
	if e != nil {
		return e
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errors.New("记录不存在，或开始日期晚于已有打卡")
	}
	return nil
}

// Mark 在同一事务内检查记录类型并写入，习惯按日期幂等打卡。
func Mark(db *sql.DB, id int64, date string, done bool) error {
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var kind, start string
	if e = tx.QueryRow("SELECT kind,date FROM records WHERE id=?", id).Scan(&kind, &start); e != nil {
		return e
	}
	if !ValidDate(date) && !(kind == "task" && date == "") {
		return errors.New("日期无效")
	}
	switch kind {
	case "habit":
		if date < start || date > time.Now().Format(time.DateOnly) {
			return errors.New("只能在开始日至今天之间打卡")
		}
		if done {
			_, e = tx.Exec("INSERT OR IGNORE INTO checks VALUES(?,?)", id, date)
		} else {
			_, e = tx.Exec("DELETE FROM checks WHERE record=? AND date=?", id, date)
		}
	case "task":
		_, e = tasks.MarkLegacy(tx, id, done)
		if errors.Is(e, sql.ErrNoRows) {
			return tasks.ErrNotFound
		}
	case "med":
		_, e = tx.Exec("UPDATE records SET done=?,updated=? WHERE id=?", done, time.Now().Unix(), id)
	default:
		return errors.New("该记录无需打卡")
	}
	if e != nil {
		return e
	}
	return tx.Commit()
}
