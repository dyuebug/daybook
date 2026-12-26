package tasks

import (
	"database/sql"
	"fmt"
)

// 新增子项不会递增父项版本。移动或删除前再核对一次用户确认的活动子项集合。
func checkActiveChildren(tx *sql.Tx, set string) error {
	var missing bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM task_meta WHERE parent_id IN (SELECT value FROM json_each(?1))
		AND deleted_at IS NULL AND archived_at IS NULL AND record_id NOT IN (SELECT value FROM json_each(?1)))`, set).Scan(&missing)
	if err != nil {
		return err
	}
	if missing {
		return fmt.Errorf("%w：请重新确认关联的子任务", ErrConflict)
	}
	return nil
}

func deleteBatch(tx *sql.Tx, set string) error {
	_, err := tx.Exec(`INSERT OR REPLACE INTO task_cascades(child_id,parent_id,child_version,parent_version)
		SELECT c.record_id,p.record_id,c.version+1,p.version+1 FROM task_meta c JOIN task_meta p ON p.record_id=c.parent_id
		WHERE c.parent_id IN (SELECT value FROM json_each(?1)) AND c.record_id IN (SELECT value FROM json_each(?1))`, set)
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE task_meta SET deleted_at=unixepoch() WHERE record_id IN (SELECT value FROM json_each(?))", set)
	return err
}

func clearCascades(tx *sql.Tx, set string) error {
	_, err := tx.Exec(`DELETE FROM task_cascades WHERE child_id IN (SELECT value FROM json_each(?1))
		OR parent_id IN (SELECT value FROM json_each(?1))`, set)
	return err
}

func fallbackInbox(tx *sql.Tx, set string) error {
	_, err := tx.Exec(`UPDATE task_meta SET list_id=1, section_id=NULL WHERE record_id IN (SELECT value FROM json_each(?))
		AND NOT EXISTS (SELECT 1 FROM task_lists l WHERE l.id=task_meta.list_id AND l.archived_at IS NULL)`, set)
	return err
}

func relatedIDs(tx *sql.Tx, query string, ids []int64) ([]int64, error) {
	rows, err := tx.Query(query, idSet(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func restoreDeleted(tx *sql.Tx, ids []int64) ([]int64, error) {
	extra, err := relatedIDs(tx, `SELECT d.child_id FROM task_cascades d
		JOIN task_meta c ON c.record_id=d.child_id AND c.parent_id=d.parent_id AND c.version=d.child_version
		JOIN task_meta p ON p.record_id=d.parent_id AND p.version=d.parent_version
		WHERE c.deleted_at IS NOT NULL AND p.deleted_at IS NOT NULL
		AND d.parent_id IN (SELECT value FROM json_each(?1)) AND d.child_id NOT IN (SELECT value FROM json_each(?1))`, ids)
	if err != nil {
		return nil, err
	}
	ids = append(ids, extra...)
	set := idSet(ids)
	if err = clearCascades(tx, set); err != nil {
		return nil, err
	}
	if err = fallbackInbox(tx, set); err != nil {
		return nil, err
	}
	if _, err = tx.Exec("UPDATE task_meta SET deleted_at=NULL WHERE record_id IN (SELECT value FROM json_each(?))", set); err != nil {
		return nil, err
	}
	return ids, touch(tx, set)
}

func purge(tx *sql.Tx, ids []int64) ([]int64, error) {
	// 外键会自动解除未选子项的关联；显式递增其版本，防止旧草稿把新关系覆盖掉。
	retained, err := relatedIDs(tx, `SELECT record_id FROM task_meta WHERE parent_id IN (SELECT value FROM json_each(?1))
		AND record_id NOT IN (SELECT value FROM json_each(?1))`, ids)
	if err != nil {
		return nil, err
	}
	set := idSet(ids)
	// prefs 无投递外键，须在级联删除 deliveries 前按调度器的完整键清理。
	if _, err = tx.Exec(`DELETE FROM prefs WHERE key IN (
		SELECT 'delivery.error.'||record||'.'||date||'.'||time||'.'||channel FROM deliveries
		WHERE record IN (SELECT value FROM json_each(?)))`, set); err != nil {
		return nil, err
	}
	res, err := tx.Exec(`DELETE FROM records WHERE kind='task' AND id IN (
		SELECT record_id FROM task_meta WHERE deleted_at IS NOT NULL AND record_id IN (SELECT value FROM json_each(?)))`, set)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != int64(len(ids)) {
		return nil, ErrConflict
	}
	if len(retained) > 0 {
		err = touch(tx, idSet(retained))
	}
	return retained, err
}
