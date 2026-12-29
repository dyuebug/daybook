package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"daybook/backend/internal/assistant"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

type aiFixture struct {
	*App
	calendarClient
	paired     calendarClient
	now        time.Time
	reply      atomic.Value
	calls      atomic.Int32
	modelToken string
}

func newAIFixture(t *testing.T) *aiFixture {
	t.Helper()
	a := testApp(t)
	c, r := calendarClients(t, a)
	f := &aiFixture{App: a, calendarClient: c, paired: r, now: time.Date(2027, 1, 4, 8, 0, 0, 0, time.UTC)}
	f.calendarAI.clock = func() time.Time { return f.now }
	if err := tasks.SetTimezone(a.db, "UTC"); err != nil {
		t.Fatal(err)
	}
	c.request("preferences", calendarJSON{"requestId": "setup", "version": 1, "timezone": "UTC", "workStart": "09:00", "workEnd": "18:00", "workWeek": 31, "defaultCalendarId": "1", "defaultMinutes": 45}, 200)
	c.request("ai/model?instance="+c.instance, nil, 400)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		data, err := io.ReadAll(r.Body)
		if err != nil || strings.Contains(string(data), "不能发送") || r.URL.Path != "/api/chat" {
			t.Error("模型请求越界")
		}
		json.NewEncoder(w).Encode(calendarJSON{"message": calendarJSON{"content": f.reply.Load()}, "done": true})
	}))
	t.Cleanup(server.Close)
	testutil.Request(t, c.handler, "/api/assistant", fmt.Sprintf(`{"action":"model-service","provider":"ollama","baseUrl":%q,"model":"calendar-test"}`, server.URL), 200)
	f.modelToken = c.request("ai/model?instance="+c.instance, nil, 200)["modelToken"].(string)
	return f
}
func (f *aiFixture) parse(text, raw string, status int) calendarJSON {
	f.t.Helper()
	f.reply.Store(raw)
	return f.request("ai/preview", calendarJSON{"text": text, "modelToken": f.modelToken}, status)
}
func (f *aiFixture) changes() int {
	var n int
	if err := f.db.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}
func confirmAI(p calendarJSON, ids ...string) calendarJSON {
	return calendarJSON{"token": p["token"], "confirmed": true, "selected": ids}
}
func (f *aiFixture) busy(key, day, start, end string) string {
	return f.create("events/create", calendarJSON{"requestId": key, "calendarId": "1", "title": "不能发送" + key, "busy": true, "startDate": day, "endDate": day, "startTime": start, "endTime": end, "timezone": "UTC"})
}
func TestCalendarAIGuardAndReplay(t *testing.T) {
	f := newAIFixture(t)
	f.paired.request("ai/model?instance="+f.instance, nil, 403)
	f.paired.request("ai/preview", calendarJSON{"text": "测试", "modelToken": f.modelToken}, 403)
	f.paired.request("ai/confirm", calendarJSON{}, 403)
	f.request("ai/preview", calendarJSON{"instance": "another", "modelToken": f.modelToken, "text": "测试"}, 409)
	f.request("ai/preview", calendarJSON{"modelToken": f.modelToken, "text": "测试", "execute": true}, 400)
	if f.calls.Load() != 0 {
		t.Fatal("越权调用")
	}
	n := f.changes()
	f.parse("模型出错", `{"kind":"event","title":"模型","calendarId":"2"}`, 422)
	p := f.parse("每周一例会", `{"kind":"event","title":"例会","frequency":"weekly","weekdays":[1],"count":3}`, 200)
	checkCalendarFields(t, p["intent"].(calendarJSON), calendarJSON{"date": "2027-01-04", "time": "09:00", "duration": 45.0})
	f.request("ai/confirm", calendarJSON{"token": p["token"], "selected": []string{"1"}}, 400)
	f.request("ai/confirm", confirmAI(p, "1", "1"), 400)
	f.request("ai/confirm", confirmAI(p, "2"), 400)
	f.request("ai/confirm", calendarJSON{"token": p["token"], "selected": []string{"1"}, "confirmed": true, "title": "绕过"}, 400)
	f.request("ai/preview", calendarJSON{"token": p["token"], "intent": calendarJSON{"kind": "task", "title": "换类型"}}, 400)
	intent := p["intent"].(calendarJSON)
	intent["time"] = "23:40"
	revised := f.request("ai/preview", calendarJSON{"token": p["token"], "intent": intent}, 200)
	f.request("ai/confirm", confirmAI(p, "1"), 409)
	if n != f.changes() || f.calls.Load() != 2 {
		t.Fatal("预览、无效确认或编辑产生副作用")
	}
	cmd := aiConfirmRequest{Instance: f.instance, Token: revised["token"].(string), Confirmed: true, Selected: []string{"1"}}
	var wg sync.WaitGroup
	var saved atomic.Int32
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := f.aiConfirm(context.Background(), cmd)
			if err != nil {
				t.Error(err)
				return
			}
			if !r.(map[string]any)["replayed"].(bool) {
				saved.Add(1)
			}
		}()
	}
	wg.Wait()
	if saved.Load() != 1 {
		t.Fatal(saved.Load())
	}
	f.request("ai/confirm", confirmAI(revised, "2"), 409)
	page := f.request("range?from=2027-01-04&until=2027-01-22&sources=event", nil, 200)
	rows := calendarRows(t, page, "items", 3)
	checkCalendarFields(t, rows[0], calendarJSON{"title": "例会", "start": "2027-01-04T23:40:00Z", "end": "2027-01-05T00:25:00Z"})
}
func TestCalendarAIRejectStale(t *testing.T) {
	f := newAIFixture(t)
	draft := func() calendarJSON {
		return f.parse("明天开会", `{"kind":"event","title":"开会","date":"2027-01-05","time":"11:30"}`, 200)
	}
	a := draft()
	f.busy("existing", "2027-01-05", "12:00", "13:00")
	f.request("ai/confirm", confirmAI(a, "1"), 409)
	b := draft()
	if len(calendarRows(t, b, "rows", 1)[0]["conflicts"].([]any)) != 1 {
		t.Fatal(b)
	}
	f.request("ai/confirm", confirmAI(b, "1"), 409)
	f.request("ai/confirm", calendarJSON{"instance": "other", "token": b["token"], "selected": []string{"1"}, "confirmed": true}, 409)
	f.now = f.now.Add(16 * time.Minute)
	f.request("ai/confirm", confirmAI(b, "1"), 409)
	f.request("ai/preview", calendarJSON{"text": "过期", "modelToken": f.modelToken}, 409)
	calendarRows(t, f.request("range?from=2027-01-04&until=2027-01-10&sources=event", nil, 200), "items", 1)
}
func TestCalendarAIQueries(t *testing.T) {
	f := newAIFixture(t)
	f.busy("A", "2027-01-04", "09:00", "10:00")
	f.busy("B", "2027-01-04", "09:30", "10:30")
	n := f.changes()
	for _, tc := range []struct{ intent, match string }{
		{`{"kind":"agenda","after":"10:00","duration":30}`, "不能发送B"},
		{`{"kind":"conflicts"}`, "09:30 – 10:00"},
		{`{"kind":"conflicts","after":"09:30","before":"09:40"}`, "不能发送A"},
		{`{"kind":"free","date":"2027-01-04","before":"11:30"}`, "10:30 – 11:30"},
		{`{"kind":"review"}`, "计划 120 分钟"},
		{`{"kind":"today"}`, "不能发送A"},
		{`{"kind":"tomorrow"}`, "没有符合条件"},
	} {
		p := f.parse("查询", tc.intent, 200)
		if !strings.Contains(fmt.Sprint(p["lines"]), tc.match) {
			t.Fatal(p)
		}
		calendarRows(t, p, "rows", 0)
		f.request("ai/confirm", confirmAI(p, "1"), 400)
	}
	f.parse("查询", `{"kind":"agenda","date":"2027-01-04","until":"2027-04-01"}`, 400)
	if n != f.changes() {
		t.Fatal("查询产生写入")
	}
}
func TestCalendarAISchedule(t *testing.T) {
	f := newAIFixture(t)
	f.busy("occupied", "2027-01-05", "09:00", "10:00")
	f.task("/habits", calendarJSON{"action": "create", "requestId": "habit", "habit": calendarJSON{"name": "不能发送习惯", "startDate": "2027-01-04", "goal": calendarJSON{"kind": "daily", "target": 1}, "reminders": []any{calendarJSON{"time": "10:00"}}}}, 200)
	p := f.parse("新增待办写报告", `{"kind":"task","title":"写报告","priority":"3","dueDate":"2027-01-05","time":"12:00","duration":40}`, 200)
	result := f.request("ai/confirm", confirmAI(p, "1"), 200)
	id := result["ids"].([]any)[0].(string)
	low := f.task("", calendarJSON{"title": "不能发送低优先级", "requestId": "low", "priority": 1, "dueDate": "2027-01-05", "dueTime": "12:00", "estimateMinutes": 30}, 200)
	f.task("", calendarJSON{"title": "不能发送过期", "requestId": "early", "dueDate": "2027-01-05", "dueTime": "09:50"}, 200)
	schedule := func() calendarJSON {
		return f.parse("安排", `{"kind":"schedule","date":"2027-01-05","after":"09:00","before":"12:00"}`, 200)
	}
	plan := schedule()
	rows := calendarRows(t, plan, "rows", 2)
	if rows[0]["title"] != "写报告" || !strings.Contains(rows[0]["detail"].(string), "10:10 – 10:50") || !strings.Contains(rows[1]["detail"].(string), "10:50 – 11:20") {
		t.Fatal(plan)
	}
	intent := plan["intent"].(calendarJSON)
	intent["habitMinutes"] = 20
	revised := f.request("ai/preview", calendarJSON{"token": plan["token"], "intent": intent}, 200)
	if !strings.Contains(calendarRows(t, revised, "rows", 2)[0]["detail"].(string), "10:20 – 11:00") {
		t.Fatal(revised)
	}
	plan = revised
	f.task("/"+fmt.Sprint(low["id"]), calendarJSON{"version": low["version"], "title": "变更", "requestId": "changed"}, 200)
	f.request("ai/confirm", confirmAI(plan, "1", "2"), 409)
	if f.task("/"+id, nil, 200)["timeBlock"] != nil {
		t.Fatal("批量失败时仍保存了第一条")
	}
	fresh := schedule()
	f.request("ai/confirm", confirmAI(fresh, "1"), 200)
	f.request("ai/confirm", confirmAI(fresh, "1", "2"), 409)
	saved := f.task("/"+id, nil, 200)
	checkCalendarFields(t, saved, calendarJSON{"dueDate": "2027-01-05", "dueTime": "12:00", "version": 2.0})
	if saved["timeBlock"] == nil || f.task("/"+fmt.Sprint(low["id"]), nil, 200)["timeBlock"] != nil {
		t.Fatal("选择未生效")
	}
	conflict := f.parse("阅读", `{"kind":"event","title":"阅读","time":"10:30","date":"2027-01-05"}`, 200)
	f.request("ai/confirm", confirmAI(conflict, "1"), 409)
}
func TestCalendarAIDST(t *testing.T) {
	f := newAIFixture(t)
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	b, err := readAIBinding(tx, f.instance, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	b.Zone = "America/New_York"
	event := assistant.CalendarIntent{Kind: "event", Title: "跳时", Date: "2027-03-14", Time: "02:30", Duration: 60}
	if _, err := buildAIPlan(context.Background(), tx, b, event, f.now); err == nil {
		t.Fatal("接受不存在的时刻")
	}
	event.Time = "01:30"
	p, err := buildAIPlan(context.Background(), tx, b, event, f.now)
	if err != nil || p.Rows[0].event.EndTime != "03:30" {
		t.Fatal(p, err)
	}
}

func TestCalendarAIPlanPreferences(t *testing.T) {
	f := newAIFixture(t)
	settings := f.task("/ai", calendarJSON{"action": "info"}, 200)["settings"].(calendarJSON)
	pref := settings["plan"].(calendarJSON)
	pref["blocked"] = []string{"09:00-10:00"}
	pref["focusLimit"] = 1
	pref["maxMinutes"] = 60
	pref["buffer"] = 15
	pref["defaultMinutes"] = 30
	settings = f.task("/ai", calendarJSON{"action": "settings", "settings": settings}, 200)["settings"].(calendarJSON)
	for n, priority := range []int{3, 3, 1, 1} {
		f.task("", calendarJSON{"requestId": fmt.Sprint("new", n), "title": fmt.Sprint("备课", n), "priority": priority}, 200)
	}
	f.task("", calendarJSON{"requestId": "other", "title": "其他", "priority": 3, "dueDate": "2027-01-04"}, 200)
	schedule := func() calendarJSON {
		return f.parse("今天安排备课", `{"kind":"today","preference":"备课","before":"13:00"}`, 200)
	}
	p := schedule()
	rows := calendarRows(t, p, "rows", 2)
	if rows[0]["title"] != "备课0" || rows[1]["title"] != "备课2" || !strings.Contains(rows[0]["detail"].(string), "10:00 – 10:30") || !strings.Contains(rows[1]["detail"].(string), "10:45 – 11:15") {
		t.Fatal(rows)
	}
	settings["plan"].(calendarJSON)["blocked"] = []string{"09:00-11:30"}
	f.task("/ai", calendarJSON{"action": "settings", "settings": settings}, 200)
	f.request("ai/confirm", confirmAI(p, "1", "2"), 409)
	p = schedule()
	calendarRows(t, p, "rows", 1)
	f.request("ai/confirm", confirmAI(p, "1"), 200)
	calendarRows(t, schedule(), "rows", 0)
}
func TestCalendarAIAllDayAndReview(t *testing.T) {
	f := newAIFixture(t)
	p := f.parse("明天全天年假", `{"kind":"event","date":"2027-01-05","allDay":true,"title":"年假"}`, 200)
	f.request("ai/confirm", confirmAI(p, "1"), 200)
	q := f.parse("明天的空闲", `{"kind":"free","date":"2027-01-05"}`, 200)
	if !strings.Contains(fmt.Sprint(q["lines"]), "没有符合条件") {
		t.Fatal(q)
	}
	q = f.parse("复盘上周", `{"kind":"review","date":"2027-01-04"}`, 200)
	checkCalendarFields(t, q["intent"].(calendarJSON), calendarJSON{"date": "2026-12-28", "until": "2027-01-03"})
}
