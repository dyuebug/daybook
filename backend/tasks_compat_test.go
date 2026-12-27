package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

func TestLegacyTaskTimezone(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Local
	time.Local = ny
	defer func() { time.Local = old }()
	// 纽约跳时的 02:30 在 UTC 仍是有效时刻。
	const input = `{"kind":"task","title":"任务时区","date":"2024-03-10","time":"02:30"}`
	if err := tasks.SetTimezone(a.db, "America/New_York"); err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, h, "/api/save", input, 400)
	if err := tasks.SetTimezone(a.db, "UTC"); err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, h, "/api/save", input, 200)
	body := testutil.Request(t, h, "/calendar/"+storage.Pref(a.db, "feed")+".ics", "", 200).Body.String()
	if !strings.Contains(body, "DTSTART:20240310T023000Z") {
		t.Fatalf("按电脑时区解释了任务时刻: %s", body)
	}
	if err := tasks.SetTimezone(a.db, "America/New_York"); err != nil {
		t.Fatal(err)
	}
	testutil.Save(t, a.db, Record{Kind: "task", Title: "后续有效事件", Date: "2024-03-11"})
	body = testutil.Request(t, h, "/calendar/"+storage.Pref(a.db, "feed")+".ics", "", 200).Body.String()
	if strings.Contains(body, "任务时区") || !strings.Contains(body, "后续有效事件") {
		t.Fatalf("不存在的时刻影响其他订阅事件: %s", body)
	}
	list := testutil.Request(t, h, "/api/list?kind=task&day=2024-03-10", "", 200).Body.String()
	if !strings.Contains(list, "任务时区") {
		t.Fatalf("切换时区后旧任务丢失: %s", list)
	}
	var rows []Record
	if err := json.Unmarshal([]byte(list), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("任务列表 %s: %v", list, err)
	}
	id := rows[0].ID
	if rows[0].Title != "任务时区" {
		t.Fatal(rows)
	}
	testutil.Request(t, h, "/api/check", fmt.Sprintf(`{"id":%d,"done":true}`, id), 200)
	title := "已完成的历史排期"
	after, err := tasks.Update(a.db, id, 2, tasks.Patch{Title: &title})
	if err != nil || after.Status != tasks.Done || after.DueTime != "02:30" || after.DueDate != "2024-03-10" {
		t.Fatalf("时区切换后无法编辑原任务: %+v %v", after, err)
	}
	enable := true
	if _, err := tasks.Update(a.db, id, after.Version, tasks.Patch{Remind: &enable}); err == nil {
		t.Fatal("不可为不存在的时刻新开提醒")
	}
}

func TestLegacyTaskEditConflict(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	call := func(input string) map[string]any {
		t.Helper()
		var out map[string]any
		if err := json.Unmarshal(testutil.Request(t, h, "/api/save", input, 200).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	row := call(`{"kind":"task","title":"初稿","tag":"工作"}`)
	if row["taskVersion"] != float64(1) {
		t.Fatalf("创建未返回版本: %v", row)
	}
	id := int64(row["id"].(float64))
	list := testutil.Request(t, h, "/api/list?kind=task&day=2026-01-01", "", 200).Body.String()
	if !strings.Contains(list, `"taskVersion":1`) {
		t.Fatal(list)
	}
	input := fmt.Sprintf(`{"kind":"task","id":%d,"title":"修订","taskVersion":1}`, id)
	row = call(input)
	if row["taskVersion"] != float64(2) || row["tag"] != "工作" {
		t.Fatalf("保存回显与实际记录不一致: %v", row)
	}
	testutil.Request(t, h, "/api/check", fmt.Sprintf(`{"id":%d,"done":true}`, id), 200)
	testutil.Request(t, h, "/api/save", strings.Replace(input, "修订", "过期", 1), 409)
	stale := fmt.Sprintf(`{"id":%d,"taskVersion":2}`, id)
	testutil.Request(t, h, "/api/check", stale, 409)
	testutil.Request(t, h, "/api/delete", stale, 409)
	testutil.Request(t, h, "/api/save", strings.Replace(input, `"taskVersion":1`, `"taskVersion":0`, 1), 400)
	got, err := tasks.Get(a.db, id)
	if err != nil || got.Status != tasks.Done || got.Title != "修订" || got.Version != 3 || len(got.TagIDs) != 1 {
		t.Fatalf("旧版本覆盖了新状态: %+v %v", got, err)
	}
	testutil.Request(t, h, "/api/check", fmt.Sprintf(`{"id":%d,"taskVersion":3,"done":false}`, id), 200)
	testutil.Request(t, h, "/api/delete", fmt.Sprintf(`{"id":%d,"taskVersion":4}`, id), 200)
	deleted, err := tasks.List(a.db, tasks.Filter{Scope: "trash"})
	if err != nil || len(deleted) != 1 || deleted[0].Version != 5 || deleted[0].Status != tasks.Todo {
		t.Fatalf("带版本的完成或删除未生效: %+v %v", deleted, err)
	}
}

func TestLegacyTaskCrossDayTimezone(t *testing.T) {
	old := time.Local
	time.Local = time.UTC
	defer func() { time.Local = old }()
	a := testApp(t)
	if err := tasks.SetTimezone(a.db, "America/Los_Angeles"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec("INSERT INTO channels VALUES ('wecom','{}')"); err != nil {
		t.Fatal(err)
	}
	testutil.Save(t, a.db, Record{Kind: "task", Title: "晚间任务", Date: "2026-03-01", Time: "16:05", Remind: true})
	testutil.Save(t, a.db, Record{Kind: "task", Title: "全天任务", Date: "2026-03-01"})
	testutil.Save(t, a.db, Record{Kind: "med", Title: "用药", Date: "2026-03-02", Time: "00:06", Remind: true})
	body := testutil.Request(t, a.routes(), "/calendar/"+storage.Pref(a.db, "feed")+".ics", "", 200).Body.String()
	if strings.Contains(body, "DTSTART:20260302T000600Z") {
		t.Fatal("订阅不应包含用药时刻")
	}
	for _, line := range []string{"DTSTART:20260302T000500Z", "DTSTART;VALUE=DATE:20260301"} {
		if !strings.Contains(body, line) {
			t.Fatalf("跨日订阅缺少 %s: %s", line, body)
		}
	}
	var sent []string
	send := func(_ context.Context, _ string, _ notify.Config, text string) error {
		sent = append(sent, text)
		return nil
	}
	now := time.Date(2026, 3, 2, 0, 5, 0, 0, time.UTC)
	for _, step := range []struct {
		delay time.Duration
		want  int
	}{
		{-8 * time.Hour, 0}, {-time.Minute, 0}, {2 * time.Minute, 1}, {3 * time.Minute, 1},
	} {
		if err := a.reminders.Dispatch(now.Add(step.delay), send); err != nil || len(sent) != step.want {
			t.Fatalf("跨日调度 %s: %v %v", step.delay, sent, err)
		}
	}
	all := strings.Join(sent, " ")
	if !strings.Contains(all, "16:05 待办") || strings.Contains(all, "用药") {
		t.Fatalf("跨日提醒类别或时间错误: %v", sent)
	}
}

func TestUndatedTaskCompatibility(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	w := testutil.Request(t, h, "/api/save", `{"kind":"task","title":"仅标题"}`, 200)
	var task Record
	if err := json.Unmarshal(w.Body.Bytes(), &task); err != nil || task.ID <= 0 || task.Date != "" {
		t.Fatalf("无日期待办创建失败: %+v %v", task, err)
	}
	testutil.Request(t, h, "/api/check", fmt.Sprintf(`{"id":%d,"done":true}`, task.ID), 200)
	for _, input := range []string{
		`{"kind":"task","title":"只有时刻","time":"10:00"}`,
		`{"kind":"task","title":"只有提醒","remind":true}`,
		`{"kind":"habit","title":"习惯"}`,
		`{"kind":"med","title":"用药"}`,
	} {
		testutil.Request(t, h, "/api/save", input, 400)
	}
	// 超过一批的无日期任务不得截断后续有效订阅事件。
	if _, err := a.db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<130)
	 INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
	 SELECT 'task','未排期','','','','',0,0,0,0,0,1 FROM seq`); err != nil {
		t.Fatal(err)
	}
	scheduled := testutil.Save(t, a.db, Record{Kind: "task", Title: "已安排", Date: "2026-03-01"})
	body := testutil.Request(t, h, "/calendar/"+storage.Pref(a.db, "feed")+".ics", "", 200).Body.String()
	if strings.Count(body, "BEGIN:VEVENT") != 1 || !strings.Contains(body, fmt.Sprintf("UID:task-%d@daybook.local", scheduled.ID)) {
		t.Fatalf("订阅漏项或包含无日期任务: %s", body)
	}
}

func TestLegacyTaskVisibility(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	task := testutil.Save(t, a.db, Record{Kind: "task", Title: "任务甲", Date: "2026-03-01", Tag: "重要"})
	testutil.Request(t, h, "/api/save", fmt.Sprintf(`{"kind":"task","id":%d,"title":"任务乙","date":"2026-03-01"}`, task.ID), 200)
	command := fmt.Sprintf(`{"action":"done","id":%d,"enabled":true}`, task.ID)
	testutil.Request(t, h, "/api/assistant", command, 200)
	var version int64
	if err := a.db.QueryRow(`SELECT version FROM task_meta m JOIN records r ON r.id=m.record_id
	 WHERE r.id=? AND r.done=1 AND r.tag='重要' AND m.priority=3 AND m.status='done' AND m.completed_at IS NOT NULL`, task.ID).Scan(&version); err != nil || version < 3 {
		t.Fatalf("旧编辑和助手完成未同步: version=%d err=%v", version, err)
	}
	remove := fmt.Sprintf(`{"id":%d}`, task.ID)
	testutil.Request(t, h, "/api/delete", remove, 200)
	testutil.Request(t, h, "/api/delete", remove, 200)
	testutil.Request(t, h, "/api/assistant", command, 400)
	testutil.Request(t, h, "/api/check", fmt.Sprintf(`{"id":%d,"date":"2026-03-01","done":false}`, task.ID), 400)
	var n int
	if err := a.db.QueryRow(`SELECT count(*) FROM task_meta m JOIN records r ON r.id=m.record_id
	 WHERE r.id=? AND r.done=1 AND r.title='任务乙' AND m.deleted_at IS NOT NULL`, task.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("旧删除未保留原记录: n=%d err=%v", n, err)
	}
	archived := testutil.Save(t, a.db, Record{Kind: "task", Title: "任务丙", Date: task.Date})
	if _, err := a.db.Exec("UPDATE task_meta SET archived_at=1 WHERE record_id=?", archived.ID); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/api/list?day=2026-03-01",
		"/api/list?day=2026-03-01&kind=task",
		"/api/list?day=2026-03-01&kind=all&q=任务",
		"/api/metrics?from=2026-03-01&to=2026-03-01",
	} {
		if got := strings.TrimSpace(testutil.Request(t, h, path, "", 200).Body.String()); got != "[]" {
			t.Fatalf("%s 意外显示隐藏任务: %s", path, got)
		}
	}
	feed := testutil.Request(t, h, "/calendar/"+storage.Pref(a.db, "feed")+".ics", "", 200).Body.String()
	if strings.Contains(feed, "BEGIN:VEVENT") {
		t.Fatal("订阅中仍有已删除或归档任务")
	}
}

func TestLegacyTaskReminderVisibility(t *testing.T) {
	a := testApp(t)
	if _, err := a.db.Exec("INSERT INTO channels VALUES ('wecom','{}')"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local)
	add := func(title, clock string) Record {
		return testutil.Save(t, a.db, Record{Kind: "task", Title: title, Date: "2026-03-01", Time: clock, Remind: true})
	}
	hidden := add("已归档", "11:58")
	if _, err := a.db.Exec("UPDATE task_meta SET archived_at=1 WHERE record_id=?", hidden.ID); err != nil {
		t.Fatal(err)
	}
	add("正常任务", "11:59")
	later := add("发送前移入回收站", "12:00")
	calls := 0
	send := func(_ context.Context, _ string, _ notify.Config, text string) error {
		calls++
		if !strings.Contains(text, "正常任务") {
			t.Fatalf("发送了不可见任务: %s", text)
		}
		testutil.Request(t, a.routes(), "/api/delete", fmt.Sprintf(`{"id":%d}`, later.ID), 200)
		return nil
	}
	for range 2 {
		if err := a.reminders.Dispatch(now, send); err != nil {
			t.Fatal(err)
		}
	}
	var queued int
	if err := a.db.QueryRow("SELECT count(*) FROM deliveries WHERE record=?", hidden.ID).Scan(&queued); err != nil || queued != 0 || calls != 1 {
		t.Fatalf("错误提醒: archived=%d calls=%d err=%v", queued, calls, err)
	}
}
