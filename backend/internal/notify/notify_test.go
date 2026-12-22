package notify

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var hooks = map[string]string{
	"wecom":    "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test-key",
	"feishu":   "https://open.feishu.cn/open-apis/bot/v2/hook/test-token",
	"dingtalk": "https://oapi.dingtalk.com/robot/send?access_token=test-token",
}

func TestValidation(t *testing.T) {
	for k, addr := range hooks {
		if err := Validate(k, Config{URL: addr}); err != nil {
			t.Error(err)
		}
		for _, invalid := range []string{
			strings.Replace(addr, "https:", "http:", 1),
			strings.Replace(addr, "https://", "https://user@", 1),
			strings.Replace(addr, ".com/", ".com.example/", 1),
			strings.Replace(addr, ".cn/", ".cn.example/", 1),
			addr + "&key=duplicate", addr + "#fragment",
		} {
			if invalid != addr && Validate(k, Config{URL: invalid}) == nil {
				t.Errorf("unexpected URL accepted %s", invalid)
			}
		}
	}
	c := Config{Host: "mail.example.com", Port: 465, Username: "example", Password: "test", From: "a@example.com", To: "b@example.com"}
	if err := Validate("email", c); err != nil {
		t.Fatal(err)
	}
	c.To += "\r\nBcc: someone@example.com"
	if Validate("email", c) == nil {
		t.Fatal("accepted invalid address")
	}
	c.To = c.From
	c.Port = 25
	if Validate("email", c) == nil {
		t.Fatal("accepted invalid port")
	}
}

func TestPayload(t *testing.T) {
	now := time.Unix(1700000000, 0)
	for kind, hook := range hooks {
		addr, b := hookPayload(kind, Config{URL: hook, Secret: "abc", Keyword: "提醒"}, "会议", now)
		var body struct {
			Type            string `json:"msgtype"`
			MsgType         string `json:"msg_type"`
			Text            struct{ Content string }
			Content         struct{ Text string }
			Timestamp, Sign string
		}
		if err := json.Unmarshal(b, &body); err != nil {
			t.Fatal(err)
		}
		if kind == "feishu" {
			if body.MsgType != "text" || body.Content.Text != "提醒 会议" || body.Timestamp != "1700000000" || body.Sign != "VIS10b0EBvzzSdFnuk4tznEmK5wHaruvf/WnViv2yR4=" {
				t.Error("incorrect Feishu payload")
			}
			continue
		}
		if body.Type != "text" || body.Text.Content != "提醒 会议" {
			t.Error("incorrect body")
		}
		u, err := url.Parse(addr)
		if err != nil {
			t.Fatal(err)
		}
		if kind == "dingtalk" && (u.Query().Get("timestamp") != "1700000000000" || u.Query().Get("sign") != "op8PfVzJL3l7ytCWjPLUMemWOtOBySrLOe22d7A7me4=") {
			t.Error("incorrect DingTalk signature")
		}
	}
	got := hookText("提醒", strings.Repeat("🏠", 600))
	if !utf8.ValidString(got) || len(got) > 2048 || !strings.HasSuffix(got, "…") {
		t.Error("UTF-8 truncation")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWebhookResponse(t *testing.T) {
	for _, tt := range []struct {
		kind, body string
		status     int
		success    bool
	}{
		{"feishu", `{"code":0}`, 200, true},
		{"feishu", `{"StatusCode":0}`, 200, true},
		{"feishu", `{"code":100,"StatusCode":0,"msg":"test-token"}`, 200, false},
		{"wecom", `{"errcode":0}`, 200, true},
		{"dingtalk", `{"errcode":1,"errmsg":"test-token"}`, 200, false},
		{"dingtalk", `{"errcode":0}`, 500, false},
		{"dingtalk", `{}`, 200, false},
		{"dingtalk", `not json`, 200, false},
		{"dingtalk", "", 0, false},
	} {
		cl := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodPost || !strings.HasPrefix(req.Header.Get("Content-Type"), "application/json") {
				t.Error("bad request")
			}
			if tt.status == 0 {
				return nil, errors.New("test-token")
			}
			return &http.Response{StatusCode: tt.status, Body: io.NopCloser(strings.NewReader(tt.body))}, nil
		})}
		err := postHook(context.Background(), tt.kind, Config{URL: hooks[tt.kind]}, "test", time.Now(), cl)
		if (err == nil) != tt.success || (err != nil && strings.Contains(err.Error(), "test-token")) {
			t.Errorf("unexpected result for %s: %v", tt.kind, err)
		}
	}
}

func TestCanceledDelivery(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cl := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		return nil, req.Context().Err()
	})}
	if err := postHook(ctx, "wecom", Config{URL: hooks["wecom"]}, "test", time.Now(), cl); err == nil {
		t.Error("expected canceled request to fail")
	}
}

func TestMailSubject(t *testing.T) {
	for text, subject := range map[string]string{TestMessage: "日序测试消息", "日序提醒 | 12:00 待办": "日程提醒"} {
		if !strings.Contains(mailMessage(Config{}, text), "Subject: "+mime.BEncoding.Encode("UTF-8", subject)+"\r\n") {
			t.Error("unexpected subject", subject)
		}
	}
}

func TestSMTPRejectsPlaintext(t *testing.T) {
	conn, other := net.Pipe()
	defer conn.Close()
	defer other.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	_ = other.SetDeadline(time.Now().Add(2 * time.Second))
	got := make(chan string, 1)
	go func() {
		r := bufio.NewReader(other)
		_, _ = io.WriteString(other, "220 smtp.example.com\r\n")
		_, _ = r.ReadString('\n')
		_, _ = io.WriteString(other, "250-example.com\r\n250 AUTH PLAIN\r\n")
		line, _ := r.ReadString('\n')
		got <- line
		_, _ = io.WriteString(other, "500 STARTTLS not available\r\n")
	}()
	c := Config{Host: "example.com", Port: 587, Username: "user", Password: "pass"}
	if err := deliver(conn, &tls.Config{ServerName: c.Host}, c, "test"); err == nil || <-got != "STARTTLS\r\n" {
		t.Fatal("must require STARTTLS prior to authentication")
	}
}

func TestSMTP(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	for _, port := range []int{465, 587} {
		t.Run(fmt.Sprint(port), func(t *testing.T) {
			conn, other := net.Pipe()
			defer conn.Close()
			defer other.Close()
			_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
			_ = other.SetDeadline(time.Now().Add(3 * time.Second))
			ch := make(chan error, 1)
			go func() { defer other.Close(); ch <- mockSMTP(other, server.TLS, port) }()
			c := Config{Host: "example.com", Port: port, Username: "user", Password: "pass", From: "a@example.com", To: "b@example.com"}
			err := deliver(conn, &tls.Config{ServerName: c.Host, RootCAs: roots}, c, "提醒")
			if serverErr := <-ch; serverErr != nil || err != nil {
				t.Fatalf("delivery %v, mock %v", err, serverErr)
			}
		})
	}
}

func mockSMTP(conn net.Conn, cfg *tls.Config, port int) error {
	if port == 465 {
		conn = tls.Server(conn, cfg)
	}
	r := bufio.NewReader(conn)
	reply := func(msg string) { _, _ = io.WriteString(conn, msg+"\r\n") }
	expect := func(s string) error {
		line, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		if !strings.HasPrefix(line, s) {
			return fmt.Errorf("expected %s", s)
		}
		return nil
	}
	reply("220 mail.example.com")
	if port == 587 {
		if err := expect("EHLO "); err != nil {
			return err
		}
		reply("250-example.com\r\n250 STARTTLS")
		if err := expect("STARTTLS"); err != nil {
			return err
		}
		reply("220 Ready")
		conn = tls.Server(conn, cfg)
		r = bufio.NewReader(conn)
	}
	for _, pair := range [][2]string{
		{"EHLO ", "250-example.com\r\n250 AUTH PLAIN"},
		{"AUTH PLAIN " + base64.StdEncoding.EncodeToString([]byte("\x00user\x00pass")), "235 OK"},
		{"MAIL FROM:<a@example.com>", "250 OK"},
		{"RCPT TO:<b@example.com>", "250 OK"},
		{"DATA", "354 OK"},
	} {
		if err := expect(pair[0]); err != nil {
			return err
		}
		reply(pair[1])
	}
	found := false
	for {
		s, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		if s == ".\r\n" {
			break
		}
		if strings.TrimSpace(s) == base64.StdEncoding.EncodeToString([]byte("提醒")) {
			found = true
		}
	}
	if !found {
		return errors.New("message missing")
	}
	reply("250 accepted")
	if err := expect("QUIT"); err != nil {
		return err
	}
	reply("221 Bye")
	return nil
}
