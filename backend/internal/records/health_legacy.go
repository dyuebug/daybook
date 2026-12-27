package records

import (
	"database/sql"
	"time"

	"daybook/backend/internal/tasks"
)

// 旧接口没有请求号或版本。仍在单个事务里校验原件并更新联动，不能猜测两次加水是否重试。
func saveLegacyHealth(db *sql.DB, r *Record, keepTag bool) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	loc, err := tasks.Location(tx)
	if err != nil {
		return err
	}
	now := time.Now().In(loc)
	x := measurement{Record: *r, Metric: r.Kind}
	var old measurement
	if r.ID != 0 {
		old, err = measurementByID(tx, r.ID)
		if err != nil {
			return err
		}
		if old.Metric != r.Kind {
			return tasks.ErrConflict
		}
		if keepTag {
			x.Tag = old.Tag
		}
	} else if r.Kind == "water" && r.Time == "" && r.Date == now.Format(time.DateOnly) {
		x.Time = now.Format("15:04")
	}
	if err = x.validateMeasurement(tx, old, now, true); err != nil {
		return err
	}
	if _, err = storeMeasurement(tx, &x, old, now); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	x.Version = 0
	*r = x.Record
	return nil
}

func deleteLegacyHealth(db *sql.DB, id int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	loc, err := tasks.Location(tx)
	if err != nil {
		return err
	}
	old, err := measurementByID(tx, id)
	if err != nil {
		return err
	}
	if !legacyHealthKind(old.Metric) {
		return tasks.ErrConflict
	}
	if _, err = removeMeasurement(tx, old, time.Now().In(loc)); err != nil {
		return err
	}
	return tx.Commit()
}

func markMedicine(tx *sql.Tx, id int64, done bool) error {
	old, err := measurementByID(tx, id)
	if err != nil {
		return err
	}
	if old.Metric != "med" {
		return tasks.ErrInvalid
	}
	if old.Done == done {
		return nil
	}
	loc, err := tasks.Location(tx)
	if err != nil {
		return err
	}
	x := old
	x.Done = done
	if done {
		x.Remind = false
	}
	_, err = storeMeasurement(tx, &x, old, time.Now().In(loc))
	return err
}
