package reminders

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func TestChannelSendOnlySaved(t *testing.T) {
	a := testService(t)
	const uri = "/api/settings"
	configs := map[string]notify.Config{
		"wecom":    {URL: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=example-key"},
		"feishu":   {URL: "https://open.feishu.cn/open-apis/bot/v2/hook/example-token", Secret: "example-secret", Keyword: "提醒"},
		"dingtalk": {URL: "https://oapi.dingtalk.com/robot/send?access_token=example-token", Keyword: "提醒"},
		"qq":       {AppID: "123456", Secret: "example-secret", Target: "group", OpenID: "example-group"},
		"email":    {Host: "mail.example.com", Port: 465, Username: "demo", Password: "example-password", From: "from@example.com", To: "to@example.com"},
	}
	calls := 0
	wantKind := ""
	a.testSender = func(ctx context.Context, kind string, c notify.Config, message string) error {
		calls++
		if wantKind == "" || kind != wantKind || c != configs[wantKind] || message != notify.TestMessage {
			t.Fatal("unexpected test target, config or body")
		}
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 15*time.Second {
			t.Fatal("missing test timeout")
		}
		// 测试发送期间连接应已归还给数据库。
		if storage.Pref(a.DB, "goal") != "2000" {
			t.Fatal("connection unavailable")
		}
		return nil
	}
	for kind, c := range configs {
		body, err := json.Marshal(map[string]any{"action": "connect", "kind": kind, "config": c})
		if err != nil {
			t.Fatal(err)
		}
		request(t, a, uri, string(body), 200)
	}
	testutil.Save(t, a.DB, records.Record{Kind: "med", Date: "2026-01-01", Time: "13:00", Remind: true, Title: "私密记录"})
	for kind := range configs {
		wantKind = kind
		response := request(t, a, uri, `{"action":"test","kind":"`+kind+`"}`, 200)
		if strings.TrimSpace(response.Body.String()) != `{"ok":true}` {
			t.Fatal("unexpected successful reply")
		}
	}
	if calls != len(configs) {
		t.Fatalf("got %d tests, expected %d", calls, len(configs))
	}
	var n int
	if err := a.DB.QueryRow("SELECT count(*) FROM deliveries").Scan(&n); err != nil || n != 0 {
		t.Fatal("test message touched scheduled deliveries")
	}
}

func TestChannelSendRestricted(t *testing.T) {
	a := testService(t)
	a.testSender = func(context.Context, string, notify.Config, string) error {
		t.Fatal("unexpected notification")
		return nil
	}
	const uri = "/api/settings"
	const body = `{"action":"test","kind":"wecom"}`
	request(t, a, uri, body, 400)
	request(t, a, uri, `{"action":"test","kind":"unsupported"}`, 400)
	request(t, a, uri, `{"action":"connect","kind":"wecom","config":{"url":"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=example"}}`, 200)
	request(t, a, uri, body, 403, "X-Daybook", "")
	request(t, a, uri, `{"action":"test","kind":"wecom","text":"custom"}`, 400)
	request(t, a, uri, `{"action":"test","kind":"wecom","config":{"url":"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=other"}}`, 400)
	if _, err := a.DB.Exec("UPDATE channels SET config='invalid' WHERE kind='wecom'"); err != nil {
		t.Fatal(err)
	}
	request(t, a, uri, body, 400)
}

func TestChannelSendFailureAndDuplicate(t *testing.T) {
	a := testService(t)
	const uri = "/api/settings"
	const body = `{"action":"test","kind":"wecom"}`
	request(t, a, uri, `{"action":"connect","kind":"wecom","config":{"url":"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=example-token"}}`, 200)
	calls := 0
	a.testSender = func(_ context.Context, _ string, c notify.Config, _ string) error {
		calls++
		switch calls {
		case 1:
			request(t, a, uri, body, 409)
			return errors.New(c.URL)
		case 2:
			return context.DeadlineExceeded
		}
		return nil
	}
	w := request(t, a, uri, body, 502)
	if strings.Contains(w.Body.String(), "example-token") || !strings.Contains(w.Body.String(), "Webhook") {
		t.Fatal("expected sanitized error and troubleshooting hint")
	}
	request(t, a, uri, body, 504)
	request(t, a, uri, body, 200)
	if calls != 3 || !strings.Contains(request(t, a, uri, "", 200).Body.String(), `"wecom":"ready"`) {
		t.Fatal("unexpected retries or delivery state")
	}
}
