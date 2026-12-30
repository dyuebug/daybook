package storage

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 在独立子进程中模拟已提交但来不及 checkpoint 的退出。仅在测试新建的空目录内运行。
func backupWALFixture(t *testing.T, dir string) {
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := Open(filepath.Join(dir, "daybook.db"))
	if err != nil {
		t.Fatal(err)
	}
	taskSQL(t, db, `PRAGMA wal_autocheckpoint=0; PRAGMA wal_checkpoint(TRUNCATE);
        INSERT INTO assistant_plans VALUES('sample','local','conv',1,'{"text":"fixture-private-agent"}');
        INSERT INTO assistant_actions VALUES('local','sample-request','fingerprint','sample',1,'send','succeeded',100);
        INSERT INTO notification_marks VALUES('sample',0,0,123,1);
        INSERT INTO automation_rules VALUES('sample',1,0,'{}',123,'');
        INSERT INTO automation_runs VALUES(1,'sample',1,'2026-01-01','tasks',123,'unknown','fixture-private-message','','local',1,0);
        INSERT INTO link_items SELECT 'p1',value,'project','fixture-private-project','','','active','','',1,12,12,'{}'
          FROM prefs WHERE key='tasks.instance';
        INSERT INTO link_edges SELECT json_object('kind','project','instance',value,'id','p1'),
          json_object('kind','task','instance',value,'id','44'),12 FROM prefs WHERE key='tasks.instance';
        INSERT INTO link_history VALUES('p1',1,'create',12,0,1,'fixture-private-review');
        INSERT INTO link_receipts SELECT value,'local:create-project','fixture-private-fingerprint',
          json_object('kind','project','instance',value,'id','p1','version',1) FROM prefs WHERE key='tasks.instance';
        INSERT INTO records VALUES
        (42,'habit','测试习惯','2025-12-31','','','',0,0,0,0,0,12),
        (43,'water','饮水','2025-12-31','16:53','','',250,0,0,0,0,13),
        (44,'task','fixture-private-task','2026-01-01','09:00','','',0,0,0,0,0,14);
        INSERT INTO task_time_blocks VALUES(44,1767142800,1767146400,'Asia/Shanghai',15);
        INSERT INTO task_segments(record_id,start_at,end_at,tzid,updated_at) VALUES(44,1767146400,1767148200,'UTC',16);
        INSERT INTO habit_entries(record_id,date,amount) VALUES(42,'2025-12-31',1000);
        INSERT INTO habit_events(record_id,date,action,amount) VALUES(42,'2025-12-31','check',1000);
        INSERT INTO health_details(record_id,metric) VALUES(43,'water');
        INSERT INTO habit_achievements(record_id,code,rule_version,name,condition,earned_date,created_at,read_at)
           VALUES(42,'first',1,'首次打卡','第一次','2025-12-31',42,54);
        INSERT INTO habit_pending_reads VALUES(42,'2025-12-31',60);
        UPDATE prefs SET value='fixture-private-pair-value' WHERE key='pair';`+calendarFixture+`
        UPDATE calendar_events SET rule='{"frequency":"daily","interval":1}' WHERE id=1;
        INSERT INTO calendar_event_exceptions(event_id,original_key,action,override_fields,version)
        VALUES(1,'2024-03-03','cancel','{}',1);
        INSERT INTO calendar_occurrence_map VALUES(1,'2024-03-02',1,'2024-03-03');`+calendarFocusFixture+`
        INSERT INTO focus_event_links VALUES(63,1,'2024-02-29');`+calendarRelationFixture+calendarReminderFixture)
	// 特意不关闭连接，进程退出后保留 WAL。
}

func TestDaybookBackupCLI(t *testing.T) {
	if dir := os.Getenv("DAYBOOK_TEST_WAL_FIXTURE"); dir != "" {
		backupWALFixture(t, dir)
		return
	}
	root := t.TempDir()
	tool := filepath.Join(root, "daybook-backup.exe")
	build := exec.Command("go", "build", "-buildvcs=false", "-o", tool, "daybook/cmd/daybook-backup")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("编译失败 %v %s", err, out)
	}
	run := func(wantErr string, args ...string) {
		t.Helper()
		out, err := exec.Command(tool, args...).CombinedOutput()
		if (err != nil) != (wantErr != "") || !strings.Contains(string(out), wantErr) {
			t.Fatalf("%s: %v %s", args[0], err, out)
		}
		if bytes.Contains(out, []byte("fixture-private")) {
			t.Fatal("输出含有敏感信息")
		}
	}
	read := func(path string) []byte {
		t.Helper()
		buf, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return buf
	}
	write := func(path string, body []byte) {
		t.Helper()
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	src, bak, dst := filepath.Join(root, "source"), filepath.Join(root, "封存 # 1"), filepath.Join(root, "恢复 % 2")
	child := exec.Command(os.Args[0], "-test.run=^TestDaybookBackupCLI$")
	child.Dir = root
	child.Env = append(os.Environ(), "DAYBOOK_TEST_WAL_FIXTURE="+src)
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("构造临时 WAL 失败 %v %s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(src, "assets", "空目录"), 0700); err != nil {
		t.Fatal(err)
	}
	attachment := filepath.Join("assets", "附件.bin")
	write(filepath.Join(src, attachment), []byte("fixture-private-file"))
	before := map[string][]byte{}
	for _, name := range []string{"daybook.db", "daybook.db-wal", "daybook.db-shm", attachment} {
		before[name] = read(filepath.Join(src, name))
		if len(before[name]) == 0 {
			t.Fatalf("测试文件为空 %s", name)
		}
	}
	run("不能在源目录内", "create", "-data", src, "-backup", filepath.Join(src, "assets", "嵌套"))
	run("", "create", "-data", src, "-backup", bak)
	run("不允许覆盖", "create", "-data", src, "-backup", bak)
	run("", "verify", "-backup", bak)
	run("不允许覆盖", "restore", "-backup", bak, "-data", src)
	run("", "restore", "-backup", bak, "-data", dst)
	run("不允许覆盖", "restore", "-backup", bak, "-data", dst)
	for name, content := range before {
		for _, dir := range []string{src, filepath.Join(bak, "data"), dst} {
			if !bytes.Equal(read(filepath.Join(dir, name)), content) {
				t.Fatalf("%s 内容发生变化", name)
			}
		}
	}
	if fi, err := os.Stat(filepath.Join(dst, "assets", "空目录")); err != nil || !fi.IsDir() {
		t.Fatal("丢失空目录")
	}
	for i := 0; i < 2; i++ {
		db, err := Open(filepath.Join(dst, "daybook.db"))
		if err != nil {
			t.Fatal(err)
		}
		taskCount(t, db, "SELECT count(*) FROM assistant_actions a JOIN assistant_plans p ON p.id=a.plan WHERE a.request='sample-request' AND json_extract(p.payload,'$.text')='fixture-private-agent'", 1)
		taskCount(t, db, "SELECT count(*) FROM task_migrations", 11)
		taskCount(t, db, "SELECT count(*) FROM notification_marks WHERE id='sample' AND until_at=123", 1)
		taskCount(t, db, "SELECT count(*) FROM automation_runs r JOIN automation_rules a ON a.id=r.rule_id WHERE r.state='unknown' AND a.enabled=0", 1)
		taskCount(t, db, `SELECT count(*) FROM link_items i JOIN prefs p ON i.instance=p.value
		 JOIN link_receipts r ON r.instance=i.instance AND json_extract(r.result,'$.id')=i.id
		 JOIN link_edges e ON json_extract(e.source,'$.id')=i.id AND json_extract(e.target,'$.instance')=i.instance
		 JOIN link_history h ON h.item=i.id AND h.version=i.version
		 WHERE p.key='tasks.instance' AND i.title='fixture-private-project' AND json_extract(e.target,'$.id')='44'
		 AND r.fingerprint='fixture-private-fingerprint' AND h.memo='fixture-private-review'`, 1)
		if i == 0 {
			taskSQL(t, db, `INSERT INTO link_items SELECT 'post-restore',value,'inbox','重启后可写','','quick','active','','',1,13,13,'{}'
			 FROM prefs WHERE key='tasks.instance'`)
		}
		taskCount(t, db, "SELECT count(*) FROM link_items WHERE id='post-restore' AND title='重启后可写'", 1)
		taskCount(t, db, "SELECT count(*) FROM task_segments WHERE record_id=44 AND block_id=2 AND start_at=1767146400 AND end_at=1767148200", 1)
		taskCount(t, db, "SELECT count(*) FROM task_time_blocks WHERE record_id=44 AND start_at=1767142800 AND end_at=1767146400 AND tzid='Asia/Shanghai' AND updated_at=15", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_migrations", 5)
		checkCalendarReminderFixture(t, db)
		taskCount(t, db, "SELECT count(*) FROM calendar_event_relations WHERE event_id=1 AND original_key='2024-02-29' AND target_kind='knowledge' AND target_instance='fixture-private-instance' AND target_id='doc-1'", 1)
		taskCount(t, db, "SELECT count(*) FROM focus_event_links WHERE session_id=63 AND event_id=1 AND original_key='2024-02-29'", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_event_exceptions WHERE action='cancel' AND event_id=1", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_occurrence_map WHERE old_key='2024-03-02'", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_events WHERE uid='fixture-uid' AND title='fixture-private-event' AND end_date='2024-03-02'", 1)
		taskCount(t, db, "SELECT count(*) FROM calendar_requests WHERE request_id='fixture-command' AND result_id=1 AND result_version=1", 1)
		taskCount(t, db, "SELECT count(*) FROM habit_events WHERE record_id=42 AND amount=1000", 1)
		taskCount(t, db, "SELECT count(*) FROM records r JOIN health_details d ON d.record_id=r.id WHERE d.metric='water' AND r.amount=250", 1)
		taskCount(t, db, "SELECT count(*) FROM habit_achievements WHERE record_id=42 AND read_at=54", 1)
		taskCount(t, db, "SELECT count(*) FROM habit_pending_reads WHERE record_id=42 AND read_at=60", 1)
		taskCount(t, db, "SELECT count(*) FROM pragma_foreign_key_check", 0)
		taskCount(t, db, "SELECT count(*) FROM pragma_integrity_check WHERE integrity_check!='ok'", 0)
		if Pref(db, "pair") != "fixture-private-pair-value" {
			t.Fatal("配对信息丢失")
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}

	manifest := filepath.Join(bak, "manifest.json")
	original := read(manifest)
	if bytes.Contains(original, []byte("fixture-private")) {
		t.Fatal("明文信息进入清单")
	}
	// 在恢复目录分别修改事件和中枢回执，验证它们均计入业务摘要。
	digest := func(dir string) string {
		t.Helper()
		run("", "create", "-data", dst, "-backup", dir)
		var manifest struct {
			Database struct{ SummarySHA256 string }
		}
		if err := json.Unmarshal(read(filepath.Join(dir, "manifest.json")), &manifest); err != nil || manifest.Database.SummarySHA256 == "" {
			t.Fatalf("备份摘要缺失: %v", err)
		}
		return manifest.Database.SummarySHA256
	}
	prior := digest(filepath.Join(root, "日程变更前"))
	changed, err := sql.Open("sqlite", filepath.Join(dst, "daybook.db"))
	if err != nil {
		t.Fatal(err)
	}
	taskSQL(t, changed, "UPDATE calendar_events SET title='另一条标题' WHERE uid='fixture-uid'")
	if err := changed.Close(); err != nil {
		t.Fatal(err)
	}
	after := digest(filepath.Join(root, "日程变更后"))
	if after == prior {
		t.Fatal("日程标题未纳入业务摘要")
	}
	changed, err = sql.Open("sqlite", filepath.Join(dst, "daybook.db"))
	if err != nil {
		t.Fatal(err)
	}
	taskSQL(t, changed, "UPDATE assistant_actions SET state='unknown' WHERE request='sample-request'")
	if err = changed.Close(); err != nil {
		t.Fatal(err)
	}
	actionDigest := digest(filepath.Join(root, "回执变更后"))
	if actionDigest == after {
		t.Fatal("中枢回执未纳入业务摘要")
	}
	changed, err = sql.Open("sqlite", filepath.Join(dst, "daybook.db"))
	if err != nil {
		t.Fatal(err)
	}
	taskSQL(t, changed, `UPDATE assistant_plans SET payload='{"text":"fixture-private-agent-2"}' WHERE id='sample'`)
	if err = changed.Close(); err != nil {
		t.Fatal(err)
	}
	planDigest := digest(filepath.Join(root, "计划变更后"))
	if planDigest == actionDigest {
		t.Fatal("中枢计划未纳入业务摘要")
	}
	changed, err = sql.Open("sqlite", filepath.Join(dst, "daybook.db"))
	if err != nil {
		t.Fatal(err)
	}
	taskSQL(t, changed, "UPDATE task_time_blocks SET end_at=end_at+60 WHERE record_id=44")
	if err := changed.Close(); err != nil {
		t.Fatal(err)
	}
	blockDigest := digest(filepath.Join(root, "执行块变更后"))
	if blockDigest == planDigest {
		t.Fatal("执行块结束时间未纳入业务摘要")
	}
	changed, err = sql.Open("sqlite", filepath.Join(dst, "daybook.db"))
	if err != nil {
		t.Fatal(err)
	}
	taskSQL(t, changed, "UPDATE task_segments SET end_at=end_at+120 WHERE block_id=2")
	if err = changed.Close(); err != nil {
		t.Fatal(err)
	}
	segmentDigest := digest(filepath.Join(root, "仅第二段变更"))
	if segmentDigest == blockDigest {
		t.Fatal("第二段未纳入业务摘要")
	}
	changed, err = sql.Open("sqlite", filepath.Join(dst, "daybook.db"))
	if err != nil {
		t.Fatal(err)
	}
	taskSQL(t, changed, "UPDATE focus_event_links SET original_key='2024-03-01' WHERE session_id=63")
	if err = changed.Close(); err != nil {
		t.Fatal(err)
	}
	linkDigest := digest(filepath.Join(root, "专注关联变更后"))
	if linkDigest == segmentDigest {
		t.Fatal("专注关联原始键未纳入业务摘要")
	}
	changed, err = sql.Open("sqlite", filepath.Join(dst, "daybook.db"))
	if err != nil {
		t.Fatal(err)
	}
	taskSQL(t, changed, "UPDATE calendar_event_relations SET target_id='doc-2' WHERE event_id=1")
	if err = changed.Close(); err != nil {
		t.Fatal(err)
	}
	lastDigest := digest(filepath.Join(root, "内容关联变更后"))
	if lastDigest == linkDigest {
		t.Fatal("内容关联目标未纳入业务摘要")
	}
	for _, change := range []struct{ name, query string }{
		{"提醒规则", "UPDATE calendar_event_reminders SET active_from=456 WHERE id=17"},
		{"投递历史", "UPDATE calendar_deliveries SET attempts=2 WHERE rule_id=17"},
		{"项目内容", "UPDATE link_items SET title='变更项目' WHERE id='p1'"},
		{"关联对象", "UPDATE link_edges SET target=json_set(target,'$.id','45')"},
		{"复盘记录", "UPDATE link_history SET memo='新复盘' WHERE item='p1'"},
		{"关联回执", "UPDATE link_receipts SET fingerprint='changed' WHERE request='local:create-project'"},
	} {
		changed, err = sql.Open("sqlite", filepath.Join(dst, "daybook.db"))
		if err != nil {
			t.Fatal(err)
		}
		taskSQL(t, changed, change.query)
		if err = changed.Close(); err != nil {
			t.Fatal(err)
		}
		next := digest(filepath.Join(root, change.name+"变更后"))
		if next == lastDigest {
			t.Fatalf("%s未纳入业务摘要", change.name)
		}
		lastDigest = next
	}
	tampered := bytes.Replace(original, []byte("assets/附件.bin"), []byte("../escaped.bin"), 1)
	write(manifest, tampered)
	rejected := filepath.Join(root, "失败目录")
	run("校验不一致", "restore", "-backup", bak, "-data", rejected)
	write(manifest, original)
	write(filepath.Join(bak, "data", attachment), []byte("fixture-broken-file!"))
	run("校验不一致", "verify", "-backup", bak)
	run("校验不一致", "restore", "-backup", bak, "-data", rejected)
	for _, p := range []string{rejected, filepath.Join(root, "escaped.bin")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("不应发布失败的恢复或越界路径")
		}
	}
	invalid := t.TempDir()
	run("没有有效的 daybook.db", "create", "-data", invalid, "-backup", rejected)
	write(filepath.Join(invalid, "daybook.db"), []byte("invalid sqlite file"))
	run("完整性校验失败", "create", "-data", invalid, "-backup", rejected)
	for _, tc := range []struct{ sql, reason string }{
		{"UPDATE prefs SET value='2' WHERE key='agent.schema'", "智能中枢数据库结构"},
		{"UPDATE prefs SET value='2' WHERE key='notifications.schema'", "通知中心数据库结构"},
		{"UPDATE prefs SET value='2' WHERE key='links.schema'", "跨模块关联数据库结构"},
		{"DROP TABLE link_receipts", "跨模块关联数据库结构"},
		{"DROP INDEX link_reverse", "跨模块关联数据库结构"},
		{"DROP INDEX automation_history", "通知中心数据库结构"},
		{"DROP INDEX assistant_history", "智能中枢数据库结构"},
		{"DROP TABLE assistant_actions", "智能中枢数据库结构"},
		{"DELETE FROM task_migrations WHERE version=5", "迁移序列"},
		{"INSERT INTO task_migrations VALUES(12,1)", "迁移序列"},
		{"DELETE FROM task_migrations WHERE version>=10", "任务执行块结构"},
		{"DROP INDEX task_blocks_time", "任务执行块结构"},
		{"DROP INDEX task_segments_time", "任务执行块结构"},
		{"DELETE FROM task_migrations WHERE version=11", "任务执行块结构"},
		{"DROP TABLE task_time_blocks", "任务执行块结构"},
		{"INSERT INTO calendar_migrations VALUES(6,1)", "日历数据库版本"},
		{"DELETE FROM calendar_migrations WHERE version=5", "日历数据库版本"},
		{"DROP TRIGGER calendar_channel_delete", "日历数据库结构"},
		{"DROP TRIGGER calendar_channel_replace", "日历数据库结构"},
		{"DROP TABLE calendar_deliveries", "日历数据库结构"},
		{"DROP INDEX calendar_reminders_event", "日历数据库结构"},
		{"DROP INDEX calendar_delivery_queue", "日历数据库结构"},
		{"DELETE FROM calendar_migrations WHERE version=4", "日历数据库版本"},
		{"DROP TABLE calendar_event_relations", "日历数据库结构"},
		{"DROP INDEX calendar_relation_target", "日历数据库结构"},
		{"DELETE FROM calendar_migrations WHERE version=3", "日历数据库版本"},
		{"DROP INDEX focus_event_occurrence", "日历数据库结构"},
		{"DROP TABLE focus_event_links", "日历数据库结构"},
		{"DROP INDEX calendar_exception_dates", "日历数据库结构"},
		{"DROP TABLE calendar_migrations", "日历数据库版本"},
		{"DROP INDEX calendar_events_start", "日历数据库结构"},
		{"PRAGMA foreign_keys=off; INSERT INTO habit_entries(record_id,date,amount) VALUES(990,'2025-10-01',1)", "外键校验失败"},
	} {
		broken := t.TempDir()
		db, err := Open(filepath.Join(broken, "daybook.db"))
		if err != nil {
			t.Fatal(err)
		}
		taskSQL(t, db, tc.sql)
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
		run(tc.reason, "create", "-data", broken, "-backup", rejected)
	}
	for _, version := range []int{1, 2, 3, 4} {
		original, dest := t.TempDir(), t.TempDir()
		archive, restored := filepath.Join(dest, "archive"), filepath.Join(dest, "restored")
		old := oldCalendarDB(t, filepath.Join(original, "daybook.db"), version)
		if err := old.Close(); err != nil {
			t.Fatal(err)
		}
		run("", "create", "-data", original, "-backup", archive)
		run("", "verify", "-backup", archive)
		run("", "restore", "-backup", archive, "-data", restored)
		path := filepath.Join(restored, "daybook.db")
		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		taskCount(t, raw, "SELECT count(*) FROM calendar_migrations", version)
		focusLinks := 0
		if version >= 3 {
			focusLinks = 1
		}
		taskCount(t, raw, "SELECT count(*) FROM sqlite_schema WHERE name='focus_event_links'", focusLinks)
		relations := 0
		if version >= 4 {
			relations = 1
		}
		taskCount(t, raw, "SELECT count(*) FROM sqlite_schema WHERE name='calendar_event_relations'", relations)
		taskCount(t, raw, "SELECT count(*) FROM sqlite_schema WHERE name IN ('calendar_event_reminders','calendar_deliveries')", 0)
		if err = raw.Close(); err != nil {
			t.Fatal(err)
		}
		upgraded, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		taskCount(t, upgraded, "SELECT count(*) FROM calendar_migrations", 5)
		taskCount(t, upgraded, "SELECT count(*) FROM focus_sessions WHERE id=63", 1)
		taskCount(t, upgraded, "SELECT count(*) FROM calendar_events WHERE uid='fixture-uid'", 1)
		taskCount(t, upgraded, "SELECT count(*) FROM focus_event_links", focusLinks)
		taskCount(t, upgraded, "SELECT count(*) FROM calendar_event_relations", relations)
		taskCount(t, upgraded, "SELECT count(*) FROM calendar_event_reminders", 0)
		taskCount(t, upgraded, "SELECT count(*) FROM calendar_deliveries", 0)
		taskCount(t, upgraded, "SELECT count(*) FROM pragma_foreign_key_check", 0)
		if err = upgraded.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, version := range []int{7, 8, 9, 10} {
		old := t.TempDir()
		snapshot, restored := filepath.Join(old, "archive"), filepath.Join(old, "restored")
		original := t.TempDir()
		db, err := sql.Open("sqlite", filepath.Join(original, "daybook.db"))
		if err != nil {
			t.Fatal(err)
		}
		taskSQL(t, db, schema+recordNotes+recordCountdowns+recordTasks+taskRequests+taskBatches+taskRepeat+taskAlerts+taskFocus+taskHabits+`
			CREATE TABLE task_migrations(version INTEGER PRIMARY KEY,applied_at INTEGER NOT NULL);
			INSERT INTO task_migrations VALUES(1,1),(2,2),(3,3),(4,4),(5,5),(6,6),(7,7);
			INSERT INTO prefs VALUES('pair','fixture-private');
			INSERT INTO records VALUES(91,'habit','阅读','2024-02-29','','说明','',0,0,0,0,0,42);
			INSERT INTO habit_entries(record_id,date,amount,note) VALUES(91,'2024-02-29',1000,'原备注');
			INSERT INTO records VALUES(92,'task','原任务','2024-02-29','09:30','详情','',0,0,0,0,1,43);
			UPDATE task_meta SET version=4 WHERE record_id=92;
			UPDATE prefs SET value='Asia/Shanghai' WHERE key='tasks.timezone';
			CREATE TABLE expected_records AS SELECT * FROM records;`)
		instance := Pref(db, "tasks.instance")
		if version >= 8 {
			taskSQL(t, db, taskHabitHealth+"INSERT INTO task_migrations VALUES(8,8);")
		}
		if version >= 9 {
			taskSQL(t, db, taskHabitAchievements+"INSERT INTO task_migrations VALUES(9,9);")
			if version == 10 {
				taskSQL(t, db, taskTimeBlocks+`INSERT INTO task_migrations VALUES(10,10);
  UPDATE task_meta SET estimate_minutes=70 WHERE record_id=92;
  INSERT INTO task_time_blocks VALUES(92,1709164800,1709168400,'UTC',123);`)
			}
			// 旧任务服务允许没有时区偏好，此时按 Local 解释。
			taskSQL(t, db, "DELETE FROM prefs WHERE key='tasks.timezone'")
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
		run("", "create", "-data", original, "-backup", snapshot)
		run("", "restore", "-backup", snapshot, "-data", restored)
		db, err = sql.Open("sqlite", filepath.Join(restored, "daybook.db"))
		if err != nil {
			t.Fatal(err)
		}
		taskCount(t, db, "SELECT count(*) FROM task_migrations", version)
		taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name GLOB 'calendar*'", 0)
		taskCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name GLOB 'link_*'", 0)
		taskCount(t, db, "SELECT count(*) FROM habit_entries WHERE record_id=91 AND amount=1000 AND note='原备注'", 1)
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
		// 备份恢复不迁移。首次运行新程序才升级，随后重启仍保留实例和旧数据。
		for range 2 {
			db, err = Open(filepath.Join(restored, "daybook.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			taskCount(t, db, "SELECT count(*) FROM task_migrations", 11)
			taskCount(t, db, "SELECT count(*) FROM prefs WHERE key='links.schema' AND value='1'", 1)
			taskCount(t, db, "SELECT count(*) FROM link_items", 0)
			if version == 10 {
				taskCount(t, db, "SELECT count(*) FROM task_segments WHERE block_id=1 AND record_id=92 AND start_at=1709164800 AND end_at=1709168400 AND tzid='UTC' AND updated_at=123", 1)
				taskCount(t, db, "SELECT count(*) FROM task_activity WHERE action='baseline' AND record_id=92 AND estimate=70 AND version=4", 1)
			} else {
				taskCount(t, db, "SELECT count(*) FROM task_time_blocks", 0)
			}
			taskCount(t, db, "SELECT count(*) FROM calendar_migrations", 5)
			taskCount(t, db, "SELECT count(*) FROM calendars", 1)
			if version >= 9 {
				taskCount(t, db, "SELECT count(*) FROM prefs WHERE key='tasks.timezone'", 0)
				taskCount(t, db, "SELECT count(*) FROM calendar_preferences WHERE timezone='Local'", 1)
			} else {
				taskCount(t, db, "SELECT count(*) FROM calendar_preferences WHERE timezone='Asia/Shanghai'", 1)
			}
			taskCount(t, db, "SELECT count(*) FROM calendar_events", 0)
			taskCount(t, db, "SELECT count(*) FROM (SELECT * FROM expected_records EXCEPT SELECT * FROM records)", 0)
			taskCount(t, db, "SELECT count(*) FROM (SELECT * FROM records EXCEPT SELECT * FROM expected_records)", 0)
			taskCount(t, db, "SELECT count(*) FROM task_meta WHERE record_id=92 AND due_time='09:30' AND version=4", 1)
			taskCount(t, db, "SELECT count(*) FROM habit_entries WHERE record_id=91 AND amount=1000 AND note='原备注'", 1)
			taskCount(t, db, "SELECT count(*) FROM pragma_foreign_key_check", 0)
			if Pref(db, "tasks.instance") != instance || Pref(db, "pair") != "fixture-private" {
				t.Fatal("旧库实例或配对配置被覆盖")
			}
			if err = db.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}
