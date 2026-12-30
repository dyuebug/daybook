package backend

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func noticeSQL(t *testing.T, a *App, q string, args ...any) {
	t.Helper()
	if _, err := a.db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

func getNotifications(t *testing.T, a *App, body string) []notification {
	t.Helper()
	w := testutil.Request(t, a.routes(), "/api/notifications", body, 200)
	var data struct {
		Instance string
		Items    []notification
	}
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || data.Instance != storage.Pref(a.db, "tasks.instance") || data.Items == nil || strings.Contains(w.Body.String(), "PRIVATE") {
		t.Fatalf("invalid notice response %v", err)
	}
	return data.Items
}

func noticeMutation(a *App, n notification, action string, minutes int) string {
	return fmt.Sprintf(`{"instance":%q,"id":%q,"revision":%d,"action":%q,"minutes":%d}`, storage.Pref(a.db, "tasks.instance"), n.ID, n.Revision, action, minutes)
}

func TestNotificationsRetryFailure(t *testing.T) {
	a := testApp(t)
	noticeSQL(t, a, `INSERT INTO automation_runs(rule_id,version,cycle,template,at,state,message,error,channel,attempts,next_at)
 VALUES('test',1,'day','habit',1,'failed','','PRIVATE','wechat',1,61)`)
	first := getNotifications(t, a, "")[0]
	marked := getNotifications(t, a, noticeMutation(a, first, "read", 0))[0]
	noticeSQL(t, a, "UPDATE automation_runs SET at=181,attempts=3,next_at=0")
	items := getNotifications(t, a, "")
	if len(items) != 1 || items[0].Read || !items[0].Pending || items[0].RetryAt != 0 {
		t.Fatalf("首次失败标记遮蔽了最终失败 %+v", items)
	}
	testutil.Request(t, a.routes(), "/api/notifications", noticeMutation(a, marked, "delete", 0), 409)
}

func TestNotificationsUnavailableOriginals(t *testing.T) {
	a := testApp(t)
	habit := testutil.Save(t, a.db, Record{Kind: "habit", Title: "旧习惯", Date: "2026-12-01"})
	count := testutil.Save(t, a.db, Record{Kind: "count", Title: "倒数", Date: "2026-12-01"})
	noticeSQL(t, a, `INSERT INTO deliveries(record,date,time,channel,state)
 VALUES(?,'2026-12-01','10:00','qq','sent'),(?,'2026-12-01','10:00','qq','sent')`, habit.ID, count.ID)
	noticeSQL(t, a, "UPDATE habit_meta SET deleted_at=1 WHERE record_id=?", habit.ID)
	noticeSQL(t, a, "UPDATE countdown_meta SET archived=1 WHERE record_id=?", count.ID)
	items := getNotifications(t, a, "")
	if len(items) != 1 || items[0].Module != "countdown" || !items[0].Archived || items[0].CountdownID != 0 || items[0].Route != "" {
		t.Fatalf("已删除习惯或已归档倒数日仍可定位 %+v", items)
	}
	noticeSQL(t, a, "UPDATE habit_meta SET deleted_at=NULL WHERE record_id=?", habit.ID)
	noticeSQL(t, a, "UPDATE countdown_meta SET archived=0 WHERE record_id=?", count.ID)
	if items = getNotifications(t, a, ""); len(items) != 2 || items[0].CountdownID != count.ID || items[1].HabitID != habit.ID {
		t.Fatalf("历史投递受损 %+v", items)
	}
}

func TestNotificationsAllDayException(t *testing.T) {
	a := testApp(t)
	noticeSQL(t, a, `INSERT INTO calendar_events(uid,calendar_id,title,busy,all_day,start_date,end_date,start_time,end_time,tzid,
 start_offset,end_offset,start_at,end_at,created_at,updated_at,rule)
 VALUES('one',1,'会议',1,0,'2026-12-01','2026-12-01','09:00','10:00','UTC',0,0,
 unixepoch('2026-12-01 09:00'),unixepoch('2026-12-01 10:00'),1,1,'{"frequency":"daily"}');
 INSERT INTO calendar_event_exceptions(event_id,original_key,action,override_fields,actual_start_date,actual_end_date,version)
 VALUES(1,'2026-12-03','override','{"title":"全天会议","allDay":true}','2026-12-04','2026-12-05',1);
 INSERT INTO calendar_event_reminders(event_id,offset_value,offset_unit,local_clock,channel,enabled,active_from)
 VALUES(1,1,'day','13:00','qq',1,1);
 INSERT INTO calendar_deliveries(event_id,original_key,rule_id,channel,fire_at,event_version,state)
 VALUES(1,'2026-12-03',1,'qq',1,1,'sent')`)
	n := getNotifications(t, a, "")[0]
	if n.Date != "2026-12-04" || !strings.HasPrefix(n.Route, "calendar/day/2026-12-04/event/") || !strings.HasSuffix(n.Route, "/1/2026-12-03") {
		t.Fatalf("单次改全天错误回到系列首日 %+v", n)
	}
}

func TestNotificationsHabitReadConflict(t *testing.T) {
	a := testApp(t)
	habit := testutil.Save(t, a.db, Record{Kind: "habit", Title: "阅读", Date: "2026-12-01"})
	noticeSQL(t, a, `INSERT INTO habit_notices(record_id,date,time,fire_at,state) VALUES(?,'2026-12-01','09:00',100,'unread')`, habit.ID)
	before := getNotifications(t, a, "")[0]
	noticeSQL(t, a, "UPDATE habit_notices SET state='read'")
	testutil.Request(t, a.routes(), "/api/notifications", noticeMutation(a, before, "delete", 0), 409)
	read := getNotifications(t, a, "")[0]
	unread := getNotifications(t, a, noticeMutation(a, read, "unread", 0))[0]
	saved := getNotifications(t, a, "")[0]
	if !read.Read || unread.Read || saved.Read || read.Revision >= unread.Revision || unread.Revision != saved.Revision {
		t.Fatalf("习惯标记版本不一致 %+v %+v %+v", read, unread, saved)
	}
	noticeSQL(t, a, "UPDATE habit_notices SET state='read'")
	noticeSQL(t, a, "UPDATE habit_meta SET archived_at=1")
	archived := getNotifications(t, a, "")[0]
	updated := getNotifications(t, a, noticeMutation(a, archived, "unread", 0))[0]
	again := getNotifications(t, a, "")[0]
	if !archived.Archived || again.Read || again.Revision != updated.Revision {
		t.Fatalf("归档习惯仅修改中心标记时回读版本不一致 %+v %+v", updated, again)
	}
}

func TestNotificationsLargeInbox(t *testing.T) {
	a := testApp(t)
	task := testutil.Save(t, a.db, Record{Kind: "task", Title: "汇报", Date: "2026-12-01"})
	noticeSQL(t, a, `WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<1000)
 INSERT INTO deliveries(record,date,time,channel,state)
 SELECT ?,date('2023-01-01','+'||n||' days'),'10:00','qq','sent' FROM seq`, task.ID)
	start := time.Now()
	items := getNotifications(t, a, "")
	elapsed := time.Since(start)
	if len(items) != 1000 || items[0].At <= items[999].At {
		t.Fatalf("聚合遗漏或顺序错误，得到 %d 条", len(items))
	}
	start = time.Now()
	read := getNotifications(t, a, noticeMutation(a, notification{}, "readAll", 0))
	t.Logf("临时库 1000 条投递，聚合并解码 %v，全部已读并解码 %v", elapsed, time.Since(start))
	if len(read) != 1000 || !read[0].Read || !read[999].Read {
		t.Fatal("全部已读未覆盖首尾记录")
	}
	var marked, sent int
	if err := a.db.QueryRow("SELECT (SELECT count(*) FROM notification_marks WHERE is_read=1), (SELECT count(*) FROM deliveries WHERE state='sent')").Scan(&marked, &sent); err != nil || marked != 1000 || sent != 1000 {
		t.Fatal("投递原表或标记数不一致", marked, sent, err)
	}
}

func TestNotificationsAccessAndStation(t *testing.T) {
	a := testApp(t)
	if items := getNotifications(t, a, ""); len(items) != 0 {
		t.Fatal(items)
	}
	noticeSQL(t, a, "INSERT OR REPLACE INTO prefs(key,value) VALUES('pair','mock-test')")
	testutil.Request(t, newApp(a.db, false).routes(), "/api/notifications", "", 403, "Authorization", "Bearer mock-test")
	testutil.Request(t, a.routes(), "/api/notifications", `{"action":"readAll","instance":"other"}`, 409)
	testutil.Request(t, a.routes(), "/api/notifications", `{"action":"snooze","minutes":1441,"revision":1,"id":"bad"}`, 400)
	task := testutil.Save(t, a.db, Record{Kind: "task", Title: "取件", Date: "2026-12-01", Body: "PRIVATE"})
	habit := testutil.Save(t, a.db, Record{Kind: "habit", Title: "阅读", Date: "2026-12-01"})
	noticeSQL(t, a, `INSERT INTO task_alerts(record_id,kind,minutes,fire_at,state,sent_at) VALUES(?,'fixed',0,101,'sent',102)`, task.ID)
	noticeSQL(t, a, `INSERT INTO habit_notices(record_id,date,time,fire_at,state) VALUES(?,'2026-12-01','09:00',100,'unread')`, habit.ID)
	items := getNotifications(t, a, "")
	if len(items) != 2 || items[0].TaskVersion < 1 || items[0].Read || items[0].At != 102 || items[1].HabitID != habit.ID {
		t.Fatal(items)
	}
	stale := noticeMutation(a, items[0], "read", 0)
	items = getNotifications(t, a, stale)
	if !items[0].Read || items[0].AlertRevision != 2 {
		t.Fatal(items)
	}
	testutil.Request(t, a.routes(), "/api/notifications", stale, 409)
	items = getNotifications(t, a, noticeMutation(a, items[0], "unread", 0))
	if items[0].Read {
		t.Fatal(items)
	}
	items = getNotifications(t, a, noticeMutation(a, items[0], "snooze", 15))
	if items[0].Until < time.Now().Unix()+890 {
		t.Fatal(items)
	}
	all := noticeMutation(a, notification{}, "readAll", 0)
	getNotifications(t, a, all)
	var ok bool
	if err := a.db.QueryRow(`SELECT a.state='sent' AND a.fire_at=101 AND a.is_read=1 AND h.state='read' FROM task_alerts a,habit_notices h`).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	noticeSQL(t, a, "UPDATE notification_marks SET until_at=1 WHERE id=?", items[0].ID)
	items = getNotifications(t, a, "")
	if items[0].Read || !items[1].Read {
		t.Fatal(items)
	}
	items = getNotifications(t, a, noticeMutation(a, items[0], "delete", 0))
	if len(items) != 1 || len(getNotifications(t, a, "")) != 1 {
		t.Fatal(items)
	}
	noticeSQL(t, a, "UPDATE task_alerts SET sent_at=103,is_read=0,revision=revision+1")
	if items = getNotifications(t, a, ""); len(items) != 2 || items[0].Read {
		t.Fatal(items)
	}
	noticeSQL(t, a, "CREATE TRIGGER fail_notice BEFORE INSERT ON notification_marks BEGIN SELECT RAISE(ABORT,'PRIVATE'); END")
	testutil.Request(t, a.routes(), "/api/notifications", all, 503)
	if getNotifications(t, a, "")[0].Read {
		t.Fatal("本地通知回滚失败")
	}
}

func TestNotificationsProjectionReadOnly(t *testing.T) {
	a := testApp(t)
	task := testutil.Save(t, a.db, Record{Kind: "task", Title: "会议", Date: "2026-12-01"})
	noticeSQL(t, a, `INSERT INTO deliveries(record,date,time,channel,state,attempts,next) VALUES(?,'2026-12-01','10:00','qq','queued',1,876)`, task.ID)
	noticeSQL(t, a, `INSERT INTO calendar_events(uid,calendar_id,title,busy,all_day,start_date,end_date,created_at,updated_at,rule)
 VALUES('one',1,'会议',1,1,'2026-12-01','2026-12-02',1,1,'{"frequency":"daily"}');
 INSERT INTO calendar_event_exceptions(event_id,original_key,action,override_fields,actual_start_date,actual_end_date,version)
 VALUES(1,'2026-12-03','override','{"title":"改期会议"}','2026-12-04','2026-12-05',1);
 INSERT INTO calendar_event_reminders(event_id,offset_value,offset_unit,local_clock,channel,enabled,active_from)
 VALUES(1,1,'day','13:00','qq',1,1);
 INSERT INTO automation_runs(rule_id,version,cycle,template,at,state,message,error,channel,attempts,next_at)
 VALUES('test',1,'day','habit',1,'failed','','PRIVATE','wechat',1,0),
 ('test',1,'day2','habit',2,'skipped','PRIVATE','','wechat',0,0),
 ('test',1,'day3','monthly',3,'sent','PRIVATE','','local',1,0)`)
	states := []string{"queued", "sending", "sent", "failed", "expired", "cancelled", "unknown"}
	for i, s := range states {
		noticeSQL(t, a, `INSERT INTO calendar_deliveries(event_id,original_key,rule_id,channel,fire_at,event_version,state,attempts,lease_id)
 VALUES(1,'2026-12-03',1,'qq',?,1,?,2,'PRIVATE')`, i+1, s)
	}
	a.jobs.Backup.Finish(time.Now(), errors.New("PRIVATE"))
	a.jobs.Records.Finish(time.Now(), errors.New("PRIVATE"))
	items := getNotifications(t, a, "")
	if len(items) != 12 {
		t.Fatal(items)
	}
	var unknown notification
	found := map[string]bool{}
	for _, n := range items {
		if n.Module != "calendar" {
			continue
		}
		if n.Title != "改期会议" || !strings.HasPrefix(n.Route, "calendar/day/2026-12-04/event/") || !strings.HasSuffix(n.Route, "/1/2026-12-03") {
			t.Fatal(n)
		}
		found[n.State] = true
		if n.State == "unknown" {
			unknown = n
		}
	}
	if len(found) != 7 || !found["pending"] || !unknown.Pending {
		t.Fatal(found)
	}
	for _, n := range items {
		if n.Module != "calendar" || n.State != "pending" && n.State != "cancelled" {
			continue
		}
		if !n.Read {
			t.Fatal("排队及已取消记录不应默认占用未读数")
		}
		getNotifications(t, a, noticeMutation(a, n, "unread", 0))
		marked := false
		for _, current := range getNotifications(t, a, "") {
			if current.ID == n.ID && !current.Read && current.State == n.State {
				marked = true
				getNotifications(t, a, noticeMutation(a, current, "snooze", 15))
			}
		}
		if !marked {
			t.Fatal("未读标记丢失", n.State)
		}
		noticeSQL(t, a, "UPDATE notification_marks SET until_at=1 WHERE id=?", n.ID)
		restored := false
		for _, current := range getNotifications(t, a, "") {
			if current.ID == n.ID {
				restored = current.Until == 0 && !current.Read && current.State == n.State
			}
		}
		if !restored {
			t.Fatal("站内延后到期应恢复未读，原渠道状态不变", n.State)
		}
	}
	getNotifications(t, a, noticeMutation(a, unknown, "snooze", 1))
	getNotifications(t, a, noticeMutation(a, notification{}, "readAll", 0))
	var ok bool
	if err := a.db.QueryRow(`SELECT (SELECT count(*) FROM calendar_deliveries WHERE attempts=2 AND lease_id='PRIVATE')=7
 AND (SELECT count(*) FROM calendar_deliveries WHERE state='unknown')=1
 AND (SELECT count(*) FROM deliveries WHERE state='queued' AND attempts=1 AND next=876)=1
 AND (SELECT count(*) FROM automation_runs)=3`).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
	noticeSQL(t, a, "UPDATE deliveries SET state='failed'")
	for _, n := range getNotifications(t, a, "") {
		if n.Module == "task" && n.State == "failed" && !n.Read {
			return
		}
	}
	t.Fatal("排队时已读掩盖了后续投递失败")
}

func TestNotificationsFinanceAndNote(t *testing.T) {
	a := testApp(t)
	note := testutil.Save(t, a.db, Record{Kind: "note", Title: "PRIVATE", Body: "PRIVATE", Date: "2026-12-01"})
	noticeSQL(t, a, "INSERT INTO deliveries(record,date,time,channel,state) VALUES(?,'2026-12-01','10:00','qq','sent')", note.ID)
	noticeSQL(t, a, "ALTER TABLE finance_migrations RENAME TO before_migration")
	items := getNotifications(t, a, "")
	if len(items) != 1 || items[0].Module != "note" || items[0].NoteID != note.ID || finance.Ready(a.db) {
		t.Fatal("备忘录定位或未迁移账本只读检查失败")
	}
	noticeSQL(t, a, "ALTER TABLE before_migration RENAME TO finance_migrations")
	noticeSQL(t, a, "UPDATE finance_books SET settings=json_set(settings,'$.reminders',json('true'),'$.privacy',json('true'))")
	items = getNotifications(t, a, "")
	if len(items) != 2 {
		t.Fatal(items)
	}
	for _, item := range items {
		if item.Module == "finance" && item.Route == "ledger" && item.At > 0 && item.Detail == "请在账本中核对" {
			return
		}
	}
	t.Fatal("隐私模式不应返回财务明细")
}
