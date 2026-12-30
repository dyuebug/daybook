// Package taskschema 供启动和离线备份共用任务扩展校验。
package taskschema

import (
	"database/sql"
	"errors"
)

func Check(db interface{ QueryRow(string, ...any) *sql.Row }, version int) error {
	var count int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('task_segments','task_activity','task_dependencies','task_templates','task_documents')").Scan(&count); err != nil {
		return err
	}
	if version < 11 && count == 0 {
		return nil
	}
	invalid := errors.New("任务执行块结构或任务扩展数据不一致")
	if count != 5 || version < 11 {
		return invalid
	}
	var ok bool
	err := db.QueryRow(`SELECT
 (SELECT count(*) FROM sqlite_schema WHERE type='index' AND name IN ('task_segments_time','task_segments_owner','task_dependents'))=3
 AND (SELECT count(*) FROM sqlite_schema WHERE type='trigger' AND name IN ('task_first_segment','task_sync_segment','task_clear_segment','task_activity_create','task_activity_change'))=5
 AND (SELECT count(*) FROM pragma_table_info('task_documents') WHERE name IN ('id','record_id','instance','document_id'))=4
 AND EXISTS(SELECT 1 FROM pragma_table_info('task_segments') WHERE name='block_id' AND pk=1)
 AND EXISTS(SELECT 1 FROM pragma_foreign_key_list('task_segments') WHERE [table]='task_meta' AND [from]='record_id' AND on_delete='CASCADE')
 AND (SELECT count(*) FROM pragma_table_info('task_activity') WHERE name IN ('record_id','version','at','status','estimate','due_date','action'))=7
 AND (SELECT count(*) FROM pragma_table_info('task_templates') WHERE name IN ('id','name','kind','content','created_at'))=5
 AND (SELECT count(*) FROM pragma_foreign_key_list('task_dependencies') WHERE [table]='task_meta' AND on_delete='CASCADE')=2
 AND NOT EXISTS(SELECT 1 FROM task_time_blocks b LEFT JOIN task_segments s ON s.block_id=(SELECT min(block_id) FROM task_segments WHERE record_id=b.record_id)
 WHERE s.block_id IS NULL OR (s.start_at,s.end_at,s.tzid,s.updated_at)<>(b.start_at,b.end_at,b.tzid,b.updated_at))
 AND NOT EXISTS(SELECT 1 FROM task_segments s LEFT JOIN task_time_blocks b USING(record_id) WHERE b.record_id IS NULL)`).Scan(&ok)
	if err != nil || !ok {
		return invalid
	}
	return nil
}
