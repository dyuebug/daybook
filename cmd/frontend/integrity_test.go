package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"daybook/internal/buildinfo"
	"daybook/internal/httpserver"
)

var longIntegrity = flag.Bool("long-integrity", false, "用 46 秒延迟实测直连和代理的完整性检查")

func TestIntegrityDeadlines(t *testing.T) {
	delay := 150 * time.Millisecond
	if *longIntegrity {
		delay = 46 * time.Second
	}
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	serve := func(h http.Handler, proxy bool) *httptest.Server {
		srv := httptest.NewUnstartedServer(h)
		cfg := httpserver.New("", h)
		if cfg.WriteTimeout != 45*time.Second {
			t.Fatal("普通路由的时限发生变化")
		}
		srv.Config.Handler = cfg.Handler
		srv.Config.WriteTimeout = 50 * time.Millisecond
		if *longIntegrity {
			srv.Config.WriteTimeout = cfg.WriteTimeout
			if proxy {
				srv.Config.WriteTimeout = 3 * time.Minute
			}
		}
		srv.Start()
		t.Cleanup(srv.Close)
		return srv
	}
	upstream := serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("cancel") {
			started <- struct{}{}
			select {
			case <-r.Context().Done():
				canceled <- struct{}{}
			case <-time.After(4 * time.Second):
			}
			return
		}
		time.Sleep(delay)
		fmt.Fprint(w, r.URL.Query().Get("checksum"))
	}), false)
	ui := serve(proxyTo(upstream.Listener.Addr().(*net.TCPAddr).Port, buildinfo.Current()), true)
	client := http.Client{Timeout: delay + 5*time.Second}
	var wg sync.WaitGroup
	for _, url := range []string{upstream.URL, ui.URL} {
		for _, check := range []string{"0", "1"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := client.Get(url + "/api/knowledge/integrity?checksum=" + check)
				if err != nil {
					t.Error(err)
					return
				}
				defer res.Body.Close()
				data, err := io.ReadAll(res.Body)
				if err != nil || res.StatusCode != 200 || string(data) != check {
					t.Errorf("校验 %s 返回 %d %q %v", check, res.StatusCode, data, err)
				}
			}()
		}
		ctx, cancel := context.WithCancel(t.Context())
		req, err := http.NewRequestWithContext(ctx, "GET", url+"/api/knowledge/integrity?cancel", nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			if res, e := client.Do(req); e == nil {
				res.Body.Close()
				t.Error("取消后意外返回成功")
			}
		}()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Error("未到达上游")
		}
		cancel()
		select {
		case <-canceled:
		case <-time.After(3 * time.Second):
			t.Error("客户端取消未传递到上游")
		}
		<-done
	}
	if !*longIntegrity {
		if res, err := client.Get(upstream.URL + "/api/info?checksum=1"); err == nil {
			res.Body.Close()
			t.Error("普通路由不应延长时限")
		}
	}
	wg.Wait()
}
