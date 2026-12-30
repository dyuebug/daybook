package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"daybook/internal/agentschema"
	"daybook/internal/calendarschema"
	"daybook/internal/linkschema"
	"daybook/internal/notificationschema"
	"daybook/internal/taskschema"

	_ "modernc.org/sqlite"
)

type inspection struct {
	Version       int
	SummarySHA256 string
}

// SQLite 打开 WAL 时可能重建共享内存，关闭时可能写回主库。只打开校验专用副本。
func inspect(dir string) (inspection, error) {
	var summary inspection
	tmp, err := os.MkdirTemp("", "daybook-check-")
	if err != nil {
		return summary, err
	}
	defer os.RemoveAll(tmp)
	if err = stageSQLite(dir, tmp); err != nil {
		return summary, err
	}
	db, err := sql.Open("sqlite", filepath.Join(tmp, "daybook.db"))
	if err != nil {
		return summary, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var status string
	if err = db.QueryRow("PRAGMA integrity_check").Scan(&status); err != nil || status != "ok" {
		return summary, errors.New("SQLite 完整性校验失败")
	}
	var valid bool
	if err = db.QueryRow("SELECT NOT EXISTS(SELECT 1 FROM pragma_foreign_key_check)").Scan(&valid); err != nil || !valid {
		return summary, errors.New("SQLite 外键校验失败")
	}
	err = db.QueryRow(`SELECT max(version),
        min(version)=1 AND count(*)=max(version)
        AND EXISTS(SELECT 1 FROM prefs WHERE key='tasks.instance' AND length(value)=32)
        AND EXISTS(SELECT 1 FROM prefs WHERE key='pair' AND value!='')
        FROM task_migrations`).Scan(&summary.Version, &valid)
	if err != nil || !valid || summary.Version < 7 || summary.Version > 11 {
		return summary, errors.New("仅支持任务数据库 v7 至 v11，请核对迁移序列、实例与配对配置")
	}
	// 拒绝版本号与执行块表不匹配的库，避免丢失旧清单未覆盖的计划时间。
	if err = db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name='task_time_blocks' AND type='table')=(? >= 10)
		AND (? < 10 OR EXISTS(SELECT 1 FROM pragma_index_list('task_time_blocks') WHERE name='task_blocks_time'))`,
		summary.Version, summary.Version).Scan(&valid); err != nil || !valid {
		return summary, errors.New("任务执行块结构与迁移版本不一致")
	}
	if err = taskschema.Check(db, summary.Version); err != nil {
		return summary, err
	}
	summary.SummarySHA256, err = businessDigest(db, summary.Version)
	return summary, err
}

func stageSQLite(dir, tmp string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	out, err := os.OpenRoot(tmp)
	if err != nil {
		return err
	}
	defer out.Close()
	for _, suffix := range []string{"", "-wal", "-journal"} {
		name := "daybook.db" + suffix
		info, err := root.Lstat(name)
		if suffix != "" && os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || suffix == "" && info.Size() == 0 {
			return errors.New("缺少有效的 daybook.db 或存在无效附属文件")
		}
		if _, _, err = copyFile(root, out, name); err != nil {
			return err
		}
	}
	return nil
}

// 清单只保存摘要，不记录具体日期、数值、用药状态或配对信息。
func businessDigest(db *sql.DB, version int) (string, error) {
	queries := []string{
		`SELECT json_array(kind,done,remind,count(*)) FROM records
            GROUP BY kind,done,remind ORDER BY kind,done,remind`,
		`SELECT json_array(e.record_id,e.date,g.unit,e.amount)
            FROM habit_entries e LEFT JOIN habit_goals g ON g.record_id=e.record_id AND g.effective=(
                SELECT max(effective) FROM habit_goals WHERE record_id=e.record_id AND effective<=e.date)
            ORDER BY e.record_id,e.date`,
	}
	if version >= 8 {
		queries = append(queries,
			`SELECT json_array(record_id,date,action,amount,revoked_at) FROM habit_events ORDER BY id`,
			`SELECT json_array(r.id,r.date,d.metric,m.unit,r.amount,d.secondary,d.deleted_at,r.done,r.remind)
               FROM records r JOIN health_details d ON r.id=d.record_id
               JOIN health_metrics m ON m.code=d.metric ORDER BY r.id`,
			`SELECT json_array(record_id,valid_from,valid_until,metric,mode)
               FROM habit_health_links ORDER BY record_id,valid_from`)
	}
	if version >= 9 {
		queries = append(queries,
			`SELECT json_array(record_id,code,earned_date,active,read_at) FROM habit_achievements ORDER BY id`,
			`SELECT json_array(record_id,date,read_at) FROM habit_pending_reads ORDER BY record_id,date`)
	}
	// 无日历的历史库保留原查询次序与摘要，兼容原有清单。
	calendarVersion, err := calendarschema.Version(db)
	if err != nil {
		return "", err
	}
	if calendarVersion != 0 {
		if err = calendarschema.Validate(db); err != nil {
			return "", err
		}
		queries = append(queries,
			`SELECT json_array(version,applied_at) FROM calendar_migrations ORDER BY version`,
			`SELECT json_array(id,name,color,description,sort_order,archived_at,version,created_at,updated_at)
			 FROM calendars ORDER BY id`,
			`SELECT json_array(id,default_calendar_id,timezone,work_week,work_start,work_end,default_minutes,version)
			 FROM calendar_preferences ORDER BY id`,
			`SELECT json_array(id,uid,calendar_id,title,description,location,color,busy,all_day,start_date,end_date,
			 start_time,end_time,tzid,start_offset,end_offset,start_at,end_at,rule,version,created_at,updated_at,deleted_at)
			 FROM calendar_events ORDER BY id`,
			`SELECT json_array(instance,request_id,operation,fingerprint,result_id,result_version,receipt,created_at)
			 FROM calendar_requests ORDER BY instance,request_id`)
	}
	if calendarVersion >= 2 {
		queries = append(queries,
			`SELECT json_array(event_id,original_key,action,override_fields,actual_start_at,actual_end_at,
			 actual_start_date,actual_end_date,version) FROM calendar_event_exceptions ORDER BY event_id,original_key`,
			`SELECT json_array(old_event_id,old_key,new_event_id,new_key)
			 FROM calendar_occurrence_map ORDER BY old_event_id,old_key`)
	}
	if version >= 10 {
		queries = append(queries, `SELECT json_array(record_id,start_at,end_at,tzid,updated_at)
		 FROM task_time_blocks ORDER BY record_id`)
	}
	if version >= 11 {
		queries = append(queries,
			`SELECT json_array(id,record_id,instance,document_id) FROM task_documents ORDER BY id`,
			`SELECT json_array(block_id,record_id,start_at,end_at,tzid,updated_at) FROM task_segments ORDER BY block_id`,
			`SELECT json_array(record_id,version,at,status,estimate,due_date,action) FROM task_activity ORDER BY record_id,version`,
			`SELECT json_array(record_id,predecessor_id) FROM task_dependencies ORDER BY record_id,predecessor_id`,
			`SELECT json_array(id,name,kind,content,created_at) FROM task_templates ORDER BY id`)
	}
	if calendarVersion >= 3 {
		queries = append(queries, `SELECT json_array(session_id,event_id,original_key)
		 FROM focus_event_links ORDER BY session_id`)
	}
	if calendarVersion >= 4 {
		queries = append(queries, `SELECT json_array(event_id,original_key,target_kind,target_instance,target_id)
		 FROM calendar_event_relations ORDER BY event_id,original_key,target_kind,target_instance,target_id`)
	}
	if calendarVersion >= 5 {
		queries = append(queries,
			`SELECT json_array(id,event_id,offset_value,offset_unit,local_clock,channel,enabled,active_from)
			 FROM calendar_event_reminders ORDER BY id`,
			`SELECT json_array(event_id,original_key,rule_id,channel,fire_at,event_version,state,attempts,next_at,lease_id,lease_until)
			 FROM calendar_deliveries ORDER BY event_id,original_key,rule_id,channel,fire_at`)
	}
	enabled, err := agentschema.Check(db)
	if err != nil {
		return "", err
	}
	if enabled {
		queries = append(queries,
			`SELECT json_array(id,scope,conversation,version,payload) FROM assistant_plans ORDER BY id`,
			`SELECT json_array(scope,request,fingerprint,plan,version,operation,state,created) FROM assistant_actions ORDER BY scope,request`)
	}
	notifications, err := notificationschema.Check(db)
	if err != nil {
		return "", err
	}
	if notifications {
		queries = append(queries,
			`SELECT json_array(id,is_read,deleted,until_at,revision) FROM notification_marks ORDER BY id`,
			`SELECT json_array(id,version,enabled,config,since,binding) FROM automation_rules ORDER BY id`,
			`SELECT json_array(id,rule_id,version,cycle,template,at,state,message,error,channel,attempts,next_at) FROM automation_runs ORDER BY id`)
	}
	links, err := linkschema.Check(db)
	if err != nil {
		return "", err
	}
	if links {
		queries = append(queries,
			`SELECT json_array(id,instance,kind,title,description,category,status,start,end,version,created,updated,options) FROM link_items ORDER BY id`,
			`SELECT json_array(source,target,created) FROM link_edges ORDER BY source,target`,
			`SELECT json_array(item,version,action,at,current,total,memo) FROM link_history ORDER BY item,version`,
			`SELECT json_array(instance,request,fingerprint,result) FROM link_receipts ORDER BY instance,request`)
	}
	h := sha256.New()
	for i, query := range queries {
		fmt.Fprintln(h, i)
		rows, err := db.Query(query)
		if err != nil {
			return "", err
		}
		for rows.Next() {
			var row string
			if err := rows.Scan(&row); err != nil {
				rows.Close()
				return "", err
			}
			fmt.Fprintln(h, row)
		}
		if err = rows.Err(); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
