package reminders

import (
	"encoding/json"
	"strings"
	"testing"

	"daybook/backend/internal/storage"
)

func TestSettingsGuardedWrites(t *testing.T) {
	t.Run("stale-instance", func(t *testing.T) {
		a := testService(t)
		for endpoint, body := range map[string]string{
			settingsEndpoint: `{"action":"goal","goal":2350,"instance":"old"}`,
			assistantPath:    `{"clear":true,"instance":"old"}`,
			bindPath:         `{"assistant":true,"target":"c2c","instance":"old"}`,
		} {
			if !strings.Contains(request(t, a, endpoint, body, 409).Body.String(), "INSTANCE_CONFLICT") {
				t.Fatal("未区分实例冲突")
			}
		}
		if storage.Pref(a.DB, "goal") != "2000" {
			t.Fatal("跨实例目标被写入")
		}
	})
	t.Run("concurrent-goal", func(t *testing.T) {
		a := testService(t)
		request(t, a, settingsEndpoint, `{"action":"goal","goal":2600}`, 200)
		request(t, a, settingsEndpoint, `{"action":"goal","goal":2400,"expectedGoal":2000}`, 409)
		if storage.Pref(a.DB, "goal") != "2600" {
			t.Fatal("旧目标覆盖新值")
		}
		request(t, a, settingsEndpoint, `{"action":"goal","goal":2400,"expectedGoal":2600}`, 200)
	})
	for _, key := range []string{"goal", "feed", "pair"} {
		t.Run("missing-"+key, func(t *testing.T) {
			a := testService(t)
			if _, err := a.DB.Exec("DELETE FROM prefs WHERE key=?", key); err != nil {
				t.Fatal(err)
			}
			request(t, a, settingsEndpoint, `{"action":"`+key+`","goal":2300}`, 400)
		})
	}
	t.Run("water-version-rollback", func(t *testing.T) {
		a := testService(t)
		if _, err := a.DB.Exec(`CREATE TEMP TRIGGER skip_water BEFORE UPDATE ON health_metrics BEGIN SELECT RAISE(IGNORE); END`); err != nil {
			t.Fatal(err)
		}
		request(t, a, settingsEndpoint, `{"action":"goal","goal":2300}`, 400)
		if storage.Pref(a.DB, "goal") != "2000" {
			t.Fatal("版本写入失败没有回滚")
		}
	})
	t.Run("concurrent-settings", func(t *testing.T) {
		a := testService(t)
		snapshot := func() map[string]string {
			var status struct{ Revisions map[string]string }
			if json.Unmarshal(request(t, a, settingsEndpoint, "", 200).Body.Bytes(), &status) != nil || status.Revisions == nil {
				t.Fatal("缺少配置版本")
			}
			return status.Revisions
		}
		const connect = `{"action":"connect","kind":"feishu","config":{"url":"https://open.feishu.cn/open-apis/bot/v2/hook/test-id"}}`
		request(t, a, settingsEndpoint, connect, 200)
		rev := snapshot()
		request(t, a, settingsEndpoint, `{"action":"test","kind":"feishu","revision":""}`, 409)
		request(t, a, settingsEndpoint, `{"action":"disconnect","kind":"pair"}`, 400)
		request(t, a, settingsEndpoint, `{"action":"pause","kind":"feishu"}`, 200)
		request(t, a, settingsEndpoint, `{"action":"disconnect","kind":"feishu","revision":"`+rev["channel.feishu"]+`"}`, 409)
		if storage.Pref(a.DB, pausePrefix+"feishu") != "1" {
			t.Fatal("旧页面断开了新渠道")
		}
		for _, key := range []string{"pair", "feed"} {
			body := `{"action":"` + key + `","revision":"` + rev[key] + `"}`
			request(t, a, settingsEndpoint, body, 200)
			after := storage.Pref(a.DB, key)
			request(t, a, settingsEndpoint, body, 409)
			if after == "" || after != storage.Pref(a.DB, key) {
				t.Fatal("重放轮换导致前次凭据失效")
			}
		}
		request(t, a, assistantPath, assistantSetup, 200)
		request(t, a, assistantPath, `{"clear":true,"revision":"`+rev["channel.qq"]+`"}`, 409)
		checkAssistantState(t, a, true, false)
	})
}
