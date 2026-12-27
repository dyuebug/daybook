package tasks

import (
	"database/sql"
	"errors"
	"regexp"
	"strings"

	"daybook/backend/internal/storage"
)

type Folder struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	SortOrder int64  `json:"sortOrder"`
}
type TaskList struct {
	ID         int64  `json:"id"`
	FolderID   int64  `json:"folderId"`
	Name       string `json:"name"`
	Color      string `json:"color"`
	Icon       string `json:"icon"`
	SortOrder  int64  `json:"sortOrder"`
	ArchivedAt *int64 `json:"archivedAt"`
	SystemKey  string `json:"systemKey"`
}
type Section struct {
	ID        int64  `json:"id"`
	ListID    int64  `json:"listId"`
	Name      string `json:"name"`
	SortOrder int64  `json:"sortOrder"`
}
type Tag struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

var colorPattern = regexp.MustCompile("^#[0-9a-fA-F]{6}$")
var iconPattern = regexp.MustCompile("^[a-z][a-z0-9-]{0,63}$")

const defaultColor = "#12654e"

// 分类写入只接受有效上级，INSERT ... SELECT 在单条语句内完成检查。
func catalogID(row *sql.Row) (int64, error) {
	var id int64
	err := row.Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrInvalid
	}
	return id, err
}

func CreateFolder(db reader, f Folder) (Folder, error) {
	f.Name = strings.TrimSpace(f.Name)
	if f.ID != 0 || !validText(f.Name, 120) {
		return Folder{}, ErrInvalid
	}
	err := db.QueryRow("INSERT INTO task_folders(name,sort_order) VALUES(?,?) RETURNING id", f.Name, f.SortOrder).Scan(&f.ID)
	return f, err
}

func CreateList(db reader, l TaskList) (TaskList, error) {
	l.Name = strings.TrimSpace(l.Name)
	if l.Color == "" {
		l.Color = defaultColor
	}
	if l.Icon == "" {
		l.Icon = "list"
	}
	if l.ID != 0 || l.FolderID < 0 || l.ArchivedAt != nil || l.SystemKey != "" || l.Name == "收集箱" || !validText(l.Name, 120) || !colorPattern.MatchString(l.Color) || !iconPattern.MatchString(l.Icon) {
		return TaskList{}, ErrInvalid
	}
	var err error
	l.ID, err = catalogID(db.QueryRow(`INSERT INTO task_lists(folder_id,name,color,icon,sort_order)
 SELECT nullif(?1,0),?2,?3,?4,?5 WHERE ?1=0 OR EXISTS(SELECT 1 FROM task_folders WHERE id=?1) RETURNING id`,
		l.FolderID, l.Name, l.Color, l.Icon, l.SortOrder))
	return l, err
}

func CreateSection(db reader, s Section) (Section, error) {
	s.Name = strings.TrimSpace(s.Name)
	if s.ID != 0 || s.ListID <= 0 || !validText(s.Name, 120) {
		return Section{}, ErrInvalid
	}
	var err error
	s.ID, err = catalogID(db.QueryRow(`INSERT INTO task_sections(list_id,name,sort_order)
 SELECT id,?,? FROM task_lists WHERE id=? AND archived_at IS NULL RETURNING id`, s.Name, s.SortOrder, s.ListID))
	return s, err
}

func CreateTag(db reader, t Tag) (Tag, error) {
	t.Name = strings.TrimSpace(t.Name)
	if t.Color == "" {
		t.Color = defaultColor
	}
	if t.ID != 0 || !validText(t.Name, 120) || !colorPattern.MatchString(t.Color) {
		return Tag{}, ErrInvalid
	}
	var err error
	t.ID, err = catalogID(db.QueryRow(`INSERT INTO task_tags(name,color) VALUES(?,?) ON CONFLICT(name) DO NOTHING RETURNING id`, t.Name, t.Color))
	return t, err
}

func Folders(db storage.Queryer) ([]Folder, error) {
	return storage.Query(db, "SELECT id,name,sort_order FROM task_folders ORDER BY sort_order,id", func(r *sql.Rows, f *Folder) error {
		return r.Scan(&f.ID, &f.Name, &f.SortOrder)
	})
}

func Lists(db storage.Queryer) ([]TaskList, error) {
	return storage.Query(db, `SELECT id,coalesce(folder_id,0),name,color,icon,sort_order,archived_at,coalesce(system_key,'')
 FROM task_lists ORDER BY system_key IS NULL,sort_order,id`, func(r *sql.Rows, l *TaskList) error {
		return r.Scan(&l.ID, &l.FolderID, &l.Name, &l.Color, &l.Icon, &l.SortOrder, &l.ArchivedAt, &l.SystemKey)
	})
}

func Sections(db storage.Queryer) ([]Section, error) {
	return storage.Query(db, "SELECT id,list_id,name,sort_order FROM task_sections ORDER BY list_id,sort_order,id", func(r *sql.Rows, s *Section) error {
		return r.Scan(&s.ID, &s.ListID, &s.Name, &s.SortOrder)
	})
}

func Tags(db storage.Queryer) ([]Tag, error) {
	return storage.Query(db, "SELECT id,name,color FROM task_tags ORDER BY name,id", func(r *sql.Rows, t *Tag) error {
		return r.Scan(&t.ID, &t.Name, &t.Color)
	})
}
