package tasks

import (
	"database/sql"
	"fmt"
)

func (c catalogRequest) create(tx *sql.Tx) (int64, error) {
	switch c.Kind {
	case "folder":
		f, err := CreateFolder(tx, Folder{Name: c.Name})
		return f.ID, err
	case "list":
		l := TaskList{Name: c.Name, Color: c.Color, Icon: c.Icon}
		assign(&l.FolderID, c.FolderID)
		l, err := CreateList(tx, l)
		return l.ID, err
	case "section":
		s, err := CreateSection(tx, Section{Name: c.Name, ListID: c.ListID})
		return s.ID, err
	case "tag":
		t, err := CreateTag(tx, Tag{Name: c.Name, Color: c.Color})
		if err == ErrInvalid {
			return 0, fmt.Errorf("%w：标签名称已存在", err)
		}
		return t.ID, err
	}
	return 0, ErrInvalid
}

func (c catalogRequest) update(tx *sql.Tx) error {
	switch c.Kind {
	case "folder":
		return checkChange(tx.Exec("UPDATE task_folders SET name=? WHERE id=?", c.Name, c.ID))
	case "list":
		if c.FolderID != nil && *c.FolderID != 0 {
			if _, err := catalogID(tx.QueryRow("SELECT id FROM task_folders WHERE id=?", *c.FolderID)); err != nil {
				return err
			}
		}
		return checkChange(tx.Exec(`UPDATE task_lists SET name=coalesce(nullif(?1,''),name),
            color=coalesce(nullif(?2,''),color),icon=coalesce(nullif(?3,''),icon),
            folder_id=nullif(coalesce(?4,folder_id),0) WHERE id=?5`, c.Name, c.Color, c.Icon, c.FolderID, c.ID))
	case "section":
		return checkChange(tx.Exec("UPDATE task_sections SET name=? WHERE id=? AND (?=0 OR list_id=?)", c.Name, c.ID, c.ListID, c.ListID))
	case "tag":
		return c.changeTag(tx)
	}
	return ErrInvalid
}

// 只允许同一个父级内的完整排列。负位置保证后续默认位置为 0 的新项仍排在末尾。
func (c catalogRequest) reorder(tx *sql.Tx) error {
	if len(c.IDs) == 0 || c.ID != 0 {
		return ErrInvalid
	}
	table, where, parent := "", "", int64(0)
	switch c.Kind {
	case "folder":
		table, where = "task_folders", "?1=0"
	case "list":
		table, where = "task_lists", "id<>1 AND archived_at IS NULL AND coalesce(folder_id,0)=?1"
		assign(&parent, c.FolderID)
	case "section":
		table, where, parent = "task_sections", "list_id=?1", c.ListID
	default:
		return ErrInvalid
	}
	set := idSet(c.IDs)
	var total, matched int
	if err := tx.QueryRow("SELECT count(*),count(*) FILTER(WHERE id IN (SELECT value FROM json_each(?2))) FROM "+table+" WHERE "+where, parent, set).Scan(&total, &matched); err != nil {
		return err
	}
	if total != len(c.IDs) || matched != total {
		return fmt.Errorf("%w：请提交同一层级的完整顺序", ErrInvalid)
	}
	_, err := tx.Exec("UPDATE "+table+" AS t SET sort_order=j.key-? FROM json_each(?) j WHERE t.id=j.value", total, set)
	return err
}

func (c catalogRequest) remove(tx *sql.Tx) error {
	switch c.Kind {
	case "folder":
		// 清单外键 ON DELETE SET NULL，清单及任务保留。
		return checkChange(tx.Exec("DELETE FROM task_folders WHERE id=?", c.ID))
	case "list":
		return c.removeList(tx)
	case "section":
		set, err := catalogTaskSet(tx, "SELECT record_id FROM task_meta WHERE section_id=?", c.ID)
		if err != nil {
			return err
		}
		if err = touchCatalog(tx, set); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE task_meta SET section_id=NULL WHERE section_id=?", c.ID); err != nil {
			return err
		}
		return checkChange(tx.Exec("DELETE FROM task_sections WHERE id=? AND (?=0 OR list_id=?)", c.ID, c.ListID, c.ListID))
	case "tag":
		return c.changeTag(tx)
	}
	return ErrInvalid
}

func catalogTaskSet(tx *sql.Tx, query string, id int64) (string, error) {
	var set string
	err := tx.QueryRow("SELECT json_group_array(record_id) FROM ("+query+")", id).Scan(&set)
	return set, err
}

// 分类改动递增任务版本以阻止旧草稿和过期撤销。仅推进仍匹配的同批删除凭证，
// 已经单独恢复再删除的子项不能重新加入旧批次。
func touchCatalog(tx *sql.Tx, set string) error {
	if set == "[]" {
		return nil
	}
	for _, side := range []string{"child", "parent"} {
		_, err := tx.Exec(`UPDATE task_cascades AS c SET `+side+`_version=m.version+1
            FROM task_meta m WHERE c.`+side+`_id=m.record_id AND c.`+side+`_version=m.version
            AND m.deleted_at IS NOT NULL AND m.record_id IN (SELECT value FROM json_each(?))`, set)
		if err != nil {
			return err
		}
	}
	return touch(tx, set)
}

func (c catalogRequest) removeList(tx *sql.Tx) error {
	target := InboxID
	switch c.Mode {
	case "move":
		target = c.TargetID
		if target == c.ID {
			return ErrInvalid
		}
		if _, err := catalogID(tx.QueryRow("SELECT id FROM task_lists WHERE id=? AND archived_at IS NULL", target)); err != nil {
			return err
		}
	case "inbox", "trash":
	default:
		return fmt.Errorf("%w：请选择清单中任务的处理方式", ErrInvalid)
	}
	// 仅本次移出过原清单时，后续模板仍受影响。同步推进这类当前项版本，拦截旧草稿和撤销。
	all, err := catalogTaskSet(tx, `SELECT record_id FROM task_meta WHERE list_id=?1
		UNION SELECT head_id AS record_id FROM task_series WHERE head_id IS NOT NULL
		AND json_extract(template,'$.ListID')=?1`, c.ID)
	if err != nil {
		return err
	}
	if c.Mode == "trash" {
		// 已在回收站的任务保持原删除时间，不参与本次联动。
		live, err := catalogTaskSet(tx, "SELECT record_id FROM task_meta WHERE list_id=? AND deleted_at IS NULL", c.ID)
		if err != nil {
			return err
		}
		if err = deleteBatch(tx, live); err != nil {
			return err
		}
	}
	if err = touchCatalog(tx, all); err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE task_meta SET list_id=?,section_id=NULL WHERE list_id=?", target, c.ID); err != nil {
		return err
	}
	// 只迁移仍指向原清单的模板，保留用户另行指定的未来清单。
	if _, err = tx.Exec(`UPDATE task_series SET template=json_set(template,'$.ListID',?,'$.SectionID',0)
		WHERE json_extract(template,'$.ListID')=?`, target, c.ID); err != nil {
		return err
	}
	return checkChange(tx.Exec("DELETE FROM task_lists WHERE id=?", c.ID))
}

func (c catalogRequest) changeTag(tx *sql.Tx) error {
	var previous string
	err := tx.QueryRow("SELECT name FROM task_tags WHERE id=?", c.ID).Scan(&previous)
	if err == sql.ErrNoRows {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if c.Action == "update" {
		res, err := tx.Exec("UPDATE OR IGNORE task_tags SET name=?,color=coalesce(nullif(?,''),color) WHERE id=?", c.Name, c.Color, c.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return fmt.Errorf("%w：标签名称已存在", ErrInvalid)
		}
		if previous == c.Name {
			return nil
		}
	}
	set, err := catalogTaskSet(tx, "SELECT record_id FROM task_tag_links WHERE tag_id=?", c.ID)
	if err != nil {
		return err
	}
	if err = touchCatalog(tx, set); err != nil {
		return err
	}
	// 旧编辑器以 tag 存优先级或单个自定义标签，不能覆盖已有优先级。
	name := c.Name
	if c.Action == "delete" {
		name = ""
	}
	_, err = tx.Exec(`UPDATE records AS r SET tag=CASE WHEN ?1 NOT IN ('',?3,?4,?5,?6) THEN ?1
        ELSE CASE m.priority WHEN 1 THEN ?4 WHEN 2 THEN ?5 WHEN 3 THEN ?6 ELSE ?3 END END
        FROM task_meta m WHERE r.id=m.record_id AND r.kind='task'
        AND r.id IN (SELECT value FROM json_each(?2)) AND trim(r.tag)=?7 COLLATE NOCASE
        AND r.tag NOT IN (?3,?4,?5,?6)`, name, set, priorities[0], priorities[1], priorities[2], priorities[3], previous)
	if err != nil {
		return err
	}
	if c.Action == "delete" {
		return checkChange(tx.Exec("DELETE FROM task_tags WHERE id=?", c.ID))
	}
	return nil
}
