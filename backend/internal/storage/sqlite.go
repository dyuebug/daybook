// Package storage 管理日序的 SQLite 初始化与全局偏好。
package storage

import (
	"crypto/rand"
	"database/sql"
	"daybook/internal/taskschema"
	_ "embed"
	"fmt"
	"strings"

	"daybook/backend/internal/finance"
	"daybook/internal/agentschema"
	"daybook/internal/linkschema"
	"daybook/internal/notificationschema"

	_ "modernc.org/sqlite"
)

// HealthOrderTimeSQL 用于 records r 与 health_details d 的同日排序。
// 精确时刻（睡眠取终点）始终按时间戳比较。迁移记录只有时分时，借用同日
// 已知的 UTC 偏移作排序参照，不写回时区。完全无时分时返回 NULL。
const HealthOrderTimeSQL = `coalesce(d.end_at,d.measured_at,
 unixepoch(r.date||' '||r.time) + coalesce(max(
   coalesce(d.end_at,d.measured_at) - unixepoch(r.date||' '||r.time)
   - cast(strftime('%S',coalesce(d.end_at,d.measured_at),'unixepoch') as integer)
 ) over (partition by r.date,d.metric),0))`

const schema = `
PRAGMA journal_mode=WAL;
PRAGMA busy_timeout=5000;
PRAGMA foreign_keys=ON;
PRAGMA cache_size=-2048;
CREATE TABLE IF NOT EXISTS records(
 id INTEGER PRIMARY KEY AUTOINCREMENT, kind TEXT NOT NULL, title TEXT NOT NULL, date TEXT NOT NULL, time TEXT NOT NULL,
 body TEXT NOT NULL, tag TEXT NOT NULL, amount REAL NOT NULL, distance REAL NOT NULL, kcal REAL NOT NULL,
 done INTEGER NOT NULL, remind INTEGER NOT NULL, updated INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS by_date ON records(date,time,id);
CREATE INDEX IF NOT EXISTS by_kind ON records(kind,date,time,id);
CREATE INDEX IF NOT EXISTS by_reminder ON records(time,date) WHERE remind=1;
CREATE TABLE IF NOT EXISTS checks(
 record INTEGER REFERENCES records(id) ON DELETE CASCADE, date TEXT NOT NULL, PRIMARY KEY(record,date)
);
CREATE INDEX IF NOT EXISTS check_date ON checks(date,record);
CREATE TABLE IF NOT EXISTS prefs(key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS channels(kind TEXT PRIMARY KEY,config TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS deliveries(
 record INTEGER REFERENCES records(id) ON DELETE CASCADE, date TEXT NOT NULL, time TEXT NOT NULL,
 channel TEXT NOT NULL, state TEXT NOT NULL, attempts INTEGER DEFAULT 0, next INTEGER DEFAULT 0,
 PRIMARY KEY(record,date,time,channel)
);
CREATE INDEX IF NOT EXISTS by_delivery ON deliveries(state,next);
`

//go:embed migrations/001_record_notes.sql
var recordNotes string

//go:embed migrations/002_record_countdowns.sql
var recordCountdowns string

//go:embed migrations/003_record_tasks.sql
var recordTasks string

//go:embed migrations/004_record_task_requests.sql
var taskRequests string

//go:embed migrations/005_record_task_batches.sql
var taskBatches string

//go:embed migrations/006_record_repeat.sql
var taskRepeat string

//go:embed migrations/007_record_alerts.sql
var taskAlerts string

//go:embed migrations/008_record_focus.sql
var taskFocus string

//go:embed migrations/009_record_habits.sql
var taskHabits string

//go:embed migrations/010_record_habit_health.sql
var taskHabitHealth string

//go:embed migrations/011_record_habit_achievements.sql
var taskHabitAchievements string

//go:embed migrations/012_record_task_blocks.sql
var taskTimeBlocks string

//go:embed migrations/013_record_segments.sql
var taskSegments string

//go:embed migrations/013_record_task_relations.sql
var taskRelations string

// 任务独立编号，不占用全库 user_version。脚本与版本记录随外层事务一起提交。
func migrateTasks(tx *sql.Tx) error {
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS task_migrations(
		version INTEGER PRIMARY KEY CHECK(version>0), applied_at INTEGER NOT NULL)`); err != nil {
		return err
	}
	var version, count int
	if err := tx.QueryRow("SELECT coalesce(max(version),0),count(*) FROM task_migrations").Scan(&version, &count); err != nil {
		return err
	}
	scripts := []string{recordTasks, taskRequests, taskBatches, taskRepeat, taskAlerts, taskFocus, taskHabits, taskHabitHealth, taskHabitAchievements, taskTimeBlocks, taskSegments + "\n" + taskRelations}
	if version != count || version > len(scripts) {
		return fmt.Errorf("不支持或不连续的任务数据库版本 %d", version)
	}
	for i := version; i < len(scripts); i++ {
		if _, err := tx.Exec(scripts[i]); err != nil {
			return fmt.Errorf("任务数据库升级到版本 %d 失败: %w", i+1, err)
		}
		if i+1 == 8 {
			if err := verifyHabitHealthBackfill(tx); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("INSERT INTO task_migrations(version,applied_at) VALUES(?,unixepoch())", i+1); err != nil {
			return err
		}
	}
	// 旧入口依赖创建触发器，任务进度查询则显式指定 task_by_parent 索引。
	var complete bool
	if err := tx.QueryRow(`SELECT
		(SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN
		 ('task_folders','task_lists','task_sections','task_tags','task_tag_links','task_meta','task_requests',
		  'task_batches','task_cascades','task_undo'))=10
		AND (SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN
		 ('task_series','task_occurrences','task_alerts'))=3
		AND (SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN
		 ('focus_settings','focus_sessions','focus_segments','habit_meta','habit_goals','habit_entries','habit_pauses','habit_notices'))=8
		AND (SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN
		 ('habit_events','health_metrics','health_details','habit_health_links'))=4
		AND (SELECT count(*) FROM sqlite_schema WHERE type='index' AND name IN
		 ('habit_events_day','habit_events_special','health_details_time','health_zero_date','habit_health_metric'))=5
		AND EXISTS(SELECT 1 FROM pragma_index_list('habit_events') WHERE name='habit_events_legacy' AND [unique]=1 AND partial=1)
		AND EXISTS(SELECT 1 FROM pragma_index_list('habit_health_links') WHERE name='habit_health_open' AND [unique]=1 AND partial=1)
		AND (SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN
		 ('habit_achievements','habit_pending_reads'))=2
		AND EXISTS(SELECT 1 FROM pragma_index_list('habit_achievements') WHERE name='habit_achievements_global' AND [unique]=1 AND partial=1)
		AND EXISTS(SELECT 1 FROM pragma_index_list('habit_achievements') WHERE name='habit_achievements_visible')
		AND EXISTS(SELECT 1 FROM prefs WHERE key='tasks.awards.snapshot')
		AND EXISTS(SELECT 1 FROM sqlite_schema WHERE type='view' AND name='habit_special_days')
		AND (SELECT count(*) FROM sqlite_schema WHERE type='trigger' AND tbl_name='habit_health_links'
		 AND name IN ('habit_health_insert','habit_health_update'))=2
		AND (SELECT count(*) FROM pragma_table_info('habit_meta') WHERE name IN
		 ('category','pinned','step','end_date','deleted_at'))=5
		AND (SELECT count(*) FROM pragma_table_info('habit_goals') WHERE name IN
		 ('direction','record_type','limit_value'))=3
		AND (SELECT count(*) FROM pragma_table_info('health_metrics') WHERE name IN
		 ('code','name','unit','aggregation','trend','sort_order','hidden','minimum','maximum','version'))=10
		AND (SELECT count(*) FROM health_metrics WHERE code IN
		 ('water','weight','sport','distance','kcal','med','height','bodyFat','waist','bloodPressure','heartRate','glucose','steps','sleep'))=14
		AND EXISTS(SELECT 1 FROM pragma_table_info('task_requests') WHERE name='health_effects')
		AND EXISTS(SELECT 1 FROM pragma_table_info('habit_pauses') WHERE name='reason')
		AND (SELECT count(*) FROM pragma_table_info('habit_events') WHERE name IN
		 ('id','record_id','date','action','amount','note','note_set','occurred_at','timezone','updated','version','revoked_at'))=12
		AND (SELECT count(*) FROM pragma_table_info('health_details') WHERE name IN
		 ('record_id','metric','measured_at','timezone','end_at','secondary','version','notice_read_version','deleted_at'))=9
		AND (SELECT count(*) FROM pragma_table_info('habit_health_links') WHERE name IN
		 ('record_id','valid_from','valid_until','metric','mode'))=5
		AND (SELECT count(*) FROM pragma_table_info('habit_achievements') WHERE name IN
		 ('id','record_id','code','rule_version','name','condition','earned_date','precision','created_at','active','read_at'))=11
		AND (SELECT count(*) FROM pragma_table_info('habit_pending_reads') WHERE name IN ('date','record_id','read_at'))=3
		AND EXISTS(SELECT 1 FROM sqlite_schema WHERE type='index' AND name='focus_single_active' AND tbl_name='focus_sessions')
		AND EXISTS(SELECT 1 FROM focus_settings WHERE id=1)
		AND (SELECT count(*) FROM sqlite_schema WHERE type='trigger' AND name IN ('habit_created','habit_edited','habit_unlinked'))=3
		AND (SELECT count(*) FROM sqlite_schema WHERE type='trigger' AND name IN
		 ('task_alerts_lifecycle','task_alerts_schedule','task_alerts_zone'))=3
		AND (SELECT count(*) FROM sqlite_schema WHERE type='index' AND tbl_name='task_alerts'
		 AND name IN ('task_alerts_due','task_alerts_dirty','task_alerts_unread','task_alerts_by_record'))=4
		AND EXISTS(SELECT 1 FROM sqlite_schema WHERE type='index' AND name='task_series_head' AND tbl_name='task_series')
		AND EXISTS(SELECT 1 FROM sqlite_schema WHERE type='trigger' AND name='task_series_cleanup' AND tbl_name='task_occurrences')
		AND EXISTS(SELECT 1 FROM prefs WHERE key='tasks.instance' AND length(value)=32)
		AND EXISTS(SELECT 1 FROM sqlite_schema WHERE type='index' AND name='task_by_parent' AND tbl_name='task_meta')
		AND EXISTS(SELECT 1 FROM pragma_table_info('task_time_blocks') WHERE name='record_id' AND pk=1)
		AND (SELECT count(*) FROM pragma_table_info('task_time_blocks')
		 WHERE name IN ('start_at','end_at','tzid','updated_at') AND [notnull]=1)=4
		AND EXISTS(SELECT 1 FROM pragma_foreign_key_list('task_time_blocks')
		 WHERE [table]='task_meta' AND [from]='record_id' AND [to]='record_id' AND on_delete='CASCADE')
		AND EXISTS(SELECT 1 FROM pragma_index_list('task_time_blocks') WHERE name='task_blocks_time')
		AND EXISTS(SELECT 1 FROM sqlite_schema WHERE type='trigger' AND name='task_created' AND tbl_name='records')
		AND EXISTS(SELECT 1 FROM sqlite_schema WHERE type='trigger' AND name='task_keep_inbox' AND tbl_name='task_lists')
		AND EXISTS(SELECT 1 FROM task_lists WHERE id=1 AND system_key='inbox')`).Scan(&complete); err != nil {
		return fmt.Errorf("检查任务数据库结构失败: %w", err)
	}
	if !complete {
		return fmt.Errorf("任务数据库结构不完整，请检查备份与迁移记录")
	}
	return taskschema.Check(tx, len(scripts))
}

// MoodMetricSQL 由服务端初始化。旧版允许用户使用 mood 等任意合法编码。
const MoodMetricSQL = "(SELECT value FROM prefs WHERE key='health.moodMetric')"

func initMoodMetric(tx *sql.Tx) error {
	var valid bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM health_metrics
		WHERE code=p.value AND unit='分' AND aggregation='measurement')
		FROM prefs p WHERE p.key='health.moodMetric'`).Scan(&valid)
	if err == nil && !valid {
		return fmt.Errorf("心情指标映射无效，请检查数据库备份")
	}
	if err != sql.ErrNoRows {
		return err
	}
	// 同名自定义指标即使单位恰好一致，也不能改变其历史含义和输入范围。
	code := "mood"
	for suffix := 1; ; suffix++ {
		err = tx.QueryRow(`INSERT INTO health_metrics(code,name,unit,aggregation)
			VALUES(?,'心情','分','measurement') ON CONFLICT(code) DO NOTHING RETURNING code`, code).Scan(&code)
		if err != sql.ErrNoRows {
			break
		}
		code = fmt.Sprintf("mood_%d", suffix)
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO prefs(key,value) VALUES('health.moodMetric',?)", code)
	return err
}

func initRecordMetadata(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(recordNotes); err != nil {
		return err
	}
	if _, err := tx.Exec(recordCountdowns); err != nil {
		return err
	}
	if err := migrateTasks(tx); err != nil {
		return err
	}
	if err := agentschema.Init(tx); err != nil {
		return err
	}
	if err := notificationschema.Init(tx); err != nil {
		return err
	}
	if err := linkschema.Init(tx); err != nil {
		return err
	}
	if err := initMoodMetric(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Open 创建或复用库。PRAGMA 作用于当前连接，查询结束后须先关闭游标再执行其他 SQL。
func Open(path string) (*sql.DB, error) {
	// 连接池即使只有一个槽位，也可能因坏连接被替换。每个新连接都需启用外键和忙等待。
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	db, err := sql.Open("sqlite", path+sep+"_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=cache_size(-2048)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(schema); err == nil {
		_, err = db.Exec(`INSERT OR IGNORE INTO prefs VALUES ('feed',?),('pair',?),('goal','2000')`, rand.Text()+rand.Text(), rand.Text())
	}
	if err == nil {
		err = initRecordMetadata(db)
	}
	if err == nil {
		err = finance.Init(db)
	}
	if err == nil {
		err = initKnowledge(db)
	}
	if err == nil {
		err = initCalendar(db)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Pref 对缺失值返回空字符串，鉴权时必须拒绝空令牌。
func Pref(db *sql.DB, key string) string {
	var s string
	if db.QueryRow("SELECT value FROM prefs WHERE key=?", key).Scan(&s) != nil {
		return ""
	}
	return s
}

// Queryer 允许目录的多个查询共享同一读事务。
type Queryer interface {
	Query(string, ...any) (*sql.Rows, error)
}

// Query 在返回前释放游标。成功且无记录时返回空切片，JSON 客户端始终收到数组。
// scan 只做当前行的字段映射，不可在其中执行其他查询或网络请求。
func Query[T any](db Queryer, query string, scan func(*sql.Rows, *T) error, args ...any) ([]T, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var item T
		if err := scan(rows, &item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// 只在 v8 首次回填时对账。后续改撤事件后，日投影与旧汇总允许不同。
func verifyHabitHealthBackfill(tx *sql.Tx) error {
	var ok bool
	err := tx.QueryRow(`SELECT
 (SELECT count(*) FROM habit_events)=(SELECT count(*) FROM habit_entries)
 AND NOT EXISTS (SELECT 1 FROM habit_entries a WHERE NOT EXISTS
    (SELECT 1 FROM habit_events e WHERE e.record_id=a.record_id AND e.date=a.date AND e.action='legacy_daily'
     AND e.amount=a.amount AND e.note=a.note AND e.updated IS a.updated AND e.occurred_at IS NULL
     AND e.timezone='' AND e.revoked_at IS NULL AND e.note_set=1 AND e.version=1))
 AND (SELECT count(*) FROM health_details)=(SELECT count(*) FROM records WHERE kind IN ('water','weight','sport','med'))
 AND NOT EXISTS (SELECT 1 FROM health_details d LEFT JOIN records r ON r.id=d.record_id
    WHERE r.id IS NULL OR r.kind!=d.metric OR r.kind NOT IN ('water','weight','sport','med')
    OR d.measured_at IS NOT NULL OR d.timezone!='' OR d.deleted_at IS NOT NULL
    OR d.end_at IS NOT NULL OR d.secondary IS NOT NULL OR d.version!=1 OR d.notice_read_version!=0)
 AND NOT EXISTS (SELECT 1 FROM habit_health_links)`).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("习惯或健康历史回填校验失败，已中止升级")
	}
	return nil
}
