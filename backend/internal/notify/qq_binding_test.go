package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestQQMatch(t *testing.T) {
	for _, tt := range []struct{ target, kind, content, want string }{
		{"group", "GROUP_AT_MESSAGE_CREATE", " 00123456 ", "group-A"},
		{"c2c", "C2C_MESSAGE_CREATE", "00123456", "user-B"},
		{"group", "C2C_MESSAGE_CREATE", "00123456", ""},
		{"c2c", "GROUP_AT_MESSAGE_CREATE", "00123456", ""},
		{"group", "GROUP_AT_MESSAGE_CREATE", "a00123456", ""},
		{"c2c", "C2C_MESSAGE_CREATE", "123456", ""},
		{"group", "GROUP_ADD_ROBOT", "00123456", ""},
	} {
		e := qqEvent{Type: tt.kind, Data: json.RawMessage(fmt.Sprintf(`{"content":%q,"group_openid":"group-A","author":{"user_openid":"user-B","member_openid":"member-C"}}`, tt.content))}
		if got := e.match(tt.target, "00123456"); got != tt.want {
			t.Fatalf("%v got %q", tt, got)
		}
	}
	for _, raw := range []string{
		`{"content":"00123456","author":{"member_openid":"a"}}`,
		`{"content":"00123456","group_openid":"../"}`,
		`{"content":"00123456","group_openid":"a","author":{"bot":true}}`,
		`{"content":"00123456","group_openid":"a","message_type":103}`,
		`null`,
	} {
		if (qqEvent{Type: "GROUP_AT_MESSAGE_CREATE", Data: json.RawMessage(raw)}).match("group", "00123456") != "" {
			t.Fatal("accepted invalid target")
		}
	}
}

// 使用本地 TLS 网关完成真实的 HTTP Upgrade，外部请求一律禁止。
func fakeQQGateway(t *testing.T, host string, run func(context.Context, *websocket.Conn)) *qqClient {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()
		run(ctx, conn)
	}))
	t.Cleanup(srv.Close)
	addr, _ := url.Parse(srv.URL)
	return &qqClient{client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.bot.qq.com" && r.URL.Path != "/websocket/" {
			t.Fatal("unexpected QQ endpoint")
		}
		switch r.URL.Path {
		case "/app/getAppAccessToken":
			return qqResponse(200, `{"access_token":"test-token","expires_in":7200}`)
		case "/gateway":
			if r.Header.Get("Authorization") != "QQBot test-token" || r.Method != "GET" {
				t.Fatal("wrong gateway request")
			}
			return qqResponse(200, fmt.Sprintf(`{"url":"wss://%s/websocket/"}`, host))
		case "/websocket/":
			if r.URL.Host != host {
				t.Fatal("unexpected websocket host")
			}
			req := r.Clone(r.Context())
			req.URL.Host = addr.Host
			return srv.Client().Transport.RoundTrip(req)
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		return nil, nil
	})}}
}

func TestQQGateway(t *testing.T) {
	for target, host := range map[string]string{"group": "api.bot.qq.com", "c2c": "api.sgroup.qq.com"} {
		t.Run(target, func(t *testing.T) {
			codes := make(chan string, 1)
			done := make(chan struct{})
			q := fakeQQGateway(t, host, func(ctx context.Context, ws *websocket.Conn) {
				defer close(done)
				write := func(s string) {
					if err := ws.Write(ctx, websocket.MessageText, []byte(s)); err != nil {
						t.Error(err)
					}
				}
				write(`{"op":10,"d":{"heartbeat_interval":500}}`)
				var login struct {
					Op int
					D  struct {
						Token   string
						Intents int
						Shard   []int
					}
				}
				if wsjson.Read(ctx, ws, &login) != nil || login.Op != 2 || login.D.Token != "QQBot test-token" || login.D.Intents != 1<<25 || fmt.Sprint(login.D.Shard) != "[0 1]" {
					t.Error("wrong identify")
					return
				}
				write(`{"op":0,"t":"READY","s":1,"d":{}}`)
				var code string
				select {
				case code = <-codes:
				case <-ctx.Done():
					return
				}
				write(`{"op":0,"t":"GROUP_AT_MESSAGE_CREATE","s":2,"d":{"content":"unrelated","group_openid":"ignored"}}`)
				var beat struct{ Op, D int }
				if wsjson.Read(ctx, ws, &beat) != nil || beat.Op != 1 || beat.D != 2 {
					t.Error("wrong heartbeat")
					return
				}
				write(`{"op":11}`)
				write(fmt.Sprintf(`{"op":0,"t":"GROUP_AT_MESSAGE_CREATE","s":3,"d":{"group_openid":"group","content":" %s"}}`, code))
				if target == "c2c" {
					write(fmt.Sprintf(`{"op":0,"t":"C2C_MESSAGE_CREATE","s":4,"d":{"author":{"user_openid":"c2c"},"content":"%s"}}`, code))
				}
				if _, _, err := ws.Read(ctx); err == nil {
					t.Error("expected client disconnect")
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			id, err := q.bind(ctx, Config{AppID: "123", Secret: "mock", Target: target}, func(code string) error {
				if !regexp.MustCompile("^[0-9]{8}$").MatchString(code) {
					t.Error("invalid code")
				}
				codes <- code
				return nil
			})
			if err != nil || id != target {
				t.Fatalf("got %q %v", id, err)
			}
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("gateway still open")
			}
		})
	}
}

func TestQQGatewayDiscovery(t *testing.T) {
	for _, tt := range []struct {
		status   int
		want     string
		requests string
	}{
		{401, "HTTP 401", "auth /gateway auth /gateway"},
		{403, "HTTP 403，QQ 错误码 11253", "auth /gateway"},
		{429, "HTTP 429", "auth /gateway"},
		{200, "错误码 11253", "auth /gateway"},
		{404, "WebSocket 握手失败（HTTP 502）", "auth /gateway /gateway/bot /websocket/"},
		{405, "WebSocket 握手失败（HTTP 502）", "auth /gateway /gateway/bot /websocket/"},
	} {
		t.Run(fmt.Sprint(tt.status), func(t *testing.T) {
			var calls []string
			q := &qqClient{client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				path := r.URL.Path
				if path == "/app/getAppAccessToken" {
					path = "auth"
				}
				calls = append(calls, path)
				if !strings.HasPrefix(tt.requests, strings.Join(calls, " ")) {
					t.Fatalf("unexpected request sequence %v", calls)
				}
				switch path {
				case "auth":
					return qqResponse(200, `{"access_token":"private","expires_in":7200}`)
				case "/gateway":
					return qqResponse(tt.status, `{"err_code":11253,"message":"private","url":"wss://api.bot.qq.com/websocket/"}`)
				case "/gateway/bot":
					return qqResponse(200, `{"url":"wss://api.bot.qq.com/websocket/","shards":2}`)
				default:
					return qqResponse(502, "private")
				}
			})}}
			id, err := q.bind(context.Background(), qqFixture(), nil)
			if id != "" || err == nil || !strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), "private") ||
				strings.Join(calls, " ") != tt.requests || (tt.status == 401 && q.token != "") {
				t.Fatalf("unexpected result %v, calls %v", err, calls)
			}
		})
	}
}

func TestQQGatewayRefreshCachedToken(t *testing.T) {
	auth, queries := 0, 0
	q := &qqClient{client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/app/getAppAccessToken" {
			auth++
			return qqResponse(200, fmt.Sprintf(`{"access_token":"token%d","expires_in":7200}`, auth))
		}
		queries++
		if r.URL.Path != "/gateway" || r.Header.Get("Authorization") != fmt.Sprintf("QQBot token%d", queries) {
			t.Fatal("wrong gateway request after refresh")
		}
		if queries == 1 {
			return qqResponse(401, "expired")
		}
		return qqResponse(200, `{"url":"wss://api.bot.qq.com/websocket/"}`)
	})}}
	ctx := context.Background()
	if _, err := q.accessToken(ctx, qqFixture()); err != nil {
		t.Fatal(err)
	}
	addr, token, err := q.gateway(ctx, qqFixture())
	if err != nil || addr != "wss://api.bot.qq.com/websocket/" || token != "token2" || auth != 2 || queries != 2 {
		t.Fatalf("unexpected refresh result %v, auth %d, queries %d", err, auth, queries)
	}
}

func TestQQGatewayFailures(t *testing.T) {
	for _, raw := range []string{
		`{"url":"ws://api.bot.qq.com/"}`, `{"url":"wss://api.bot.qq.com.example.org/"}`,
		`{"url":"wss://user@api.bot.qq.com/"}`, `{"url":"wss://api.sgroup.qq.com.example.org/"}`,
		`{"url":"wss://api.sgroup.qq.com:444/websocket/"}`, `{"url":"wss://api.bot.qq.com/#private"}`,
	} {
		q := &qqClient{client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.Path, "getAppAccessToken") {
				return qqResponse(200, `{"access_token":"fake"}`)
			}
			if r.URL.Path != "/gateway" {
				t.Fatal("unexpected gateway connection")
			}
			return qqResponse(200, raw)
		})}}
		if _, err := q.bind(context.Background(), qqFixture(), nil); err == nil || !strings.Contains(err.Error(), "网关地址") || strings.Contains(err.Error(), "private") {
			t.Error("unexpected gateway response", err)
		}
	}
	for _, mode := range []string{"invalid", "permission", "disconnect", "cancel", "missingAck"} {
		t.Run(mode, func(t *testing.T) {
			done := make(chan struct{})
			q := fakeQQGateway(t, "api.bot.qq.com", func(ctx context.Context, ws *websocket.Conn) {
				defer close(done)
				ws.Write(ctx, websocket.MessageText, []byte(`{"op":10,"d":{"heartbeat_interval":50}}`))
				ws.Read(ctx)
				if mode == "permission" {
					ws.Close(4014, "private")
					return
				}
				if mode == "invalid" {
					ws.Write(ctx, websocket.MessageText, []byte(`{"op":9,"d":false}`))
					return
				}
				ws.Write(ctx, websocket.MessageText, []byte(`{"op":0,"t":"READY","s":1}`))
				if mode == "disconnect" {
					ws.Write(ctx, websocket.MessageText, []byte(`{"op":7}`))
				}
				for {
					if _, _, err := ws.Read(ctx); err != nil {
						return
					}
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			ready := false
			id, err := q.bind(ctx, qqFixture(), func(string) error {
				ready = true
				if mode == "cancel" {
					cancel()
				}
				return nil
			})
			if err == nil || id != "" || ready != (mode != "invalid" && mode != "permission") || ctx.Err() == context.DeadlineExceeded || strings.Contains(err.Error(), "private") {
				t.Fatalf("mode %s, got %q %v", mode, id, err)
			}
			if mode == "invalid" && !strings.Contains(err.Error(), "会话无效") || mode == "permission" && !strings.Contains(err.Error(), "4014") {
				t.Fatalf("mode %s, got wrong error %v", mode, err)
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("gateway still open")
			}
		})
	}
}
