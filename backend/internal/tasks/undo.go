package tasks

import (
	"crypto/rand"
	"database/sql"
	"fmt"
)

func saveUndo(tx *sql.Tx, requestID string, ids []int64) (string, error) {
	if _, err := tx.Exec("DELETE FROM task_undo WHERE expires_at<=unixepoch()"); err != nil {
		return "", err
	}
	token := rand.Text()
	// 仅备份可撤销字段。标题、正文、排期即使在同次自动保存中更改，也不随撤销回退。
	_, err := tx.Exec(`INSERT INTO task_undo(token,request_id,expires_at,snapshot)
		SELECT ?,nullif(?,''),unixepoch()+30,json_group_array(json_object(
		'id',m.record_id,'version',m.version+1,'list',m.list_id,'section',m.section_id,
		'status',m.status,'completed',m.completed_at,'priority',m.priority,'tag',r.tag,
		'position',m.sort_order,'deleted',m.deleted_at))
		FROM task_meta m JOIN records r ON r.id=m.record_id WHERE m.record_id IN (SELECT value FROM json_each(?))`, token, requestID, idSet(ids))
	return token, err
}

func replayToken(tx *sql.Tx, requestID string) (string, error) {
	var token string
	err := tx.QueryRow("SELECT token FROM task_undo WHERE request_id=? AND expires_at>unixepoch()", requestID).Scan(&token)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return token, err
}

func undo(tx *sql.Tx, token string) ([]int64, error) {
	var snapshot string
	err := tx.QueryRow("DELETE FROM task_undo WHERE token=? AND expires_at>unixepoch() RETURNING snapshot", token).Scan(&snapshot)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w：撤销已过期或已使用", ErrConflict)
	}
	if err != nil {
		return nil, err
	}
	// 每行都必须仍是原操作产生的版本。任一行丢失或变化，整个事务连同令牌消费一起回滚。
	rows, err := tx.Query(`UPDATE task_meta AS m SET list_id=json_extract(j.value,'$.list'),
		section_id=json_extract(j.value,'$.section'),status=json_extract(j.value,'$.status'),
		completed_at=json_extract(j.value,'$.completed'),priority=json_extract(j.value,'$.priority'),
		sort_order=json_extract(j.value,'$.position'),deleted_at=json_extract(j.value,'$.deleted'),
		version=version+1 FROM json_each(?) j WHERE m.record_id=json_extract(j.value,'$.id')
		AND m.version=json_extract(j.value,'$.version')
		AND EXISTS(SELECT 1 FROM task_lists l WHERE l.id=json_extract(j.value,'$.list') AND l.archived_at IS NULL)
		AND (json_extract(j.value,'$.section') IS NULL OR EXISTS(SELECT 1 FROM task_sections s
			WHERE s.id=json_extract(j.value,'$.section') AND s.list_id=json_extract(j.value,'$.list')))
		RETURNING record_id`, snapshot)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	var count int
	if err = tx.QueryRow("SELECT json_array_length(?)", snapshot).Scan(&count); err != nil {
		return nil, err
	}
	if len(ids) != count {
		return nil, ErrConflict
	}
	if err = clearCascades(tx, idSet(ids)); err != nil {
		return nil, err
	}
	// 不让 by_kind 索引反向驱动 JSON 扫描，按快照内的主键逐项回填。
	_, err = tx.Exec(`UPDATE records AS r NOT INDEXED SET done=json_extract(j.value,'$.status')='done',
		tag=json_extract(j.value,'$.tag'),updated=unixepoch() FROM json_each(?) j
		WHERE r.id=json_extract(j.value,'$.id') AND r.kind='task'`, snapshot)
	return ids, err
}
