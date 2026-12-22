package backend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
)

const bindPath = "/api/qq/bind"
const bindInput = `{"appId":"123","secret":"fake-secret","target":"group"}`

func TestBindQQPermissions(t *testing.T) {
	a := testApp(t)
	request(t, a, bindPath, bindInput, 403, "Origin", "https://example.com")
	request(t, a, bindPath, bindInput, 403, "X-Daybook", "")
	request(t, a, bindPath, `{"target":"group"}`, 400)
	request(t, a, bindPath, `{"appId":"123","secret":"fake-secret","target":"group","openid":"other"}`, 400)
	request(t, a, bindPath, bindInput, 503)
	request(t, a, "/api/settings", `{"action":"pair"}`, 200)
	a.local = false
	request(t, a, bindPath, bindInput, 401)
	request(t, a, bindPath, bindInput, 403, "Authorization", "Bearer "+a.pref("pair"))
}

func TestBindQQProbe(t *testing.T) {
	a := testApp(t)
	request(t, a, "/api/settings", `{"action":"connect","kind":"qq","config":{"appId":"123","secret":"old","target":"c2c","openid":"old-id"}}`, 200)
	original := func() string {
		var value string
		if err := a.db.QueryRow("SELECT config FROM channels WHERE kind='qq'").Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}()
	for _, mode := range []string{"success", "probeFailure", "expired", "badID"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			a.bindQQ = func(ctx context.Context, c notify.Config, ready func(string) error) (string, error) {
				if c.Target != "group" || c.AppID != "123" || c.Secret != "fake-secret" || c.OpenID != "" {
					t.Fatal("wrong credentials")
				}
				if err := ready("01234567"); err != nil {
					t.Fatal(err)
				}
				if mode == "expired" {
					return "", errors.New("绑定码已过期")
				}
				if mode == "badID" {
					return "../invalid", nil
				}
				return "new-group", nil
			}
			a.testSender = func(ctx context.Context, kind string, c notify.Config, text string) error {
				calls++
				if kind != "qq" || c.Target != "group" || c.OpenID != "new-group" || text != notify.TestMessage {
					t.Fatal("wrong test message")
				}
				if mode == "probeFailure" {
					return errors.New("fake-secret")
				}
				return nil
			}
			w := request(t, a, bindPath, bindInput, 200)
			body := w.Body.String()
			if !w.Flushed || !strings.HasPrefix(body, "{\"code\":\"01234567\"}\n") || strings.Contains(body, "fake-secret") || strings.Count(body, "\n") != 2 {
				t.Fatal("invalid reply")
			}
			if (mode == "success") != strings.Contains(body, `"openID":"new-group"`) || (mode != "success") != strings.Contains(body, `"error"`) {
				t.Fatalf("bad result for %s", mode)
			}
			if (mode == "success" || mode == "probeFailure") != (calls == 1) || calls > 1 {
				t.Fatal("unexpected test count")
			}
			var current string
			if err := a.db.QueryRow("SELECT config FROM channels WHERE kind='qq'").Scan(&current); err != nil || current != original {
				t.Fatal("saved channel changed without confirmation")
			}
		})
	}
}

func TestBindQQStream(t *testing.T) {
	a := testApp(t)
	done := make(chan struct{})
	a.bindQQ = func(ctx context.Context, c notify.Config, ready func(string) error) (string, error) {
		defer close(done)
		if err := ready("87654321"); err != nil {
			return "", err
		}
		<-ctx.Done()
		return "ignored", nil
	}
	a.testSender = func(context.Context, string, notify.Config, string) error { t.Error("test after abort"); return nil }
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+bindPath, strings.NewReader(bindInput))
	req.Header.Set("X-Daybook", "1")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var item struct{ Code string }
	if json.NewDecoder(resp.Body).Decode(&item) != nil || item.Code != "87654321" {
		t.Fatal("binding code not flushed")
	}
	request(t, a, bindPath, bindInput, 409)
	request(t, a, "/api/settings", `{"action":"test","kind":"qq"}`, 409)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("binding not canceled")
	}
}
