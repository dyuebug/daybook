package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"daybook/internal/site"
)

func testUI(t *testing.T, upstream http.Handler) *httptest.Server {
	t.Helper()
	api := httptest.NewServer(upstream)
	t.Cleanup(api.Close)
	files := fstest.MapFS{"index.html": {Data: []byte("Daybook")}}
	proxy := proxyTo(api.Listener.Addr().(*net.TCPAddr).Port)
	ui := httptest.NewServer(site.Handler(files, proxy, true))
	t.Cleanup(ui.Close)
	ui.Client().Timeout = 4 * time.Second
	return ui
}

func TestFrontendRoutes(t *testing.T) {
	ui := testUI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.RequestURI {
		case "/api/save?q=%E6%97%A5":
			body, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || string(body) != "{}" || r.Header.Get("X-Daybook") != "1" ||
				r.Header.Get("Authorization") != "Bearer test" || r.Header.Get("Origin") != "http://"+r.Host {
				t.Error("请求体、配对或来源信息丢失")
			}
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, "invalid")
		case "/calendar/sample.ics":
			fmt.Fprint(w, "BEGIN:VCALENDAR")
		default:
			t.Errorf("不应转发 %q", r.RequestURI)
		}
	}))
	for _, tc := range []struct {
		path, method string
		status       int
		want         string
	}{
		{"/", "GET", 200, "Daybook"},
		{"/api/save?q=%E6%97%A5", "POST", 400, "invalid"},
		{"/calendar/sample.ics", "GET", 200, "BEGIN:VCALENDAR"},
		{"/missing.js", "GET", 404, "404 page not found\n"},
	} {
		req, err := http.NewRequest(tc.method, ui.URL+tc.path, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", ui.URL)
		req.Header.Set("Authorization", "Bearer test")
		req.Header.Set("X-Daybook", "1")
		res, err := ui.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != tc.status || string(body) != tc.want {
			t.Fatalf("%s: %d %q %v", tc.path, res.StatusCode, body, err)
		}
		if tc.path == "/" && res.Header.Get("Content-Security-Policy") == "" {
			t.Error("静态页缺少安全策略")
		}
	}
}

func TestBindingStreamAndCancel(t *testing.T) {
	cancelled := make(chan struct{})
	ui := testUI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, `{"code":"12345678"}`)
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
		select {
		case <-r.Context().Done():
			close(cancelled)
		case <-time.After(5 * time.Second):
			t.Error("上游一直未收到取消信号")
		}
	}))
	res, err := ui.Client().Post(ui.URL+"/api/qq/bind", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	res.Body.Close()
	if err != nil || strings.TrimSpace(line) != `{"code":"12345678"}` {
		t.Fatalf("绑定码没有立即送达 %q %v", line, err)
	}
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("前端中断后代理未取消请求")
	}
}
