package backend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func testApp(t testing.TB) *App {
	t.Helper()
	return newApp(testutil.Open(t), true)
}

func TestRecordLifecycle(t *testing.T) {
	a := testApp(t)
	w := testutil.Request(t, a.routes(), "/api/save", `{"kind":"task","date":"2024-02-29","title":"  读书  ","body":"Book"}`, 200)
	var rec Record
	if err := json.Unmarshal(w.Body.Bytes(), &rec); err != nil || rec.ID <= 0 || rec.Title != "读书" {
		t.Fatalf("create: %+v %v", rec, err)
	}
	rec.Title = "阅读"
	update, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, a.routes(), "/api/save", string(update), 200)
	testutil.Request(t, a.routes(), "/api/check", fmt.Sprintf(`{"id":%d,"date":"2024-02-29","done":true}`, rec.ID), 200)
	w = testutil.Request(t, a.routes(), "/api/list?day=2024-03-01&kind=all&q=book", "", 200)
	var got []Record
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got) != 1 || got[0].Title != "阅读" || !got[0].Done {
		t.Fatalf("list: %+v %v", got, err)
	}
	testutil.Request(t, a.routes(), "/api/delete", fmt.Sprintf(`{"id":%d}`, rec.ID), 200)
	if list, err := records.List(a.db, Filter{Day: rec.Date}); err != nil || len(list) != 0 {
		t.Fatalf("delete: %+v %v", list, err)
	}
	testutil.Request(t, a.routes(), "/api/save", string(update), 400)
}

func TestInvalidRequests(t *testing.T) {
	a := testApp(t)
	testutil.Request(t, a.routes(), "/api/save", `{"kind":"note","date":"2024-03-01","title":"记","extra":true}`, 400)
	testutil.Request(t, a.routes(), "/api/list?day=2024-03-01&offset=-1", "", 400)
	testutil.Request(t, a.routes(), "/api/metrics?from=2024-03-01&to=2024-02-29", "", 400)
	testutil.Request(t, a.routes(), "/api/metrics?from=2024-01-01&to=2025-01-02", "", 400)
}

func TestAccessAndCalendar(t *testing.T) {
	a := testApp(t)
	remote := newApp(a.db, false)
	testutil.Request(t, a.routes(), "/api/info", "", 403, "X-Daybook", "")
	testutil.Request(t, a.routes(), "/api/info", "", 403, "Host", "other.invalid:8765")
	testutil.Request(t, a.routes(), "/api/info", "", 403, "Origin", "http://other.invalid")
	testutil.Request(t, a.routes(), "/api/info", "", 200, "Origin", "http://127.0.0.1:8765")
	testutil.Request(t, remote.routes(), "/api/info", "", 401)
	auth := "Bearer " + storage.Pref(a.db, "pair")
	testutil.Request(t, remote.routes(), "/api/info", "", 200, "Authorization", auth)
	testutil.Request(t, remote.routes(), "/api/settings", "", 403, "Authorization", auth)
	testutil.Request(t, remote.routes(), "/api/settings", `{"action":"pair"}`, 403, "Authorization", auth)
	testutil.Request(t, a.routes(), "/api/settings", `{"action":"pair"}`, 200)
	testutil.Request(t, remote.routes(), "/api/info", "", 401, "Authorization", auth)
	testutil.Request(t, remote.routes(), "/api/info", "", 200, "Authorization", "Bearer "+storage.Pref(a.db, "pair"))

	testutil.Save(t, a.db, Record{Kind: "habit", Date: "2024-02-29", Title: "散步"})
	testutil.Save(t, a.db, Record{Kind: "med", Date: "2024-02-29", Title: "药品名称", Body: "私密备注"})
	testutil.Save(t, a.db, Record{Kind: "note", Date: "2024-02-29", Title: "私密标题"})
	feed := "/calendar/" + storage.Pref(a.db, "feed") + ".ics"
	w := testutil.Request(t, remote.routes(), feed, "", 200, "X-Daybook", "")
	s := w.Body.String()
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/calendar") ||
		strings.Contains(s, "RRULE:FREQ=DAILY") || strings.Contains(s, "散步") || strings.Contains(s, "UID:med-") ||
		strings.Count(s, "BEGIN:VEVENT") != 1 || strings.Contains(s, "药品名称") || strings.Contains(s, "私密") {
		t.Fatal("unexpected calendar contents")
	}
	testutil.Request(t, a.routes(), "/api/settings", `{"action":"feed"}`, 200)
	testutil.Request(t, remote.routes(), feed, "", 404)
	testutil.Request(t, remote.routes(), "/calendar/"+storage.Pref(a.db, "feed")+".ics", "", 200)
}

func TestCalendarBatches(t *testing.T) {
	a := testApp(t)
	_, err := a.db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<300)
 INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
 SELECT 'note','笔记','2024-03-01','12:00','','',250,0,0,0,0,0 FROM seq`)
	if err != nil {
		t.Fatal(err)
	}
	body := testutil.Request(t, a.routes(), "/calendar/"+storage.Pref(a.db, "feed")+".ics", "", 200).Body.String()
	if strings.Count(body, "BEGIN:VCALENDAR") != 1 || !strings.HasSuffix(body, "END:VCALENDAR\r\n") ||
		strings.Count(body, "BEGIN:VEVENT") != 300 {
		t.Fatal("incomplete calendar")
	}
	for i := 1; i <= 300; i++ {
		if strings.Count(body, fmt.Sprintf("UID:note-%d@daybook.local\r\n", i)) != 1 {
			t.Fatalf("missing or duplicate event %d", i)
		}
	}
}

func TestPairedHTTPS(t *testing.T) {
	a := testApp(t)
	remote := newApp(a.db, false)
	srv := httptest.NewTLSServer(remote.routes())
	defer srv.Close()
	save := func(token string, want int) {
		t.Helper()
		req, err := http.NewRequest("POST", srv.URL+"/api/save", strings.NewReader(`{"kind":"water","date":"2024-03-01","title":"喝水","amount":250}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", srv.URL)
		req.Header.Set("X-Daybook", "1")
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want || res.TLS == nil {
			t.Fatalf("paired HTTPS got %d, want %d", res.StatusCode, want)
		}
	}
	token := storage.Pref(a.db, "pair")
	save("", 401)
	save(token, 200)
	testutil.Request(t, a.routes(), "/api/settings", `{"action":"pair"}`, 200)
	save(token, 401)
	save(storage.Pref(a.db, "pair"), 200)
	rows, err := records.List(a.db, Filter{Day: "2024-03-01"})
	if err != nil || len(rows) != 2 || rows[0].Amount+rows[1].Amount != 500 {
		t.Fatal("local and remote records did not match")
	}
}

func BenchmarkMetrics(b *testing.B) {
	a := testApp(b)
	_, err := a.db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(0) UNION ALL SELECT i+1 FROM seq WHERE i<9999)
 INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
 SELECT 'water','喝水',date('2024-01-01','+'||(i%30)||' days'),'','','',250,0,0,0,0,0 FROM seq`)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		result, err := records.Metrics(a.db, "2024-01-01", "2024-01-30")
		if err != nil || len(result) != 30 {
			b.Fatalf("metrics length=%d err=%v", len(result), err)
		}
	}
}

// 管理接口必须在解码、发送测试消息和启动扫码之前拒绝配对设备。
func TestManagementAccess(t *testing.T) {
	db := testutil.Open(t)
	local, remote := newApp(db, true).routes(), newApp(db, false).routes()
	auth := "Bearer " + storage.Pref(db, "pair")
	for _, tt := range []struct{ path, body string }{
		{"/api/assistant", ""},
		{"/api/assistant?view=wechat", ""},
		{"/api/assistant?view=wechat", `{"action":"test"}`},
		{"/api/assistant?view=connections", ""},
		{"/api/assistant?view=connections", `{"action":"qq-connect"}`},
		{"/api/settings?view=summary", ""},
		{"/api/settings?view=channels", ""},
		{"/api/settings", `{"action":"pause","kind":"qq"}`},
		{"/api/assistant/models", ""},
		{"/api/assistant/models", `{"action":"enable","enabled":true,"revision":0}`},
		{"/api/assistant", `{"action":"configure","agent":"学习"}`},
		{"/api/assistant", `{"action":"chat","text":"/task 未授权"}`},
		{"/api/qq/bind", `{"appId":"123","secret":"fake-secret","target":"group"}`},
		{"/api/qq/assistant", `{"appId":"123","secret":"fake-secret"}`},
		{"/api/settings", `{"action":"test","kind":"wecom"}`},
	} {
		testutil.Request(t, remote, tt.path, tt.body, 401)
		testutil.Request(t, remote, tt.path, tt.body, 403, "Authorization", auth)
		testutil.Request(t, local, tt.path, tt.body, 403, "X-Daybook", "")
	}
	testutil.Request(t, local, "/api/settings", `{"action":"disconnect","kind":"wechat"}`, 400)
	testutil.Request(t, local, "/api/assistant", "", 200)
}

func TestSettingsSummaries(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	for _, view := range []string{"summary", "channels"} {
		w := testutil.Request(t, h, "/api/settings?view="+view, "", 200)
		body := w.Body.String()
		if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(body, `"pair"`) ||
			strings.Contains(body, `"feed"`) || !strings.Contains(body, `"channels"`) ||
			strings.Contains(body, `"qqAssistant"`) != (view == "channels") {
			t.Fatal("设置摘要字段或缓存策略错误")
		}
	}
}
