package backend

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestCalendarYearDensity(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	local.create("events/create", calendarDay("leap", "1"))
	series := calendarDay("new-year", "1")
	series["startDate"], series["endDate"] = "2027-12-31", "2028-01-02"
	series["rule"] = calendarJSON{"frequency": "daily", "count": 2}
	local.create("events/create", series)
	local.create("events/create", calendarJSON{"requestId": "midnight", "calendarId": "1", "title": "午夜截止",
		"startDate": "2028-02-28", "startTime": "15:30", "endDate": "2028-02-29", "endTime": "16:00", "timezone": "UTC"})
	const path = "density?year=2028&zone=Asia%2FShanghai"
	got := paired.request(path, nil, 200)
	checkCalendarFields(t, got, calendarJSON{"instance": local.instance, "zone": "Asia/Shanghai", "zoneName": "Asia/Shanghai", "complete": true})
	want := calendarJSON{"2028-01-01": 2.0, "2028-01-02": 1.0, "2028-02-28": 2.0, "2028-02-29": 2.0}
	if !maps.Equal(got["days"].(calendarJSON), want) || got["items"] != nil || len(got) != 7 {
		t.Fatal(got)
	}
	for _, suffix := range []string{"&calendarIds=", "&sources=", "&calendarIds=2"} {
		if got := local.request(path+suffix, nil, 200); len(got["days"].(calendarJSON)) != 0 {
			t.Fatal(got)
		}
	}
	for _, bad := range []string{"", "?year=1899", "?year=9999", "?year=02028", "?year=2028&year=2028", "?year=2028&from=2028-01-01", "?year=2028&sources=task,task", "?year=2028&zone=invalid", "?year=2028&sources=unknown"} {
		local.request("density"+bad, nil, 400)
	}
	local.request("density?year=9998", nil, 200)
	local.request(path+"&instance=stale", nil, 409)
	testutil.Request(t, paired.handler, "/api/calendar/"+path, "", 401)
}

func TestCalendarDensitySkippedDay(t *testing.T) {
	a := testApp(t)
	local, _ := calendarClients(t, a)
	// 阿皮亚从 12/29 跳至 12/31，纯日期仍可标注 12/30，定时事件不占不存在的自然日。
	local.create("events/create", calendarJSON{"requestId": "cross", "calendarId": "1", "title": "跨线",
		"startDate": "2011-12-29", "startTime": "23:30", "endDate": "2011-12-31", "endTime": "00:30", "timezone": "Pacific/Apia"})
	local.create("events/create", calendarJSON{"requestId": "civil", "calendarId": "1", "title": "纯日期",
		"startDate": "2011-12-30", "endDate": "2011-12-31", "allDay": true})
	days := local.request("density?year=2011&zone=Pacific%2FApia", nil, 200)["days"].(calendarJSON)
	if !maps.Equal(days, calendarJSON{"2011-12-29": 1.0, "2011-12-30": 1.0, "2011-12-31": 1.0}) {
		t.Fatal(days)
	}
}

func TestCalendarWorkspaceProjections(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	_, err := a.db.Exec(`INSERT INTO records(id,kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated) VALUES
 (1,'task','待办','2024-02-29','15:30','任务内容','',0,0,0,0,0,1),
 (2,'task','已归档','2024-02-29','','','',0,0,0,0,0,1),
 (3,'task','开始','2024-02-29','','','',0,0,0,1,0,1),
 (4,'habit','习惯','2024-02-28','','','',0,0,0,0,0,1),
 (5,'habit','停用','2024-02-29','','','',0,0,0,0,0,1),
 (6,'note','备忘录','2024-02-29','','私密正文','',0,0,0,0,0,1),
 (7,'count','纪念日','2024-01-31','07:00','倒数日正文','',0,0,0,0,1,1),
 (8,'count','归档','2024-02-29','','','',0,0,0,0,0,1),
 (9,'med','健康隐私','2024-02-29','08:00','健康正文','',0,0,0,1,0,1),
 (10,'water','已删除','2024-02-29','','','',300,0,0,0,0,1);
 UPDATE task_meta SET archived_at=1 WHERE record_id=2;
 UPDATE task_meta SET start_date=due_date,due_date='' WHERE record_id=3;
 UPDATE habit_meta SET archived_at=1 WHERE record_id=5;
 INSERT INTO habit_entries(record_id,date,amount) VALUES(4,'2024-02-29',1000);
 INSERT INTO habit_pauses(record_id,since,until_day) VALUES(4,'2024-02-28','2024-02-29');
 UPDATE countdown_meta SET repeat_type='monthly',reminder_days=1 WHERE record_id=7;
 UPDATE countdown_meta SET archived=1 WHERE record_id=8;
 INSERT INTO health_details(record_id,metric,deleted_at) VALUES(9,'med',NULL),(10,'water',1);
 INSERT INTO finance_transactions(kind,day,clock,amount,fee,interest,account,stats,budget,info,source,request)
 VALUES('expense','2024-02-29','16:00',987654,0,0,1,1,1,'{"title":"交易隐私"}','test','test');`)
	if err != nil {
		t.Fatal(err)
	}
	changes := func() int {
		var n int
		if err := a.db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := changes()
	const q = "range?from=2024-02-28&until=2024-03-01&zone=UTC"
	const selected = "&sources=event,task,count,note,habit,health,finance&calendarIds="
	calendarRows(t, local.request(q, nil, 200), "items", 0)
	rows := paired.request(q+selected, nil, 200)
	checkCalendarFields(t, rows, calendarJSON{"zoneName": "UTC", "complete": true})
	got := map[string]calendarJSON{}
	for _, r := range calendarRows(t, rows, "items", 7) {
		checkCalendarFields(t, r, calendarJSON{"startDate": "2024-02-29", "allDay": true})
		if r["endDate"] != nil || r["end"] != nil || r["start"] != nil {
			t.Fatal(r)
		}
		got[r["key"].(string)] = r
	}
	checkCalendarFields(t, got["task:1:deadline"], calendarJSON{"title": "待办", "clock": "15:30", "status": "pending"})
	checkCalendarFields(t, got["task:3:target"], calendarJSON{"title": "开始", "status": "done"})
	checkCalendarFields(t, got["habit:4:2024-02-29"], calendarJSON{"title": "习惯", "status": "done"})
	checkCalendarFields(t, got["note:6:business"], calendarJSON{"title": "备忘录"})
	checkCalendarFields(t, got["count:7:2024-02-29"], calendarJSON{"title": "纪念日", "recurring": true})
	checkCalendarFields(t, got["health:9:business"], calendarJSON{"title": "用药", "status": "done"})
	checkCalendarFields(t, got["finance:1:business"], calendarJSON{"title": "支出"})
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"正文", "隐私", "987654", "任务内容", "07:00", "\"amount\""} {
		if strings.Contains(string(raw), secret) {
			t.Fatal(secret, string(raw))
		}
	}
	density := local.request("density?year=2024"+selected, nil, 200)
	days := density["days"].(calendarJSON)
	if days["2024-02-28"] != nil || days["2024-02-29"] != 7.0 || days["2024-03-31"] != 2.0 {
		t.Fatal(days)
	}
	const day = "day?date=2024-02-29"
	calendarRows(t, local.request(day, nil, 200), "rows", 0)
	calendarRows(t, local.request(day+"&sources=count,finance,event", nil, 200), "rows", 0)
	notes := paired.request(day+"&sources=note&instance="+local.instance, nil, 200)
	checkCalendarFields(t, notes, calendarJSON{"instance": local.instance})
	checkCalendarFields(t, calendarRows(t, notes, "rows", 1)[0], calendarJSON{"kind": "note", "body": "私密正文"})
	checkCalendarFields(t, calendarRows(t, local.request(day+"&sources=habit", nil, 200), "rows", 1)[0], calendarJSON{"id": 4.0, "done": true, "habitVersion": 1.0})
	checkCalendarFields(t, calendarRows(t, local.request(day+"&sources=health", nil, 200), "rows", 1)[0], calendarJSON{"id": 9.0, "body": "健康正文"})
	checkCalendarFields(t, calendarRows(t, local.request(day+"&sources=task", nil, 200), "rows", 2)[0], calendarJSON{"id": 1.0, "taskVersion": 1.0})
	paired.request(day+"&instance=stale", nil, 409)
	paired.request(day+"&sources=knowledge", nil, 400)
	local.request("day?date=2025-02-29", nil, 400)
	testutil.Request(t, paired.handler, "/api/calendar/"+day+"&sources=health", "", 401)
	if after := changes(); after != before {
		t.Fatal("读取导致写入", before, after)
	}
}

func TestCalendarFinanceNotReady(t *testing.T) {
	a := testApp(t)
	local, _ := calendarClients(t, a)
	if _, err := a.db.Exec("ALTER TABLE finance_migrations RENAME TO before_migration"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"range?from=2024-02-01&until=2024-02-02", "density?year=2024"} {
		checkCalendarFields(t, local.request(q, nil, 200), calendarJSON{"complete": true})
		reply := local.request(q+"&sources=finance,event", nil, 200)
		checkCalendarFields(t, reply, calendarJSON{"complete": false})
		checkCalendarFields(t, reply["layers"].(calendarJSON), calendarJSON{"finance": "unavailable", "event": "ok"})
	}
}
