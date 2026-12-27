package tasks

import "database/sql"

// 批量完成与撤销共用同一过渡逻辑。普通任务不逐条查询。
type repeatStatus struct {
	id     int64
	status string
}

func repeatStatuses(tx *sql.Tx, ids, set string) ([]repeatStatus, error) {
	rows, err := tx.Query("SELECT record_id,status FROM task_meta WHERE series_id IS NOT NULL AND record_id IN ("+ids+") ORDER BY record_id", set)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []repeatStatus
	for rows.Next() {
		var s repeatStatus
		if err = rows.Scan(&s.id, &s.status); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func applyTransitions(tx *sql.Tx, before []repeatStatus) error {
	for _, s := range before {
		t, err := scanTask(tx.QueryRow(projection+"m.record_id=?", s.id))
		if err != nil {
			return err
		}
		if err = repeatTransition(tx, t, s.status); err != nil {
			return err
		}
	}
	return nil
}

// 撤销清单移动或优先级时恢复模板中对应字段，不撤销同次保存的其它编辑。
func rememberTemplates(tx *sql.Tx, token string, move, priority bool) error {
	if !move && !priority {
		return nil
	}
	_, err := tx.Exec(`UPDATE task_undo SET snapshot=(
   SELECT json_group_array(json_set(j.value,
      '$.futureList',CASE WHEN ?1 THEN json_extract(s.template,'$.ListID') END,
      '$.futureSection',CASE WHEN ?1 THEN json_extract(s.template,'$.SectionID') END,
      '$.futurePriority',CASE WHEN ?2 THEN json_extract(s.template,'$.Priority') END))
   FROM json_each(task_undo.snapshot) j LEFT JOIN task_series s
    ON s.head_id=json_extract(j.value,'$.id') AND s.stopped=0)
  WHERE token=?3`, move, priority, token)
	return err
}

func restoreTemplates(tx *sql.Tx, snapshot string) error {
	_, err := tx.Exec(`UPDATE task_series AS s SET template=json_set(s.template,
 '$.ListID',coalesce(json_extract(j.value,'$.futureList'),json_extract(s.template,'$.ListID')),
 '$.SectionID',coalesce(json_extract(j.value,'$.futureSection'),json_extract(s.template,'$.SectionID')),
 '$.Priority',coalesce(json_extract(j.value,'$.futurePriority'),json_extract(s.template,'$.Priority')))
 FROM json_each(?) j JOIN task_occurrences o ON o.record_id=json_extract(j.value,'$.id')
 WHERE s.id=o.series_id AND (json_extract(j.value,'$.futureList') IS NOT NULL OR json_extract(j.value,'$.futurePriority') IS NOT NULL)`, snapshot)
	return err
}

func moveTemplates(tx *sql.Tx, set, token string) error {
	if err := rememberTemplates(tx, token, true, false); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE task_series AS s SET template=json_set(s.template,
  '$.ListID',m.list_id,'$.SectionID',coalesce(m.section_id,0))
 FROM task_meta m WHERE m.record_id=s.head_id AND s.stopped=0 AND m.status<>'done'
  AND m.record_id IN (SELECT value FROM json_each(?))`, set)
	return err
}
