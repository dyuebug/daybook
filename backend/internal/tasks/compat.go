package tasks

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
)

// LegacyInput 只接收 records 已校验的旧字段。金额等通用列保持原来的读写契约。
type LegacyInput struct {
	ID, Updated, Version         int64
	Title, Body, Tag, Date, Time string
	Remind, Done, KeepTag        bool
	Amount, Distance, Kcal       float64
}

// 插入触发器为所有入口补齐元数据，也覆盖早期直接写 records 的操作。
func insertRecord(tx *sql.Tx, in LegacyInput) (int64, error) {
	var id int64
	err := tx.QueryRow(`INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
 VALUES('task',?,?,?,?,?,?,?,?,?,?,?) RETURNING id`, in.Title, in.Date, in.Time, in.Body, in.Tag,
		in.Amount, in.Distance, in.Kcal, in.Done, in.Remind, in.Updated).Scan(&id)
	return id, err
}

func legacyStatus(status string, done bool) string {
	if done {
		return Done
	}
	if status == Done {
		return Todo
	}
	return status
}

func SaveLegacy(db *sql.DB, in LegacyInput) (LegacyInput, error) {
	if in.Version < 0 || (in.ID == 0 && in.Version != 0) {
		return LegacyInput{}, ErrInvalid
	}
	return transaction(db, func(tx *sql.Tx) (LegacyInput, error) {
		if in.ID == 0 {
			loc, err := Location(tx)
			if err != nil {
				return LegacyInput{}, err
			}
			s := Schedule{DueDate: in.Date, DueTime: in.Time}
			if err = s.Normalize(loc); err != nil {
				return LegacyInput{}, err
			}
			// 新增标签由 task_created 触发器完成。按同一 trim 和 NOCASE 规则
			// 在写入前检查，复用旧标签或仅修改优先级不改变目录版本。
			var newTag bool
			if in.Tag != "" && !slices.Contains(priorities[:], in.Tag) {
				err = tx.QueryRow(`SELECT trim(?1)<>'' AND NOT EXISTS(
					SELECT 1 FROM task_tags WHERE name=trim(?1))`, in.Tag).Scan(&newTag)
				if err != nil {
					return LegacyInput{}, err
				}
			}
			in.ID, err = insertRecord(tx, in)
			if err == nil && newTag {
				err = bumpCatalog(tx)
			}
			in.Version = 1
			return in, err
		}
		t, err := Get(tx, in.ID)
		if err != nil {
			return LegacyInput{}, err
		}
		// 无版本的旧客户端继续可用。当前编辑器回传列表版本，避免整表单覆盖并发修改。
		if in.Version != 0 && in.Version != t.Version {
			return LegacyInput{}, ErrConflict
		}
		status := legacyStatus(t.Status, in.Done)
		p := Patch{Title: &in.Title, Body: &in.Body, Status: &status, Remind: &in.Remind}
		if day, clock := t.Legacy(); day != in.Date || clock != in.Time {
			s := t.Schedule
			if s.DueDate == "" && s.StartDate != "" {
				s.StartDate, s.StartTime = in.Date, in.Time
			} else {
				s.DueDate, s.DueTime = in.Date, in.Time
			}
			p.Schedule = &s
		}
		if !in.KeepTag {
			if err = legacyTag(tx, t.ID, in.Tag, &p); err != nil {
				return LegacyInput{}, err
			}
		}
		saved, err := update(tx, t, p)
		if err != nil {
			return LegacyInput{}, err
		}
		in.Version, in.Updated = saved.Version, saved.UpdatedAt
		err = tx.QueryRow(`UPDATE records SET amount=?,distance=?,kcal=?,tag=CASE WHEN ? THEN tag ELSE ? END WHERE id=? RETURNING tag`,
			in.Amount, in.Distance, in.Kcal, in.KeepTag, in.Tag, in.ID).Scan(&in.Tag)
		return in, err
	})
}

func legacyTag(tx *sql.Tx, id int64, tag string, p *Patch) error {
	for i, v := range priorities {
		if tag == v || tag == "" {
			p.Priority = &i
			return nil
		}
	}
	name := strings.TrimSpace(tag)
	if name == "" {
		return nil
	}
	// 旧版只有一个标签字段，不能以此覆盖新版的多选关联。
	result, err := tx.Exec("INSERT INTO task_tags(name) VALUES(?) ON CONFLICT(name) DO NOTHING", name)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 {
		if err = bumpCatalog(tx); err != nil {
			return err
		}
	}
	_, err = tx.Exec(`INSERT OR IGNORE INTO task_tag_links(record_id,tag_id)
 SELECT ?,id FROM task_tags WHERE name=?`, id, name)
	return err
}

// MarkLegacy 与调用方共用事务。重复完成不改完成时间和版本。
func MarkLegacy(tx *sql.Tx, id int64, done bool) (string, error) {
	return mark(tx, id, 0, done)
}

func MarkVersion(db *sql.DB, id, version int64, done bool) error {
	if version < 1 {
		return ErrInvalid
	}
	_, err := transaction(db, func(tx *sql.Tx) (string, error) {
		return mark(tx, id, version, done)
	})
	return err
}

func mark(tx *sql.Tx, id, version int64, done bool) (string, error) {
	t, err := Get(tx, id)
	if version == 0 && errors.Is(err, ErrNotFound) {
		return "", sql.ErrNoRows
	}
	if err != nil {
		return "", err
	}
	if version != 0 && version != t.Version {
		return "", ErrConflict
	}
	status := legacyStatus(t.Status, done)
	if t.Status != status {
		if _, err = update(tx, t, Patch{Status: &status}); err != nil {
			return "", err
		}
	}
	return t.Title, nil
}

func MarkByID(db *sql.DB, id int64, done bool) (string, error) {
	return transaction(db, func(tx *sql.Tx) (string, error) { return MarkLegacy(tx, id, done) })
}

// DeleteLegacy 先识别类别。重复删除仍由此入口处理，不能落入通用物理删除。
func DeleteLegacy(db *sql.DB, id int64) (bool, error) {
	return transaction(db, func(tx *sql.Tx) (bool, error) {
		var version int64
		var deleted bool
		err := tx.QueryRow(`SELECT m.version,m.deleted_at IS NOT NULL FROM records r
   JOIN task_meta m ON m.record_id=r.id WHERE r.id=? AND r.kind='task'`, id).Scan(&version, &deleted)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil || deleted {
			return true, err
		}
		_, err = changeDeleted(tx, id, version, true)
		return true, err
	})
}
