package storage

import (
	"bytes"
	"database/sql"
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
        INSERT INTO records VALUES
        (42,'habit','测试习惯','2025-12-31','','','',0,0,0,0,0,12),
        (43,'water','饮水','2025-12-31','16:53','','',250,0,0,0,0,13);
        INSERT INTO habit_entries(record_id,date,amount) VALUES(42,'2025-12-31',1000);
        INSERT INTO habit_events(record_id,date,action,amount) VALUES(42,'2025-12-31','check',1000);
        INSERT INTO health_details(record_id,metric) VALUES(43,'water');
        INSERT INTO habit_achievements(record_id,code,rule_version,name,condition,earned_date,created_at,read_at)
           VALUES(42,'first',1,'首次打卡','第一次','2025-12-31',42,54);
        INSERT INTO habit_pending_reads VALUES(42,'2025-12-31',60);
        UPDATE prefs SET value='fixture-private-pair-value' WHERE key='pair';`)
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
		taskCount(t, db, "SELECT count(*) FROM task_migrations", 9)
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
		{"DELETE FROM task_migrations WHERE version=5", "迁移序列"},
		{"INSERT INTO task_migrations VALUES(10,1)", "迁移序列"},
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
	for _, version := range []int{7, 8} {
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
			INSERT INTO habit_entries(record_id,date,amount,note) VALUES(91,'2024-02-29',1000,'原备注');`)
		if version == 8 {
			taskSQL(t, db, taskHabitHealth+"INSERT INTO task_migrations VALUES(8,8);")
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
		taskCount(t, db, "SELECT count(*) FROM habit_entries WHERE record_id=91 AND amount=1000 AND note='原备注'", 1)
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
