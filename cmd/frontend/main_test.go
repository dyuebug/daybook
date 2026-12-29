package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"daybook/internal/buildinfo"
	"daybook/internal/httpserver"
	"daybook/internal/site"
)

func testUI(t *testing.T, upstream http.Handler) *httptest.Server {
	t.Helper()
	api := httptest.NewServer(upstream)
	t.Cleanup(api.Close)
	files := fstest.MapFS{"index.html": {Data: []byte("Daybook")}}
	proxy := proxyTo(api.Listener.Addr().(*net.TCPAddr).Port, buildinfo.Current())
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

func TestVersionResponseRequiresUpstreamApproval(t *testing.T) {
	ui := testUI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Daybook") != "1" {
			w.WriteHeader(403)
			fmt.Fprint(w, `{"error":"forbidden"}`)
			return
		}
		if r.Header.Get("Accept-Encoding") != "identity" {
			t.Error("代理可能读取压缩内容")
		}
		fmt.Fprint(w, `{"version":"other","buildId":"old"}`)
	}))
	for _, authorized := range []bool{false, true} {
		req, err := http.NewRequest("GET", ui.URL+versionPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		if authorized {
			req.Header.Set("X-Daybook", "1")
		}
		res, err := ui.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if !authorized {
			if res.StatusCode != 403 || string(raw) != `{"error":"forbidden"}` {
				t.Fatalf("拒绝时泄露版本 %d %s", res.StatusCode, raw)
			}
			continue
		}
		var result struct {
			Version, BuildID, Compatibility string
			Frontend                        buildinfo.Info
		}
		if res.StatusCode != 200 || json.Unmarshal(raw, &result) != nil || result.Version != "other" || result.BuildID != "old" || result.Compatibility != "mismatch" || result.Frontend.Version != buildinfo.Current().Version {
			t.Fatalf("版本诊断 %d %s", res.StatusCode, raw)
		}
	}
}

func TestUnavailableProxy(t *testing.T) {
	// 使用主动中断的临时上游，避免探测其它服务或复用已释放端口。
	ui := testUI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic(http.ErrAbortHandler) }))
	for _, path := range []string{versionPath, "/api/system/jobs", "/api/system/status", "/api/system/storage", "/api/info"} {
		res, err := ui.Client().Get(ui.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		var reply struct{ Code, Error string }
		err = json.NewDecoder(res.Body).Decode(&reply)
		res.Body.Close()
		want := "UNAVAILABLE"
		if path == "/api/info" {
			want = ""
		}
		if err != nil || res.StatusCode != 502 || reply.Error == "" || reply.Code != want {
			t.Errorf("%s: %d %+v %v", path, res.StatusCode, reply, err)
		}
	}
}

func TestMalformedVersionResponse(t *testing.T) {
	for _, invalid := range []string{
		"null", "{}", `{"version":"3","buildId":"x"} trailing`,
		`{"version":"3","buildId":"x"}` + strings.Repeat(" ", 16<<10),
	} {
		ui := testUI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, invalid)
		}))
		res, err := ui.Client().Get(ui.URL + versionPath)
		if err != nil {
			t.Fatal(err)
		}
		var reply struct{ Code, Error string }
		err = json.NewDecoder(res.Body).Decode(&reply)
		res.Body.Close()
		if err != nil || res.StatusCode != 502 || reply.Code != "UNAVAILABLE" || reply.Error == "" || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("异常版本响应应标记服务不可用，实际 %d %+v %v", res.StatusCode, reply, err)
		}
	}
}

func TestInvalidDiagnosticHost(t *testing.T) {
	ui := testUI(t, httpserver.Protect(true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("无效 Host 不应进入业务处理")
	})))
	for _, path := range []string{versionPath, "/api/system/jobs", "/api/system/status", "/api/system/storage"} {
		req, err := http.NewRequest("GET", ui.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "invalid.example:8888"
		req.Header.Set("X-Daybook", "1")
		res, err := ui.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var reply struct{ Code, Error string }
		err = json.NewDecoder(res.Body).Decode(&reply)
		res.Body.Close()
		if err != nil || res.StatusCode != 403 || reply.Error == "" || reply.Code != "FORBIDDEN" {
			t.Errorf("%s: %d %+v %v", path, res.StatusCode, reply, err)
		}
	}
}

func TestFrontendResourceChanges(t *testing.T) {
	files := fstest.MapFS{"index.html": {Data: []byte("demo")}, "nested/app.js": {Data: []byte("v1")}}
	original, err := buildinfo.ResourceVersion(files)
	if err != nil || len(original) != 64 {
		t.Fatal(original, err)
	}
	files["nested/app.js"].Data = []byte("v2")
	updated, err := buildinfo.ResourceVersion(files)
	if err != nil || updated == original {
		t.Fatal("未检测到资源变化", err)
	}
	files["nested/module.js"] = files["nested/app.js"]
	delete(files, "nested/app.js")
	renamed, err := buildinfo.ResourceVersion(files)
	if err != nil || renamed == updated {
		t.Fatal("未检测到路径变化", err)
	}
}
