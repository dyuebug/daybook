package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func qqFixture() Config {
	return Config{AppID: "123456", Secret: "example-secret", Target: "group", OpenID: "example_ID-123"}
}

func TestQQValidation(t *testing.T) {
	c := qqFixture()
	if err := Validate("qq", c); err != nil {
		t.Fatal(err)
	}
	for _, modify := range []func(*Config){
		func(v *Config) { v.AppID = "abc" },
		func(v *Config) { v.Secret = "" },
		func(v *Config) { v.Target = "channel" },
		func(v *Config) { v.OpenID = "../test" },
		func(v *Config) { v.OpenID = "" },
		func(v *Config) { v.OpenID = "bad?key=value" },
	} {
		bad := c
		modify(&bad)
		if Validate("qq", bad) == nil {
			t.Fatal("invalid QQ config accepted")
		}
	}
}

func qqResponse(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestQQSend(t *testing.T) {
	c := qqFixture()
	auth, sent := 0, 0
	path := "/v2/groups/example_ID-123/messages"
	q := &qqClient{client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.Scheme != "https" || r.URL.Host != "api.bot.qq.com" || r.URL.RawQuery != "" || r.Header.Get("Content-Type") != "application/json" {
			t.Fatal("invalid QQ endpoint")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if r.URL.Path == "/app/getAppAccessToken" {
			auth++
			if r.Header.Get("Authorization") != "" || body["appId"] != c.AppID || body["clientSecret"] != c.Secret {
				t.Fatal("invalid QQ auth request")
			}
			if auth == 1 {
				return qqResponse(200, `{"access_token":"fake","expires_in":"7200"}`)
			}
			return qqResponse(200, `{"access_token":"fake","expires_in":7200}`)
		}
		if r.URL.Path != path || r.Header.Get("Authorization") != "QQBot fake" || len(body) != 2 || body["msg_type"] != float64(0) || body["content"] != "日序提醒 | 阅读" {
			t.Fatal("invalid QQ message")
		}
		sent++
		return qqResponse(200, `{"id":"message"}`)
	})}}
	send := func(want int) {
		t.Helper()
		if err := q.send(context.Background(), c, "日序提醒 | 阅读"); err != nil || auth != want {
			t.Fatalf("auth calls %d, expected %d, error %v", auth, want, err)
		}
	}
	send(1)
	c.Target, path = "c2c", "/v2/users/example_ID-123/messages"
	send(1)
	c.Secret = "changed"
	send(2)
	send(2)
	q.refreshAt = time.Now().Add(-time.Minute)
	send(3)
	if sent != 5 {
		t.Fatal("incorrect number of QQ messages")
	}
}

func TestQQFailure(t *testing.T) {
	for _, tt := range []struct {
		status      int
		body        string
		authFailure bool
	}{
		{200, `{"code":1,"access_token":"sensitive"}`, true},
		{200, `{}`, true},
		{200, `{"code":40034105,"message":"sensitive","id":"unexpected"}`, false},
		{200, `{}`, false},
		{200, `bad json`, false},
		{401, `{"message":"sensitive"}`, false},
		{0, "", false},
	} {
		q := &qqClient{client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			if !tt.authFailure && r.URL.Path == "/app/getAppAccessToken" {
				return qqResponse(200, `{"access_token":"fake","expires_in":7200}`)
			}
			if tt.authFailure && r.URL.Path != "/app/getAppAccessToken" {
				t.Fatal("message attempted after failed authentication")
			}
			if tt.status == 0 {
				return nil, errors.New("sensitive")
			}
			return qqResponse(tt.status, tt.body)
		})}}
		err := q.send(context.Background(), qqFixture(), "test")
		if err == nil || strings.Contains(err.Error(), "sensitive") || q.token != "" {
			t.Fatal("expected sanitized failure and no cached QQ token")
		}
	}
}
