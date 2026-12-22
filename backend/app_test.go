package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
)

func testApp(t testing.TB) *App {
	t.Helper()
	db, err := openDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return &App{db: db, local: true}
}

func saveTest(t *testing.T, a *App, r Record) Record {
	t.Helper()
	if err := a.save(&r); err != nil {
		t.Fatal(err)
	}
	return r
}

func request(t *testing.T, a *App, path, body string, want int, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:8765"
	req.Header.Set("X-Daybook", "1")
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s %s: status %d, want %d", method, strings.Split(path, "/")[1], w.Code, want)
	}
	return w
}

func TestRecordLifecycle(t *testing.T) {
	a := testApp(t)
	w := request(t, a, "/api/save", `{"kind":"task","date":"2024-02-29","title":"  读书  ","body":"Book"}`, 200)
	var rec Record
	if err := json.Unmarshal(w.Body.Bytes(), &rec); err != nil || rec.ID <= 0 || rec.Title != "读书" {
		t.Fatalf("create: %+v %v", rec, err)
	}
	rec.Title = "阅读"
	update, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	request(t, a, "/api/save", string(update), 200)
	request(t, a, "/api/check", fmt.Sprintf(`{"id":%d,"date":"2024-02-29","done":true}`, rec.ID), 200)
	w = request(t, a, "/api/list?day=2024-03-01&kind=all&q=book", "", 200)
	var got []Record
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got) != 1 || got[0].Title != "阅读" || !got[0].Done {
		t.Fatalf("list: %+v %v", got, err)
	}
	request(t, a, "/api/delete", fmt.Sprintf(`{"id":%d}`, rec.ID), 200)
	if list, err := a.list(Filter{Day: rec.Date}); err != nil || len(list) != 0 {
		t.Fatalf("delete: %+v %v", list, err)
	}
	request(t, a, "/api/save", string(update), 400)
}

func TestValidation(t *testing.T) {
	a := testApp(t)
	for _, r := range []Record{
		{Kind: "task", Date: "2023-02-29", Title: "日期"},
		{Kind: "task", Date: "2024-03-01", Time: "24:00", Title: "时间"},
		{Kind: "task", Date: "2024-03-01", Remind: true, Title: "无时间"},
		{Kind: "water", Date: "2024-03-01", Title: "喝水"},
		{Kind: "sport", Date: "2024-03-01", Title: "跑步", Amount: 10, Distance: -1},
		{Kind: "weight", Date: "2024-03-01", Title: "体重", Amount: -1},
		{Kind: "note", Date: "2024-03-01", Title: strings.Repeat("记", 121)},
		{Kind: "count", Date: "2024-03-01", Title: "\t "},
		{Kind: "other", Date: "2024-03-01", Title: "未知类别"},
	} {
		if err := a.save(&r); err == nil {
			t.Errorf("accepted invalid record %+v", r)
		}
	}
	request(t, a, "/api/save", `{"kind":"note","date":"2024-03-01","title":"记","extra":true}`, 400)
	request(t, a, "/api/list?day=2024-03-01&offset=-1", "", 400)
	request(t, a, "/api/metrics?from=2024-03-01&to=2024-02-29", "", 400)
	request(t, a, "/api/metrics?from=2024-01-01&to=2025-01-02", "", 400)
}

func TestHabitAndMetrics(t *testing.T) {
	a := testApp(t)
	const first = "2024-02-29"
	const second = "2024-03-01"
	h := saveTest(t, a, Record{Kind: "habit", Date: first, Title: "阅读"})
	if a.mark(h.ID, "2024-02-28", true) == nil || a.mark(h.ID, "9998-01-01", true) == nil {
		t.Fatal("accepted out-of-range check-in")
	}
	for _, day := range []string{first, first, second} {
		if err := a.mark(h.ID, day, true); err != nil {
			t.Fatal(err)
		}
	}
	h.Date = second
	if err := a.save(&h); err == nil {
		t.Fatal("start date moved past check-in")
	}
	if err := a.mark(h.ID, second, false); err != nil {
		t.Fatal(err)
	}
	for day, want := range map[string]bool{first: true, second: false} {
		got, err := a.list(Filter{Day: day})
		if err != nil || len(got) != 1 || got[0].Done != want {
			t.Fatalf("habit %s: %+v %v", day, got, err)
		}
	}
	for _, r := range []Record{
		{Kind: "habit", Date: second, Title: "散步"},
		{Kind: "med", Date: second, Title: "用药", Done: true},
		{Kind: "water", Date: second, Title: "喝水", Amount: 250},
		{Kind: "water", Date: second, Title: "喝水", Amount: 300},
		{Kind: "sport", Date: second, Title: "骑行", Amount: 30, Distance: 12.5, Kcal: 200},
		{Kind: "sport", Date: second, Title: "跑步", Amount: 20, Distance: 3, Kcal: 160},
		{Kind: "note", Date: "2024-03-02", Title: "范围外"},
	} {
		saveTest(t, a, r)
	}
	got, err := a.metrics(first, second)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Metric{
		first + "habit":  {Date: first, Kind: "habit", N: 1, Done: 1},
		second + "habit": {Date: second, Kind: "habit", N: 2},
		second + "med":   {Date: second, Kind: "med", N: 1, Done: 1},
		second + "water": {Date: second, Kind: "water", N: 2, Amount: 550},
		second + "sport": {Date: second, Kind: "sport", N: 2, Amount: 50, Distance: 15.5, Kcal: 360},
	}
	for _, m := range got {
		key := m.Date + m.Kind
		if m != want[key] {
			t.Errorf("got %+v, want %+v", m, want[key])
		}
		delete(want, key)
	}
	if len(want) > 0 {
		t.Errorf("missing metrics %v", want)
	}
}

func TestAccessAndCalendar(t *testing.T) {
	a := testApp(t)
	remote := &App{db: a.db, local: false}
	request(t, a, "/api/info", "", 403, "X-Daybook", "")
	request(t, a, "/api/info", "", 403, "Host", "other.invalid:8765")
	request(t, a, "/api/info", "", 403, "Origin", "http://other.invalid")
	request(t, a, "/api/info", "", 200, "Origin", "http://127.0.0.1:8765")
	request(t, remote, "/api/info", "", 401)
	auth := "Bearer " + a.pref("pair")
	request(t, remote, "/api/info", "", 200, "Authorization", auth)
	request(t, remote, "/api/settings", "", 403, "Authorization", auth)
	request(t, remote, "/api/settings", `{"action":"pair"}`, 403, "Authorization", auth)
	request(t, a, "/api/settings", `{"action":"pair"}`, 200)
	request(t, remote, "/api/info", "", 401, "Authorization", auth)
	request(t, remote, "/api/info", "", 200, "Authorization", "Bearer "+a.pref("pair"))

	saveTest(t, a, Record{Kind: "habit", Date: "2024-02-29", Title: "散步"})
	saveTest(t, a, Record{Kind: "med", Date: "2024-02-29", Title: "药品名称", Body: "私密备注"})
	saveTest(t, a, Record{Kind: "note", Date: "2024-02-29", Title: "私密标题"})
	feed := "/calendar/" + a.pref("feed") + ".ics"
	w := request(t, remote, feed, "", 200, "X-Daybook", "")
	s := w.Body.String()
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/calendar") ||
		!strings.Contains(s, "RRULE:FREQ=DAILY") || !strings.Contains(s, "散步") ||
		strings.Count(s, "BEGIN:VEVENT") != 3 || strings.Contains(s, "药品名称") || strings.Contains(s, "私密") {
		t.Fatal("unexpected calendar contents")
	}
	request(t, a, "/api/settings", `{"action":"feed"}`, 200)
	request(t, remote, feed, "", 404)
	request(t, remote, "/calendar/"+a.pref("feed")+".ics", "", 200)
}

func TestCalendarBatches(t *testing.T) {
	a := testApp(t)
	_, err := a.db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<300)
 INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
 SELECT 'water','喝水','2024-03-01','12:00','','',250,0,0,0,0,0 FROM seq`)
	if err != nil {
		t.Fatal(err)
	}
	body := request(t, a, "/calendar/"+a.pref("feed")+".ics", "", 200).Body.String()
	if strings.Count(body, "BEGIN:VCALENDAR") != 1 || !strings.HasSuffix(body, "END:VCALENDAR\r\n") ||
		strings.Count(body, "BEGIN:VEVENT") != 300 {
		t.Fatal("incomplete calendar")
	}
	for i := 1; i <= 300; i++ {
		if strings.Count(body, fmt.Sprintf("UID:water-%d@daybook.local\r\n", i)) != 1 {
			t.Fatalf("missing or duplicate event %d", i)
		}
	}
}

func TestPairedHTTPS(t *testing.T) {
	a := testApp(t)
	remote := &App{db: a.db}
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
	token := a.pref("pair")
	save("", 401)
	save(token, 200)
	request(t, a, "/api/settings", `{"action":"pair"}`, 200)
	save(token, 401)
	save(a.pref("pair"), 200)
	rows, err := a.list(Filter{Day: "2024-03-01"})
	if err != nil || len(rows) != 2 || rows[0].Amount+rows[1].Amount != 500 {
		t.Fatal("local and remote records did not match")
	}
}

func TestDispatch(t *testing.T) {
	a := testApp(t)
	if _, err := a.db.Exec(`INSERT INTO channels VALUES ('wecom','{}'),('email','{}')`); err != nil {
		t.Fatal(err)
	}
	const day = "2024-02-29"
	now := time.Date(2024, 3, 1, 0, 3, 0, 0, time.Local)
	saveTest(t, a, Record{Kind: "med", Date: day, Time: "23:59", Remind: true, Title: "私密药名"})
	saveTest(t, a, Record{Kind: "task", Date: day, Time: "23:58", Remind: true, Title: "已完成", Done: true})
	saveTest(t, a, Record{Kind: "task", Date: day, Time: "23:52", Remind: true, Title: "超出补发范围"})
	h := saveTest(t, a, Record{Kind: "habit", Date: "2024-02-28", Time: "23:59", Remind: true, Title: "运动"})
	if err := a.mark(h.ID, day, true); err != nil {
		t.Fatal(err)
	}
	calls := map[string]int{}
	send := func(_ context.Context, channel string, _ notify.Config, text string) error {
		if strings.Contains(text, "私密药名") || !strings.Contains(text, "用药") {
			t.Fatalf("unexpected notification %q", text)
		}
		calls[channel]++
		if channel == "email" {
			return errors.New("mock failure")
		}
		return nil
	}
	for _, step := range []struct{ sec, count int }{{0, 1}, {20, 1}, {60, 2}, {179, 2}, {180, 3}, {480, 3}} {
		if err := a.dispatch(now.Add(time.Duration(step.sec)*time.Second), send); err != nil {
			t.Fatal(err)
		}
		if calls["wecom"] != 1 || calls["email"] != step.count {
			t.Fatalf("at %ds got %v", step.sec, calls)
		}
	}
	settings, err := a.settings()
	if err != nil {
		t.Fatal(err)
	}
	status := settings["channels"].(map[string]string)
	if status["email"] != "failed" || status["wecom"] != "sent" {
		t.Fatalf("status %v", status)
	}
}

func TestDispatchRetryAfterCompletion(t *testing.T) {
	a := testApp(t)
	if _, err := a.db.Exec(`INSERT INTO channels VALUES ('feishu','{}')`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2024, 3, 1, 12, 0, 0, 0, time.Local)
	task := Record{Kind: "task", Date: "2024-03-01", Time: "12:00", Remind: true, Title: "午餐"}
	first := saveTest(t, a, task)
	task.Title = "散步"
	saveTest(t, a, task)
	attempts := 0
	send := func(_ context.Context, _ string, _ notify.Config, text string) error {
		attempts++
		if attempts <= 2 {
			return errors.New("mock failure")
		}
		if !strings.Contains(text, "散步") {
			t.Fatal("completed task retried")
		}
		return nil
	}
	if err := a.dispatch(now, send); err != nil {
		t.Fatal(err)
	}
	if err := a.mark(first.ID, first.Date, true); err != nil {
		t.Fatal(err)
	}
	for _, delay := range []time.Duration{time.Minute, 5 * time.Minute} {
		if err := a.dispatch(now.Add(delay), send); err != nil {
			t.Fatal(err)
		}
	}
	if attempts != 3 {
		t.Fatalf("expected two attempts and one retry, got %d calls", attempts)
	}
}

// 30 天共 10,000 条饮水记录，仅测量统计查询，不含数据生成和 HTTP 传输。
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
		result, err := a.metrics("2024-01-01", "2024-01-30")
		if err != nil || len(result) != 30 {
			b.Fatalf("metrics length=%d err=%v", len(result), err)
		}
	}
}
