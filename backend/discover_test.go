package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

const discoverPath = "/api/discover"
const discoverDay = "2028-02-28"

func searchFixture(t *testing.T, a *App) discoverInput {
	t.Helper()
	p := discoverInput{Instance: storage.Pref(a.db, "tasks.instance"), Q: "同名专项", Limit: 10, From: discoverDay, To: discoverDay, FinanceEnabled: true}
	if err := a.db.QueryRow("SELECT instance_id,user_id FROM kb_scope WHERE id=1").Scan(&p.KnowledgeInstance, &p.UserID); err != nil {
		t.Fatal(err)
	}
	return p
}

func searchCall(t *testing.T, h http.Handler, p discoverInput, code int, headers ...string) discoverPage {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	w := testutil.Request(t, h, discoverPath, string(raw), code, headers...)
	if code != 200 {
		return discoverPage{}
	}
	var page discoverPage
	if err = json.Unmarshal(w.Body.Bytes(), &page); err != nil || page.Items == nil || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("无效搜索响应 %v", err)
	}
	return page
}

func searchExec(t *testing.T, a *App, stmt string, args ...any) {
	t.Helper()
	if _, err := a.db.Exec(stmt, args...); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverRecords(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	p := searchFixture(t, a)
	p.Source = "note"
	const exact = `中文_%'"><&?`
	body := strings.Repeat("长", 600) + exact
	for _, kind := range []string{"task", "note", "count"} {
		testutil.Save(t, a.db, Record{Kind: kind, Title: p.Q, Body: body, Date: discoverDay})
	}
	for _, source := range []string{"task", "note", "countdown"} {
		p.Source, p.Q = source, exact
		got := searchCall(t, h, p, 200)
		if len(got.Items) != 1 || got.Items[0].Detail != nil || !strings.Contains(got.Items[0].Summary, exact) {
			t.Fatalf("%s 特殊字符未匹配", source)
		}
		found := got.Items[0]
		if found.SourceID == "" || found.Title != "同名专项" || found.Instance != p.Instance || found.Date != discoverDay || !found.Capabilities.Open {
			t.Fatal(source)
		}
		locate := discoverInput{Instance: p.Instance, Source: source, SourceID: found.SourceID}
		detail := searchCall(t, h, locate, 200)
		if source != "task" && detail.Items[0].Detail.(map[string]any)["body"] != body {
			t.Fatal("正文被截断")
		}
		switch source {
		case "task":
			searchExec(t, a, "UPDATE task_meta SET deleted_at=1 WHERE record_id=?", found.SourceID)
		case "countdown":
			searchExec(t, a, "UPDATE countdown_meta SET archived=1 WHERE record_id=?", found.SourceID)
		case "note":
			searchExec(t, a, "DELETE FROM records WHERE id=?", found.SourceID)
		}
		searchCall(t, h, locate, 404)
		if len(searchCall(t, h, p, 200).Items) != 0 {
			t.Fatal("删除或归档仍可见")
		}
	}
}

func TestDiscoverGuardAndBounds(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	p := searchFixture(t, a)
	p.Source = "task"
	remote := newApp(a.db, false).routes()
	searchCall(t, remote, p, 401)
	searchCall(t, remote, p, 200, "Authorization", "Bearer "+storage.Pref(a.db, "pair"))
	searchCall(t, h, p, 403, "Origin", "http://example.invalid")
	searchCall(t, h, p, 403, "X-Daybook", "")
	testutil.Request(t, h, discoverPath, "", 405)
	testutil.Request(t, h, discoverPath+"?q=bad", "{}", 400)
	for _, q := range []string{"", "   ", "x\x00", strings.Repeat("我", 201)} {
		p.Q = q
		searchCall(t, h, p, 400)
	}
	p.Q = strings.Repeat("查", 200)
	searchCall(t, h, p, 200)
	p.Offset = -1
	searchCall(t, h, p, 400)
	p.Offset, p.Limit = 0, 51
	searchCall(t, h, p, 400)
	p.Limit, p.To = 5, "2028-02-27"
	searchCall(t, h, p, 400)
	p.To, p.Instance = discoverDay, "stale"
	searchCall(t, h, p, 409)
	p.Instance, p.Source = storage.Pref(a.db, "tasks.instance"), "raw"
	searchCall(t, h, p, 400)
}

func TestDiscoverCalendarVisibility(t *testing.T) {
	a := testApp(t)
	local, _ := calendarClients(t, a)
	cal := local.request("calendars", nil, 200)["defaultCalendarId"].(string)
	input := calendarDay("discover-calendar-series", cal)
	input["rule"] = calendarJSON{"frequency": "weekly", "interval": 1, "count": 3}
	id := local.create("events/create", input)
	p := searchFixture(t, a)
	p.Source, p.Q, p.To = "event", "中文", "2028-05-01"
	h := a.routes()
	got := searchCall(t, h, p, 200)
	if len(got.Items) != 3 || got.Items[0].SourceID != id || got.Items[1].OccurrenceID == got.Items[0].OccurrenceID {
		t.Fatal(got)
	}
	e := got.Items[1]
	p.To, p.From, p.Q, p.SourceID, p.OccurrenceID, p.Date = "", "", "", id, e.OccurrenceID, e.Date
	if searchCall(t, h, p, 200).Items[0].Route != e.Route {
		t.Fatal("定位错误")
	}
	p.HiddenCalendarIDs = []string{cal}
	searchCall(t, h, p, 404)
	p.HiddenCalendarIDs = nil
	local.request("events/delete", calendarJSON{"id": id, "version": 1, "scope": "series", "requestId": "discovery-delete-series"}, 200)
	searchCall(t, h, p, 404)
	p = searchFixture(t, a)
	p.Source, p.To = "event", "2030-12-01"
	searchCall(t, h, p, 400)
}

func TestDiscoverCalendarWindowBoundary(t *testing.T) {
	a := testApp(t)
	local, _ := calendarClients(t, a)
	cal := local.request("calendars", nil, 200)["defaultCalendarId"].(string)
	id := local.create("events/create", calendarDay("discover-cross-window", cal))
	p := searchFixture(t, a)
	// 第二个 42 日窗口从闰日开始，跨日的同一原件落入前后两个窗口。
	p.Source, p.Q, p.From, p.To, p.Limit = "event", "中文", "2028-01-18", "2028-03-03", 1
	h := a.routes()
	first := searchCall(t, h, p, 200)
	if first.More || len(first.Items) != 1 || first.Items[0].SourceID != id || first.Items[0].Date != discoverDay {
		t.Fatal(first)
	}
	p.Offset = 1
	if page := searchCall(t, h, p, 200); len(page.Items) != 0 || page.More {
		t.Fatal(page)
	}
	p.Offset, p.From, p.To = 0, "2028-02-29", "2028-02-29"
	day := searchCall(t, h, p, 200)
	if len(day.Items) != 1 || day.Items[0].SourceID != id || day.Items[0].Date != p.From {
		t.Fatal(day)
	}
	p.Date, p.SourceID, p.OccurrenceID = p.From, id, day.Items[0].OccurrenceID
	p.Q, p.From, p.To = "", "", ""
	if item := searchCall(t, h, p, 200).Items[0]; item.Route != day.Items[0].Route {
		t.Fatal(item)
	}
}

func TestDiscoverFinancePrivacyAndChoices(t *testing.T) {
	a := testApp(t)
	local := a.routes()
	remote := newApp(a.db, false).routes()
	auth := []string{"Authorization", "Bearer " + storage.Pref(a.db, "pair")}
	p := searchFixture(t, a)
	p.Source = "finance"
	testutil.Save(t, a.db, Record{Kind: "expense", Title: p.Q, Date: discoverDay, Amount: 19.87})
	searchCall(t, remote, p, 403, auth...)
	p.FinanceEnabled = false
	searchCall(t, local, p, 403)
	p.FinanceEnabled = true
	first := searchCall(t, local, p, 200)
	if len(first.Items) != 1 || first.Items[0].Detail != nil || strings.Contains(first.Items[0].Summary, "19.87") {
		t.Fatal("账本列表不应显示金额")
	}
	p.SourceID, p.Q, p.From, p.To = first.Items[0].SourceID, "", "", ""
	item := searchCall(t, local, p, 200).Items[0]
	if item.Detail.(map[string]any)["amount"] != "19.87 元" {
		t.Fatal("原件金额错误")
	}
	searchExec(t, a, "UPDATE finance_books SET settings=json_set(settings,'$.privacy',json('true'))")
	searchCall(t, local, p, 403)
	searchExec(t, a, "UPDATE finance_books SET settings=json_set(settings,'$.privacy',json('false'))")
	searchExec(t, a, "UPDATE finance_transactions SET deleted=1")
	searchCall(t, local, p, 404)
	const choices = "/api/finance/choices"
	testutil.Request(t, remote, choices, "", 401)
	w := testutil.Request(t, remote, choices, "", 200, auth...)
	var x struct {
		Accounts, Categories []map[string]any
		Today, Clock         string
	}
	if json.Unmarshal(w.Body.Bytes(), &x) != nil || len(x.Accounts) != 4 || len(x.Categories) == 0 || len(x.Today) != 10 || len(x.Clock) != 5 {
		t.Fatal("快捷记账选项异常")
	}
	for _, account := range x.Accounts {
		if len(account) != 2 || account["name"] == "历史未分配" || account["id"] == nil {
			t.Fatal("账户返回字段越界")
		}
	}
	for _, category := range x.Categories {
		if len(category) != 5 || category["enabled"] != true || category["name"] == nil || category["id"] == nil {
			t.Fatal("分类返回字段越界")
		}
	}
	searchExec(t, a, "ALTER TABLE finance_migrations RENAME TO discover_pre_migration")
	searchCall(t, local, p, 503)
}

func TestDiscoverKnowledgeScope(t *testing.T) {
	a := testApp(t)
	p := searchFixture(t, a)
	h := a.routes()
	when, _ := time.ParseInLocation(time.DateOnly, discoverDay, time.Local)
	ms := when.UnixMilli()
	searchExec(t, a, "INSERT INTO kb_books(id,name,description,icon,color,sort_order,revision,tree_revision,created_at,updated_at) VALUES('bk','测试','','','',1,1,1,1,1)")
	searchExec(t, a, "INSERT INTO kb_nodes(id,book_id,kind,title,sort_order,revision,created_at,updated_at) VALUES('doc','bk','document','内容',1,1,1,?)", ms)
	searchExec(t, a, "INSERT INTO kb_documents(node_id,body) VALUES('doc',?)", p.Q)
	searchExec(t, a, "INSERT INTO kb_notes(id,request_id,body,created_at,updated_at) VALUES('an','req',?,?,?)", p.Q, ms, ms)
	hdr := []string{"X-KB-Instance", p.KnowledgeInstance}
	for _, source := range []string{"document", "annotation"} {
		p.Source = source
		searchCall(t, h, p, 409)
		searchCall(t, h, p, 409, "X-KB-Instance", "stale")
		bad := p
		bad.UserID = "foreign"
		searchCall(t, h, bad, 409, hdr...)
		bad.UserID = ""
		searchCall(t, h, bad, 403, hdr...)
		page := searchCall(t, h, p, 200, hdr...)
		if len(page.Items) != 1 || page.Items[0].KnowledgeInstance != p.KnowledgeInstance || page.Items[0].UserID != p.UserID || page.Items[0].Date != discoverDay {
			t.Fatalf("知识库范围有误 %s %+v", source, page)
		}
		locate := p
		locate.Q, locate.SourceID, locate.From, locate.To = "", page.Items[0].SourceID, "", ""
		checked := searchCall(t, h, locate, 200, hdr...)
		if len(checked.Items) != 1 || checked.Items[0].SourceID != locate.SourceID || checked.Items[0].Summary != "" {
			t.Fatal("知识库原件重核应返回定位信息，无需再传正文摘要")
		}
		if source == "document" {
			searchExec(t, a, "UPDATE kb_books SET deleted_at=1")
		} else {
			searchExec(t, a, "UPDATE kb_notes SET deleted_at=1")
		}
		searchCall(t, h, locate, 404, hdr...)
	}
}

func TestDiscoverCancelled(t *testing.T) {
	a := testApp(t)
	p := searchFixture(t, a)
	p.Source = "task"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := a.discoverPage(ctx, p); err == nil {
		t.Fatal("取消未生效")
	}
	if _, err := a.discoverPage(context.Background(), p); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverLongBodyHighlight(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	p := searchFixture(t, a)
	p.Q = strings.Repeat("长词🌿A", 50)
	body := strings.Repeat("前", 200) + p.Q + strings.Repeat("后", 200)
	for _, k := range []string{"task", "note", "count"} {
		testutil.Save(t, a.db, Record{Kind: k, Title: "只在正文匹配", Body: body, Date: discoverDay})
	}
	d, _ := time.ParseInLocation(time.DateOnly, discoverDay, time.Local)
	ms := d.UnixMilli()
	searchExec(t, a, "INSERT INTO kb_books(id,name,description,icon,color,sort_order,revision,tree_revision,created_at,updated_at) VALUES('bk','测试','','','',1,1,1,1,1)")
	searchExec(t, a, "INSERT INTO kb_nodes(id,book_id,kind,title,sort_order,revision,created_at,updated_at) VALUES('doc','bk','document','内容',1,1,1,?)", ms)
	searchExec(t, a, "INSERT INTO kb_documents(node_id,body) VALUES('doc',?)", body)
	searchExec(t, a, "INSERT INTO kb_notes(id,request_id,body,created_at,updated_at) VALUES('an','req',?,?,?)", body, ms, ms)
	for _, source := range []string{"task", "note", "countdown", "document", "annotation"} {
		p.Source = source
		page := searchCall(t, h, p, 200, "X-KB-Instance", p.KnowledgeInstance)
		if len(page.Items) != 1 || !strings.Contains(page.Items[0].Summary, p.Q) || page.Items[0].Summary == body {
			t.Errorf("%s 的摘要应完整包含命中词且不返回整篇长文", source)
		}
	}
}

func TestDiscoverOvernightSummary(t *testing.T) {
	a := testApp(t)
	local, _ := calendarClients(t, a)
	searchExec(t, a, "UPDATE calendar_preferences SET timezone='Asia/Shanghai' WHERE id=1")
	cal := local.request("calendars", nil, 200)["defaultCalendarId"].(string)
	local.create("events/create", calendarDay("discover-two-days", cal))
	local.create("events/create", calendarJSON{"requestId": "discover-night", "calendarId": cal, "title": "中文夜间评审",
		"allDay": false, "timezone": "Asia/Shanghai", "startDate": discoverDay, "startTime": "23:00",
		"endDate": "2028-02-29", "endTime": "01:00"})
	p := searchFixture(t, a)
	p.Source, p.Q, p.From, p.To = "event", "中文", "2028-02-29", "2028-02-29"
	got := searchCall(t, a.routes(), p, 200)
	if len(got.Items) != 2 {
		t.Fatal("应命中同一闰日内的全天和定时日程")
	}
	for _, item := range got.Items {
		if item.Date != p.From || !strings.Contains(item.Summary, discoverDay) || !strings.Contains(item.Summary, p.From) || strings.Contains(item.Summary, "2028-03-01") {
			t.Errorf("跨日原件应保留定位日并说明实际日期，得到 %q", item.Summary)
		}
	}
	if !strings.Contains(got.Items[1].Summary, "23:00") || !strings.Contains(got.Items[1].Summary, "01:00") {
		t.Error("跨日定时日程应保留起止时间")
	}
}
