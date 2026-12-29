// Package calendarschema 供主程序和停服备份工具共用只读检查，不打开或升级数据库。
package calendarschema

import (
	"database/sql"
	"errors"
	"fmt"
)

type reader interface {
	QueryRow(string, ...any) *sql.Row
}

// Version 仅在完全没有日历结构时返回旧库标志 0。
func Version(db reader) (int, error) {
	var present bool
	err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema
		WHERE lower(name) IN ('calendars','focus_event_links','focus_event_occurrence') OR lower(name) GLOB 'calendar_*')`).Scan(&present)
	if err != nil || !present {
		return 0, err
	}
	var version int
	var valid bool
	err = db.QueryRow(`SELECT coalesce(max(version),0),
		coalesce(min(version)=1 AND count(*)=max(version) AND count(DISTINCT version)=count(*),0)
		FROM calendar_migrations`).Scan(&version, &valid)
	if err != nil || !valid || version > 5 {
		return 0, errors.New("日历数据库版本未知、缺失或不连续")
	}
	if version == 1 {
		var partial bool
		if err = db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE lower(name) IN
		 ('calendar_event_exceptions','calendar_occurrence_map'))`).Scan(&partial); err != nil || partial {
			return 0, errors.New("日历数据库版本与例外表不符")
		}
	}
	if version < 3 {
		var partial bool
		if err = db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE lower(name) IN
		 ('focus_event_links','focus_event_occurrence'))`).Scan(&partial); err != nil || partial {
			return 0, errors.New("日历数据库版本与专注关联表不符")
		}
	}
	if version < 4 {
		var partial bool
		if err = db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE lower(name) IN
		 ('calendar_event_relations','calendar_relation_target'))`).Scan(&partial); err != nil || partial {
			return 0, errors.New("日历数据库版本与内容关联表不符")
		}
	}
	if version < 5 {
		var partial bool
		if err = db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE lower(name) IN
		 ('calendar_event_reminders','calendar_reminders_event','calendar_deliveries','calendar_delivery_queue',
		  'calendar_channel_delete','calendar_channel_replace'))`).Scan(&partial); err != nil || partial {
			return 0, errors.New("日历数据库版本与提醒表不符")
		}
	}
	return version, nil
}

// Validate 检查当前版本的必要结构和活动默认日历，不扫描事件正文。
func Validate(db reader) error {
	var valid bool
	err := db.QueryRow(`SELECT
		(SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN
		 ('calendar_migrations','calendars','calendar_preferences','calendar_events','calendar_requests'))=5
		AND EXISTS(SELECT 1 FROM calendar_migrations WHERE version=1 AND applied_at IS NOT NULL)
		AND EXISTS(SELECT 1 FROM calendar_preferences p JOIN calendars c ON p.default_calendar_id=c.id
		 WHERE p.id=1 AND c.archived_at IS NULL)
		AND EXISTS(SELECT 1 FROM pragma_index_list('calendars') WHERE name='calendar_order')
		AND EXISTS(SELECT 1 FROM pragma_index_list('calendar_events') WHERE name='calendar_events_calendar' AND partial=1)
		AND (SELECT count(*) FROM pragma_index_list('calendar_events') WHERE partial=1 AND name IN
		 ('calendar_events_start','calendar_events_end','calendar_events_dates','calendar_events_series'))=4
		AND EXISTS(SELECT 1 FROM sqlite_schema WHERE type='trigger' AND tbl_name='calendars' AND name='calendar_keep_default')
		AND EXISTS(SELECT 1 FROM sqlite_schema WHERE type='trigger' AND tbl_name='calendar_preferences' AND name='calendar_default_active')
		AND (SELECT count(*) FROM pragma_table_info('calendars') WHERE name IN
		 ('id','name','color','description','sort_order','archived_at','version','created_at','updated_at'))=9
		AND (SELECT count(*) FROM pragma_table_info('calendar_preferences') WHERE name IN
		 ('id','default_calendar_id','timezone','work_week','work_start','work_end','default_minutes','version'))=8
		AND (SELECT count(*) FROM pragma_table_info('calendar_events') WHERE name IN
		 ('id','uid','calendar_id','title','description','location','color','busy','all_day','start_date','end_date',
		  'start_time','end_time','tzid','start_offset','end_offset','start_at','end_at','rule','version','created_at','updated_at','deleted_at'))=23
		AND (SELECT count(*) FROM pragma_table_info('calendar_requests') WHERE name IN
		 ('instance','request_id','operation','fingerprint','result_id','result_version','receipt','created_at'))=8`).Scan(&valid)
	if err != nil {
		return fmt.Errorf("检查日历数据库结构失败: %w", err)
	}
	if !valid {
		return errors.New("日历数据库结构或默认日历不完整")
	}
	version, err := Version(db)
	if err != nil || version < 2 {
		return err
	}
	err = db.QueryRow(`SELECT
		EXISTS(SELECT 1 FROM calendar_migrations WHERE version=2 AND applied_at IS NOT NULL)
		AND (SELECT count(*) FROM pragma_table_info('calendar_event_exceptions') WHERE name IN
		 ('event_id','original_key','action','override_fields','actual_start_at','actual_end_at',
		  'actual_start_date','actual_end_date','version'))=9
		AND (SELECT count(*) FROM pragma_table_info('calendar_occurrence_map') WHERE name IN
		 ('old_event_id','old_key','new_event_id','new_key'))=4
		AND (SELECT count(*) FROM pragma_index_list('calendar_occurrence_map') WHERE "unique"=1)=2
		AND EXISTS(SELECT 1 FROM pragma_index_list('calendar_event_exceptions') WHERE origin='pk')
		AND EXISTS(SELECT 1 FROM pragma_index_list('calendar_event_exceptions') WHERE name='calendar_exception_keys')
		AND (SELECT count(*) FROM pragma_index_list('calendar_event_exceptions') WHERE partial=1 AND name IN
		 ('calendar_exception_dates','calendar_exception_times'))=2`).Scan(&valid)
	if err != nil || !valid {
		return errors.New("日历数据库结构缺少重复例外或映射")
	}
	if version < 3 {
		return nil
	}
	err = db.QueryRow(`SELECT
		EXISTS(SELECT 1 FROM calendar_migrations WHERE version=3 AND applied_at IS NOT NULL)
		AND EXISTS(SELECT 1 FROM pragma_table_info('focus_sessions') WHERE name='id' AND pk=1)
		AND EXISTS(SELECT 1 FROM pragma_table_info('focus_event_links') WHERE name='session_id' AND pk=1)
		AND (SELECT count(*) FROM pragma_table_info('focus_event_links') WHERE name IN ('event_id','original_key') AND "notnull"=1)=2
		AND EXISTS(SELECT 1 FROM pragma_foreign_key_list('focus_event_links')
		 WHERE "from"='session_id' AND "table"='focus_sessions' AND "to"='id' AND on_delete='CASCADE')
		AND EXISTS(SELECT 1 FROM pragma_foreign_key_list('focus_event_links')
		 WHERE "from"='event_id' AND "table"='calendar_events' AND "to"='id' AND on_delete='NO ACTION')
		AND EXISTS(SELECT 1 FROM pragma_index_list('focus_event_links') WHERE name='focus_event_occurrence' AND partial=0 AND "unique"=0)
		AND (SELECT group_concat(name,',' ORDER BY seqno) FROM pragma_index_info('focus_event_occurrence'))='event_id,original_key'`).Scan(&valid)
	if err != nil || !valid {
		return errors.New("日历数据库结构缺少专注关联、外键或索引")
	}
	if version < 4 {
		return nil
	}
	err = db.QueryRow(`SELECT
		EXISTS(SELECT 1 FROM calendar_migrations WHERE version=4 AND applied_at IS NOT NULL)
		AND (SELECT group_concat(name,',' ORDER BY pk) FROM pragma_table_info('calendar_event_relations')
		 WHERE pk>0 AND "notnull"=1 AND type=CASE WHEN pk=1 THEN 'INTEGER' ELSE 'TEXT' END)
		 ='event_id,original_key,target_kind,target_instance,target_id'
		AND (SELECT count(*) FROM pragma_foreign_key_list('calendar_event_relations'))=1
		AND EXISTS(SELECT 1 FROM pragma_foreign_key_list('calendar_event_relations')
		 WHERE "from"='event_id' AND "table"='calendar_events' AND "to"='id' AND on_delete='NO ACTION')
		AND EXISTS(SELECT 1 FROM pragma_index_list('calendar_event_relations') WHERE name='calendar_relation_target' AND partial=0 AND "unique"=0)
		AND (SELECT group_concat(name,',' ORDER BY seqno) FROM pragma_index_info('calendar_relation_target'))
		 ='target_kind,target_instance,target_id'`).Scan(&valid)
	if err != nil || !valid {
		return errors.New("日历数据库结构缺少内容关联、外键或索引")
	}
	if version < 5 {
		return nil
	}
	err = db.QueryRow(`SELECT
		EXISTS(SELECT 1 FROM calendar_migrations WHERE version=5 AND applied_at IS NOT NULL)
		AND (SELECT count(*) FROM sqlite_schema WHERE type='trigger' AND tbl_name='channels'
		 AND name IN ('calendar_channel_delete','calendar_channel_replace'))=2
		AND EXISTS(SELECT 1 FROM pragma_table_info('calendar_event_reminders') WHERE name='id' AND pk=1 AND type='INTEGER')
		AND (SELECT count(*) FROM pragma_table_info('calendar_event_reminders') WHERE "notnull"=1 AND pk=0 AND
		 ((type='INTEGER' AND name IN ('event_id','offset_value','enabled','active_from'))
		 OR (type='TEXT' AND name IN ('offset_unit','local_clock','channel'))))=7
		AND (SELECT count(*) FROM pragma_foreign_key_list('calendar_event_reminders'))=1
		AND EXISTS(SELECT 1 FROM pragma_foreign_key_list('calendar_event_reminders')
		 WHERE "from"='event_id' AND "table"='calendar_events' AND "to"='id' AND on_delete='NO ACTION')
		AND EXISTS(SELECT 1 FROM pragma_index_list('calendar_event_reminders') WHERE name='calendar_reminders_event' AND partial=0 AND "unique"=1)
		AND (SELECT group_concat(name,',' ORDER BY seqno) FROM pragma_index_info('calendar_reminders_event'))
		 ='event_id,offset_value,offset_unit,local_clock,channel'
		AND (SELECT group_concat(name,',' ORDER BY pk) FROM pragma_table_info('calendar_deliveries')
		 WHERE pk>0 AND "notnull"=1 AND type=CASE WHEN pk IN (2,4) THEN 'TEXT' ELSE 'INTEGER' END)
		 ='event_id,original_key,rule_id,channel,fire_at'
		AND (SELECT count(*) FROM pragma_table_info('calendar_deliveries') WHERE "notnull"=1 AND pk=0 AND
		 ((type='INTEGER' AND name IN ('event_version','attempts','next_at','lease_until'))
		 OR (type='TEXT' AND name IN ('state','lease_id'))))=6
		AND (SELECT count(*) FROM pragma_foreign_key_list('calendar_deliveries'))=2
		AND EXISTS(SELECT 1 FROM pragma_foreign_key_list('calendar_deliveries')
		 WHERE "from"='event_id' AND "table"='calendar_events' AND "to"='id' AND on_delete='NO ACTION')
		AND EXISTS(SELECT 1 FROM pragma_foreign_key_list('calendar_deliveries')
		 WHERE "from"='rule_id' AND "table"='calendar_event_reminders' AND "to"='id' AND on_delete='NO ACTION')
		AND EXISTS(SELECT 1 FROM pragma_index_list('calendar_deliveries') WHERE name='calendar_delivery_queue' AND partial=0 AND "unique"=0)
		AND (SELECT group_concat(name,',' ORDER BY seqno) FROM pragma_index_info('calendar_delivery_queue'))='state,next_at'`).Scan(&valid)
	if err != nil || !valid {
		return errors.New("日历数据库结构缺少提醒、投递、渠道触发器、外键或索引")
	}
	return nil
}
