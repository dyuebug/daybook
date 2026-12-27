package reminders

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/testutil"
)

const (
	assistantPath  = "/api/qq/assistant"
	assistantSetup = `{"appId":"897654321","secret":"assistant-secret"}`
	assistantClear = `{"clear":true}`
	assistantBind  = `{"assistant":true,"target":"c2c"}`
)

func checkAssistantPublic(t *testing.T, body string) {
	t.Helper()
	for _, private := range []string{"897654321", "assistant-secret", "assistant-target"} {
		if strings.Contains(body, private) {
			t.Fatal("assistant credentials or target exposed")
		}
	}
}

func checkAssistantState(t *testing.T, a *Service, ready, bound bool) string {
	t.Helper()
	body := request(t, a, "/api/settings", "", 200).Body
	checkAssistantPublic(t, body.String())
	var settings struct {
		QQAssistant *struct {
			Ready, Bound bool
			QR           string
		}
	}
	if err := json.Unmarshal(body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	s := settings.QQAssistant
	if s == nil || s.Ready != ready || s.Bound != bound {
		t.Fatalf("expected assistant ready=%v bound=%v", ready, bound)
	}
	return s.QR
}

func TestQQAssistantSetup(t *testing.T) {
	a := testService(t)
	checkAssistantState(t, a, false, false)
	request(t, a, bindPath, assistantBind, 400)
	if body := request(t, a, bindPath, `{"assistant":true,"target":"group"}`, 400).Body.String(); !strings.Contains(body, "仅支持绑定私聊") {
		t.Fatal("群聊助手应被拒绝")
	}
	request(t, a, assistantPath, assistantSetup, 403, "X-Daybook", "")
	request(t, a, assistantPath, `{"appId":"123"}`, 400)

	picture := func(width, height int) string {
		var buf bytes.Buffer
		encoder := png.Encoder{CompressionLevel: png.NoCompression}
		if err := encoder.Encode(&buf, image.NewGray(image.Rect(0, 0, width, height))); err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(buf.Bytes())
	}
	withQR := func(qr string) string {
		return strings.TrimSuffix(assistantSetup, "}") + `,"qr":"` + qr + `"}`
	}
	checkAssistantPublic(t, request(t, a, assistantPath, withQR(picture(16, 16)), 200).Body.String())
	for _, invalid := range []string{"!!", "bm90LXBuZw==", picture(1025, 16), picture(310, 310)} {
		request(t, a, assistantPath, withQR(invalid), 400)
	}
	// 新建应用实例，验证失败的修改没有覆盖已保存的二维码。
	qr := checkAssistantState(t, &Service{DB: a.DB}, true, false)
	raw, err := base64.StdEncoding.DecodeString(qr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	request(t, a, bindPath, `{"assistant":true,"target":"group","appId":"123","secret":"other"}`, 400)
	request(t, a, bindPath, `{"assistant":true,"target":"other"}`, 400)
	request(t, a, assistantPath, assistantClear, 200)
	if checkAssistantState(t, a, false, false) != "" {
		t.Fatal("QR remained after clearing the assistant")
	}
}

func bindAssistant(t *testing.T, a *Service, target string) string {
	t.Helper()
	a.bindQQ = func(_ context.Context, c notify.Config, ready func(string) error) (string, error) {
		if c.AppID != "897654321" || c.Secret != "assistant-secret" || c.Target != target || c.OpenID != "" {
			t.Fatal("wrong assistant credentials")
		}
		return "assistant-target", ready("01234567")
	}
	w := request(t, a, bindPath, `{"assistant":true,"target":"`+target+`"}`, 200)
	checkAssistantPublic(t, w.Body.String())
	dec := json.NewDecoder(w.Body)
	var first, last struct{ Code, Ticket, Error string }
	if !w.Flushed || dec.Decode(&first) != nil || first.Code != "01234567" || first.Ticket != "" || dec.Decode(&last) != nil {
		t.Fatal("invalid assistant binding stream")
	}
	if last.Error != "" && last.Ticket == "" {
		return ""
	}
	if last.Ticket == "" || last.Error != "" {
		t.Fatal("invalid ticket response")
	}
	return `{"action":"connect","kind":"qq","ticket":"` + last.Ticket + `"}`
}

func TestQQAssistantLifecycle(t *testing.T) {
	a := testService(t)
	const settings = "/api/settings"
	request(t, a, assistantPath, assistantSetup, 200)
	for _, target := range []string{"c2c"} {
		calls := 0
		checkSend := func(_ context.Context, kind string, c notify.Config, msg string) error {
			want := notify.TestMessage
			if calls == 2 {
				want = "日序提醒 | 12:00 待办 · 测试事项"
			}
			if kind != "qq" || c.AppID != "897654321" || c.Secret != "assistant-secret" || c.Target != target || c.OpenID != "assistant-target" || msg != want {
				t.Fatal("incorrect assistant delivery")
			}
			calls++
			return nil
		}
		a.testSender = checkSend
		connect := bindAssistant(t, a, target)
		if connect == "" || calls != 1 {
			t.Fatal("missing successful probe")
		}
		checkAssistantState(t, a, true, false)
		request(t, a, settings, `{"action":"connect","kind":"qq","ticket":"invalid"}`, 400)
		request(t, a, settings, strings.TrimSuffix(connect, "}")+`,"config":{"openid":"other"}}`, 400)
		request(t, a, settings, strings.Replace(connect, `"qq"`, `"email"`, 1), 400)
		request(t, a, settings, connect, 200)
		request(t, a, settings, connect, 400)
		var raw string
		if err := a.DB.QueryRow("SELECT config FROM channels WHERE kind='qq'").Scan(&raw); err != nil {
			t.Fatal(err)
		}
		saved, err := decodeChannel(raw)
		if err != nil || !saved.Assistant || saved.Secret != "" || saved.Target != target {
			t.Fatal("assistant target must not duplicate the application secret")
		}
		request(t, a, assistantPath, assistantClear, 409)
		request(t, a, assistantPath, assistantSetup, 409)

		a = &Service{DB: a.DB, testSender: checkSend}
		checkAssistantState(t, a, true, true)
		request(t, a, settings, `{"action":"test","kind":"qq"}`, 200)
		now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
		testutil.Save(t, a.DB, records.Record{Kind: "task", Title: "测试事项", Date: "2026-01-01", Time: "12:00", Remind: true})
		if err := a.Dispatch(now, checkSend); err != nil || calls != 3 {
			t.Fatalf("assistant deliveries: %d, err=%v", calls, err)
		}
		request(t, a, settings, `{"action":"disconnect","kind":"qq"}`, 200)
		checkAssistantState(t, a, true, false)
	}
}

func TestQQAssistantBusy(t *testing.T) {
	a := testService(t)
	request(t, a, assistantPath, assistantSetup, 200)
	a.bindQQ = func(_ context.Context, _ notify.Config, ready func(string) error) (string, error) {
		request(t, a, assistantPath, assistantClear, 409)
		request(t, a, "/api/settings", `{"action":"disconnect","kind":"qq"}`, 409)
		request(t, a, "/api/settings", `{"action":"test","kind":"qq"}`, 409)
		request(t, a, bindPath, assistantBind, 409)
		return "assistant-target", ready("01234567")
	}
	a.testSender = func(context.Context, string, notify.Config, string) error { return nil }
	request(t, a, bindPath, assistantBind, 200)
	request(t, a, assistantPath, assistantClear, 200)
}

func TestQQAssistantPreservesCustomChannel(t *testing.T) {
	a := testService(t)
	const settings = "/api/settings"
	request(t, a, settings, `{"action":"connect","kind":"qq","config":{"appId":"123","secret":"old","target":"group","openid":"old-id"}}`, 200)
	request(t, a, assistantPath, assistantSetup, 200)
	a.testSender = func(context.Context, string, notify.Config, string) error {
		return errors.New("assistant-secret")
	}
	if bindAssistant(t, a, "c2c") != "" {
		t.Fatal("issued ticket after failed delivery")
	}
	a.testSender = func(context.Context, string, notify.Config, string) error { return nil }
	connect := bindAssistant(t, a, "c2c")
	if connect == "" {
		t.Fatal("missing ticket")
	}
	a.qqPending.expires = time.Now().Add(-time.Second)
	request(t, a, settings, connect, 400)
	connect = bindAssistant(t, a, "c2c")
	if connect == "" {
		t.Fatal("missing replacement ticket")
	}
	request(t, a, assistantPath, `{"appId":"222","secret":"changed"}`, 200)
	request(t, a, settings, connect, 400)
	checkAssistantState(t, a, true, false)
	a.testSender = func(_ context.Context, _ string, c notify.Config, _ string) error {
		if c.OpenID != "old-id" || c.Secret != "old" {
			t.Fatal("custom channel replaced without confirmation")
		}
		return nil
	}
	request(t, a, settings, `{"action":"test","kind":"qq"}`, 200)
}
