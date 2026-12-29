package records

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/tasks"
)

// 首页单行输入复用任务创建事务及请求回执，拒绝把完整编辑误当作快捷新增。
func saveQuickTask(db *sql.DB, r *Record, instance string) error {
	if instance == "" || r.RequestID == "" || !ValidDate(r.Date) ||
		*r != (Record{Kind: "task", Title: r.Title, Date: r.Date, RequestID: r.RequestID}) {
		return tasks.ErrInvalid
	}
	t, err := tasks.CreateQuickTask(db, instance, r.RequestID, r.Title, r.Date)
	if err == nil {
		r.ID, r.TaskVersion, r.Updated, r.Title = t.ID, t.Version, t.UpdatedAt, t.Title
	}
	return err
}

// Save 在新增时回填 ID。更新须匹配原类别，习惯开始日不能晚于已有打卡。
func Save(db *sql.DB, r *Record) error {
	return save(db, r, false)
}

func save(db *sql.DB, r *Record, keepTag bool) error {
	if legacyHealthKind(r.Kind) {
		return saveLegacyHealth(db, r, keepTag)
	}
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
	if r.Kind == "habit" && r.HabitVersion > 0 {
		return withHabitVersion(db, r.ID, r.HabitVersion, func(tx *sql.Tx) error {
			if err := writeRecord(tx, r); err != nil {
				return err
			}
			return tx.QueryRow("SELECT version FROM habit_meta WHERE record_id=?", r.ID).Scan(&r.HabitVersion)
		})
	}
	return writeRecord(db, r)
}

// 旧首页与新版习惯编辑器共享同一个版本。校验和写入不可被另一页的操作分开。
func withHabitVersion(db *sql.DB, id, version int64, write func(*sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current int64
	err = tx.QueryRow("SELECT version FROM habit_meta WHERE record_id=? AND archived_at IS NULL AND deleted_at IS NULL", id).Scan(&current)
	if err == sql.ErrNoRows || err == nil && current != version {
		return fmt.Errorf("%w：习惯已变更，请保留输入并刷新后核对", tasks.ErrConflict)
	}
	if err != nil {
		return err
	}
	if err := write(tx); err != nil {
		return err
	}
	return tx.Commit()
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
	query := `UPDATE records SET title=?,date=?,time=?,body=?,tag=?,amount=?,distance=?,kcal=?,done=?,remind=?,updated=?
 WHERE kind=? AND id=? AND NOT EXISTS (SELECT 1 FROM checks WHERE record=records.id AND date<?)`
	args = append(args, r.ID, r.Date)
	if r.Kind == "habit" {
		query += ` AND NOT EXISTS(SELECT 1 FROM habit_meta WHERE record_id=records.id AND (archived_at IS NOT NULL OR deleted_at IS NOT NULL OR end_date!=''))
			AND NOT EXISTS(SELECT 1 FROM habit_goals WHERE record_id=records.id AND record_type!='')
			AND NOT EXISTS(SELECT 1 FROM habit_health_links WHERE record_id=records.id)
			AND NOT EXISTS(SELECT 1 FROM habit_entries WHERE record_id=records.id AND date<?)
			AND NOT EXISTS(SELECT 1 FROM habit_events WHERE record_id=records.id AND date<? AND revoked_at IS NULL)`
		args = append(args, r.Date, r.Date)
	}
	result, e := db.Exec(query, args...)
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
	var kind string
	if e = tx.QueryRow("SELECT kind FROM records WHERE id=?", id).Scan(&kind); e != nil {
		return e
	}
	if !ValidDate(date) && !(kind == "task" && date == "") {
		return errors.New("日期无效")
	}
	switch kind {
	case "habit":
		e = tasks.MarkHabit(tx, id, date, done)
	case "task":
		_, e = tasks.MarkLegacy(tx, id, done)
		if errors.Is(e, sql.ErrNoRows) {
			return tasks.ErrNotFound
		}
	case "med":
		e = markMedicine(tx, id, done)
	default:
		return errors.New("该记录无需打卡")
	}
	if e != nil {
		return e
	}
	return tx.Commit()
}
