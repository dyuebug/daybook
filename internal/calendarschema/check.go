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
		WHERE lower(name)='calendars' OR lower(name) GLOB 'calendar_*')`).Scan(&present)
	if err != nil || !present {
		return 0, err
	}
	var version int
	var valid bool
	err = db.QueryRow(`SELECT coalesce(max(version),0),
		coalesce(min(version)=1 AND count(*)=max(version) AND count(DISTINCT version)=count(*),0)
		FROM calendar_migrations`).Scan(&version, &valid)
	if err != nil || !valid || version > 1 {
		return 0, errors.New("日历数据库版本未知、缺失或不连续")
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
	return nil
}
