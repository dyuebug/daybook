package tasks

import (
	"database/sql"
	"encoding/json"
	"strconv"

	"daybook/backend/internal/storage"
)

type savedFilter struct {
	ID       int64             `json:"id"`
	Name     string            `json:"name"`
	Criteria map[string]string `json:"criteria"`
}

func savedFilters(db storage.Queryer) ([]savedFilter, error) {
	return storage.Query(db, `SELECT value FROM prefs WHERE key GLOB 'tasks.filter.*'
        ORDER BY length(key),key`, func(r *sql.Rows, f *savedFilter) error {
		var raw string
		if err := r.Scan(&raw); err != nil {
			return err
		}
		return json.Unmarshal([]byte(raw), f)
	})
}

// revision 单调递增，不复用已删除的筛选 ID。条件只保存关联 ID，
// 分类删除后旧条件仍匹配空集，不能意外放宽筛选范围。
func (c catalogRequest) filter(tx *sql.Tx) (int64, error) {
	id := c.ID
	if c.Action == "create" {
		id = *c.Revision + 1
	}
	key := "tasks.filter." + strconv.FormatInt(id, 10)
	if c.Action == "delete" {
		return id, checkChange(tx.Exec("DELETE FROM prefs WHERE key=?", key))
	}
	if c.Action != "create" && c.Action != "update" || c.Criteria == nil {
		return 0, ErrInvalid
	}
	f, err := parseCriteria(c.Criteria)
	if err != nil {
		return 0, err
	}
	if f.ListID != 0 {
		if _, err = catalogID(tx.QueryRow("SELECT id FROM task_lists WHERE id=?", f.ListID)); err != nil {
			return 0, err
		}
	}
	if f.TagID != 0 {
		if _, err = catalogID(tx.QueryRow("SELECT id FROM task_tags WHERE id=?", f.TagID)); err != nil {
			return 0, err
		}
	}
	for k, v := range c.Criteria {
		if v == "" {
			delete(c.Criteria, k)
		}
	}
	raw, err := json.Marshal(savedFilter{ID: id, Name: c.Name, Criteria: c.Criteria})
	if err != nil {
		return 0, err
	}
	if c.Action == "create" {
		return id, checkChange(tx.Exec("INSERT INTO prefs(key,value) VALUES(?,?)", key, string(raw)))
	}
	return id, checkChange(tx.Exec("UPDATE prefs SET value=? WHERE key=?", string(raw), key))
}
