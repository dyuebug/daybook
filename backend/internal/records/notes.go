package records

import (
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"daybook/backend/internal/storage"
)

var errNoteConflict = errors.New("备忘录已被修改或删除，请先保留当前内容，再重新加载")

// 请求中断时重发创建快照，或重发一次已经提交的更新，均只确认相同的内容。
func matchesNote(r, old *Record) bool {
	return r.Title == old.Title && r.Body == old.Body && r.Time == old.Time &&
		r.Date == old.Date && r.Tag == old.Tag && r.Remind == old.Remind &&
		r.Amount == old.Amount && r.Distance == old.Distance && r.Kcal == old.Kcal &&
		*r.Pinned == *old.Pinned && *r.FolderID == *old.FolderID
}

func previousNote(tx *sql.Tx, r *Record) (Record, error) {
	var old Record
	old.Kind = "note"
	condition, arg := "id=?", any(r.ID)
	if r.ID == 0 {
		condition, arg = "m.request_id=?", r.RequestID
	}
	err := tx.QueryRow(`SELECT id,title,date,time,body,tag,amount,distance,kcal,remind,updated,
		m.created,m.version,m.pinned,coalesce(m.folder_id,0)
		FROM records JOIN note_meta m ON m.record_id=id WHERE kind='note' AND `+condition, arg).
		Scan(&old.ID, &old.Title, &old.Date, &old.Time, &old.Body, &old.Tag, &old.Amount, &old.Distance,
			&old.Kcal, &old.Remind, &old.Updated, &old.Created, &old.Version, &old.Pinned, &old.FolderID)
	if err == sql.ErrNoRows {
		if r.ID != 0 {
			return Record{}, errNoteConflict
		}
		return Record{}, nil
	}
	return old, err
}

func mergeNoteFields(r, old *Record, keepTag bool) {
	if r.ID != 0 {
		r.RequestID = ""
		if keepTag {
			r.Tag = old.Tag
		}
		if r.Pinned == nil {
			r.Pinned = old.Pinned
		}
		if r.FolderID == nil {
			r.FolderID = old.FolderID
		}
	}
	if r.Pinned == nil {
		r.Pinned = new(bool)
	}
	if r.FolderID == nil {
		r.FolderID = new(int64)
	}
}

func saveNote(db *sql.DB, r *Record, keepTag bool) error {
	badID := func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) }
	if r.ID < 0 || r.Version < 0 || r.ID == 0 && r.Version != 0 ||
		len(r.RequestID) > 128 || strings.IndexFunc(r.RequestID, badID) >= 0 {
		return errors.New("备忘录编号、版本或请求标识无效")
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var old Record
	if r.ID != 0 || r.RequestID != "" {
		old, err = previousNote(tx, r)
		if err != nil {
			return err
		}
	}
	mergeNoteFields(r, &old, keepTag)
	if old.ID != 0 && (r.ID == 0 || r.Version != 0 && r.Version != old.Version) {
		if old.Version == r.Version+1 && matchesNote(r, &old) {
			*r = old
			return nil
		}
		return errNoteConflict
	}
	if *r.FolderID != 0 {
		var exists bool
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM note_folders WHERE id=?)", *r.FolderID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errors.New("文件夹不存在，请重新选择")
		}
	}

	now := time.Now()
	r.Updated = now.Unix()
	// 只有事务成功后才能向调用者回填新 ID 和版本。
	saved := *r
	if err = writeRecord(tx, &saved); err != nil {
		return err
	}
	err = tx.QueryRow(`INSERT INTO note_meta(record_id,created,folder_id,pinned,subsecond,request_id)
		VALUES(?,?,nullif(?,0),?,?,nullif(?,''))
		ON CONFLICT(record_id) DO UPDATE SET folder_id=excluded.folder_id,pinned=excluded.pinned,
			subsecond=excluded.subsecond,version=version+1 RETURNING created,version`,
		saved.ID, r.Updated, *r.FolderID, *r.Pinned, now.Nanosecond(), r.RequestID).Scan(&saved.Created, &saved.Version)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	saved.RequestID = ""
	*r = saved
	return nil
}

func deleteNote(db *sql.DB, id, version int64) error {
	if id <= 0 || version <= 0 {
		return errors.New("备忘录编号或版本无效")
	}
	res, err := db.Exec(`DELETE FROM records WHERE id=? AND kind='note'
		AND EXISTS(SELECT 1 FROM note_meta WHERE record_id=records.id AND version=?)`, id, version)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNoteConflict
	}
	return nil
}

type noteFolder struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func folders(db *sql.DB) ([]noteFolder, error) {
	return storage.Query(db, "SELECT id,name FROM note_folders ORDER BY name,id", func(rows *sql.Rows, f *noteFolder) error {
		return rows.Scan(&f.ID, &f.Name)
	})
}

func saveFolder(db *sql.DB, f *noteFolder) error {
	f.Name = strings.TrimSpace(f.Name)
	if f.ID < 0 || f.Name == "" || utf8.RuneCountInString(f.Name) > 60 || strings.IndexFunc(f.Name, unicode.IsControl) >= 0 {
		return errors.New("请检查文件夹编号和名称，名称为 1–60 字且不能含控制符")
	}
	if f.ID == 0 {
		err := db.QueryRow("INSERT INTO note_folders(name) VALUES(?) ON CONFLICT(name) DO NOTHING RETURNING id", f.Name).Scan(&f.ID)
		if err == sql.ErrNoRows {
			return errors.New("已存在同名文件夹")
		}
		return err
	}
	res, err := db.Exec("UPDATE OR IGNORE note_folders SET name=? WHERE id=?", f.Name, f.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("文件夹不存在或已存在同名文件夹")
	}
	return nil
}

func deleteFolder(db *sql.DB, id int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 提升版本，阻止其他设备把旧分类写回来。整理文件夹不改变正文时间。
	if _, err = tx.Exec("UPDATE note_meta SET folder_id=NULL,version=version+1 WHERE folder_id=?", id); err != nil {
		return err
	}
	res, err := tx.Exec("DELETE FROM note_folders WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("文件夹不存在")
	}
	return tx.Commit()
}
