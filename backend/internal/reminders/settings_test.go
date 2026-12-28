package reminders

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func TestQQReminder(t *testing.T) {
	a := testService(t)
	const uri = "/api/settings"
	request(t, a, uri, `{"action":"connect","kind":"qq","config":{"target":"group"}}`, 400)
	request(t, a, uri, `{"action":"connect","kind":"qq","config":{"appId":"123456","secret":"example-key","target":"group","openid":"example-group"}}`, 200)
	status := request(t, a, uri, "", 200).Body.String()
	if !strings.Contains(status, `"qq":"ready"`) || strings.Contains(status, "example-") {
		t.Fatal("unexpected QQ status or credentials exposed")
	}
	now := time.Date(2024, 3, 1, 12, 0, 0, 0, time.Local)
	testutil.Save(t, a.DB, records.Record{Kind: "task", Date: "2024-03-01", Time: "12:00", Remind: true, Title: "测试事项"})
	calls := 0
	send := func(_ context.Context, kind string, c notify.Config, msg string) error {
		if kind != "qq" || c.AppID != "123456" || c.Target != "group" || c.Secret != "example-key" || c.OpenID != "example-group" || msg != "日序提醒 | 12:00 待办 · 测试事项" {
			t.Fatal("unexpected QQ reminder or config")
		}
		calls++
		return nil
	}
	for range 2 {
		if err := a.Dispatch(now, send); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 || !strings.Contains(request(t, a, uri, "", 200).Body.String(), `"qq":"sent"`) {
		t.Fatal("QQ deduplication or status failed")
	}
	request(t, a, uri, `{"action":"disconnect","kind":"qq"}`, 200)
	if strings.Contains(request(t, a, uri, "", 200).Body.String(), `"qq"`) {
		t.Fatal("QQ channel still connected")
	}
}

func TestChannelConfig(t *testing.T) {
	a := testService(t)
	const uri = "/api/settings"
	request(t, a, uri, `{"action":"connect","kind":"feishu","config":{"url":"https://open.feishu.cn/open-apis/bot/v2/hook/testing-only","secret":"fake-key"}}`, 200)
	var raw string
	if e := a.DB.QueryRow("SELECT config FROM channels WHERE kind='feishu'").Scan(&raw); e != nil {
		t.Fatal(e)
	}
	if runtime.GOOS == "windows" && strings.Contains(raw, "fake-key") {
		t.Fatal("unprotected")
	}
	v, err := decodeChannel(raw)
	if err != nil || v.Secret != "fake-key" {
		t.Fatal("cannot load config", err)
	}
	response := request(t, a, uri, "", 200).Body.String()
	if strings.Contains(response, "fake-key") || strings.Contains(response, "testing-only") || !strings.Contains(response, "ready") {
		t.Fatal("unexpected credential exposure or status")
	}
	request(t, a, uri, `{"action":"disconnect","kind":"feishu"}`, 200)
	request(t, a, uri, `{"action":"goal","goal":0}`, 400)
	request(t, a, uri, `{"action":"goal","goal":2300}`, 200)
	if storage.Pref(a.DB, "goal") != "2300" {
		t.Fatal("goal not persisted")
	}
	var version int
	if err := a.DB.QueryRow("SELECT version FROM health_metrics WHERE code='water'").Scan(&version); err != nil || version != 2 {
		t.Fatal("饮水目标未同步版本", version, err)
	}
	if _, err := a.DB.Exec(`CREATE TRIGGER reject_goal BEFORE UPDATE ON health_metrics
		WHEN NEW.code='water' BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	request(t, a, uri, `{"action":"goal","goal":2100}`, 400)
	if storage.Pref(a.DB, "goal") != "2300" {
		t.Fatal("版本写入失败时饮水目标必须回滚")
	}
}
