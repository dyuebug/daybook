package reminders

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

const settingsEndpoint = "/api/settings"

func TestChannelSignatureAndPause(t *testing.T) {
	a := testService(t)
	send := func(body string, code int) { t.Helper(); request(t, a, settingsEndpoint, body, code) }
	const feishu = `{"action":"connect","kind":"feishu","config":{"url":"https://open.feishu.cn/open-apis/bot/v2/hook/test-id","secret":"mock-signature"}}`
	const pause = `{"action":"pause","kind":"feishu"}`
	send(pause, 400)
	send(`{"action":"pause","kind":"wechat"}`, 400)
	send(`{"action":"pause","kind":"other"}`, 400)
	send(feishu, 200)
	send(pause, 200)
	send(pause, 200)
	blank := strings.Replace(feishu, "mock-signature", "", 1)
	send(blank, 200)
	send(strings.Replace(blank, "test-id", "other-id", 1), 400)
	send(strings.Replace(feishu, `"config":`, `"clearSignature":true,"config":`, 1), 400)
	info := request(t, a, settingsEndpoint, "", 200).Body.String()
	var got struct{ Paused, Signed map[string]bool }
	if err := json.Unmarshal([]byte(info), &got); err != nil || !got.Paused["feishu"] || !got.Signed["feishu"] ||
		strings.Contains(info, "test-id") || strings.Contains(info, "mock-signature") {
		t.Fatal("渠道状态错误或泄露凭据")
	}
	check := func(want string) {
		t.Helper()
		var raw string
		if err := a.DB.QueryRow("SELECT config FROM channels WHERE kind='feishu'").Scan(&raw); err != nil {
			t.Fatal(err)
		}
		c, err := decodeChannel(raw)
		if err != nil || c.Secret != want || !strings.HasSuffix(c.URL, "test-id") {
			t.Fatal("配置保留失败")
		}
	}
	check("mock-signature")
	manual := 0
	a.testSender = func(_ context.Context, _ string, c notify.Config, text string) error {
		if c.Secret != "mock-signature" || text != notify.TestMessage {
			t.Fatal("手动测试使用错误配置")
		}
		manual++
		return nil
	}
	send(`{"action":"test","kind":"feishu"}`, 200)
	if manual != 1 {
		t.Fatal("暂停不应禁止手动测试")
	}
	send(strings.Replace(blank, `"config":`, `"clearSignature":true,"config":`, 1), 200)
	check("")
	if _, err := a.DB.Exec(`CREATE TRIGGER deny_unpause BEFORE DELETE ON prefs WHEN OLD.key='reminders.paused.feishu' BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	const disconnect = `{"action":"disconnect","kind":"feishu"}`
	send(disconnect, 400)
	check("")
	if _, err := a.DB.Exec("DROP TRIGGER deny_unpause"); err != nil {
		t.Fatal(err)
	}
	send(disconnect, 200)
	if storage.Pref(a.DB, pausePrefix+"feishu") != "" {
		t.Fatal("断开时未清除暂停状态")
	}
}

func TestPauseDuringDelivery(t *testing.T) {
	a := testService(t)
	milestoneExec(t, a, "INSERT INTO channels VALUES ('qq','{}')")
	at := time.Date(2025, 2, 28, 9, 2, 0, 0, time.Local)
	for _, clock := range []string{"09:00", "09:01"} {
		testutil.Save(t, a.DB, records.Record{Kind: "task", Title: "提醒", Remind: true, Time: clock, Date: at.Format(time.DateOnly)})
	}
	n := 0
	send := func(_ context.Context, _ string, _ notify.Config, _ string) error {
		n++
		if n == 1 {
			request(t, a, settingsEndpoint, `{"action":"pause","kind":"qq"}`, 200)
			return errors.New("模拟失败")
		}
		return nil
	}
	run := func(delta int, want int) {
		t.Helper()
		if err := a.Dispatch(at.Add(time.Duration(delta)*time.Minute), send); err != nil || n != want {
			t.Fatal(err, n, want)
		}
	}
	run(0, 1)
	// 暂停跨服务对象生效，原队列及新到达的里程碑都不能投递。
	a = New(a.DB)
	event := testutil.Save(t, a.DB, records.Record{Kind: "count", Date: "2024-02-29", Title: "纪念日"})
	milestoneExec(t, a, "INSERT INTO prefs VALUES(?,?)", records.MilestonePrefix+strconv.FormatInt(event.ID, 10), `{"enabled":true,"days":[365],"annual":true,"mode":"elapsed","remind":true,"time":"09:02"}`)
	run(1, 1)
	var rows int
	if err := a.DB.QueryRow("SELECT COUNT(*) FROM deliveries").Scan(&rows); err != nil || rows != 2 {
		t.Fatal(err, rows)
	}
	request(t, a, settingsEndpoint, `{"action":"resume","kind":"qq"}`, 200)
	run(2, 4)
	run(3, 4)
}

func TestPauseCalendarQueue(t *testing.T) {
	a, _, _, at := reminderFixture(t, false, calendar.ReminderRule{Unit: "minute", Channel: "wecom"}, calendar.ReminderRule{Unit: "minute", Channel: "email"})
	pause := func(kind string) {
		t.Helper()
		request(t, a, settingsEndpoint, `{"action":"pause","kind":"`+kind+`"}`, 200)
	}
	pause("wecom")
	if err := a.enqueueCalendar(t.Context(), at); err != nil {
		t.Fatal(err)
	}
	var row int64
	var kind string
	if err := a.DB.QueryRow("SELECT rowid,channel FROM calendar_deliveries").Scan(&row, &kind); err != nil || kind != "email" {
		t.Fatal(err, kind)
	}
	pause("email")
	if claim, err := a.claimCalendar(row, at); err != nil || claim.lease != "" {
		t.Fatal("暂停后领取了已入队日历提醒", err)
	}
	request(t, a, settingsEndpoint, `{"action":"resume","kind":"wecom"}`, 200)
	counts := map[string]int{}
	run := func() {
		t.Helper()
		if err := a.Dispatch(at, func(_ context.Context, k string, _ notify.Config, _ string) error { counts[k]++; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if counts["wecom"] != 1 || counts["email"] != 0 {
		t.Fatal(counts)
	}
	request(t, a, settingsEndpoint, `{"action":"resume","kind":"email"}`, 200)
	run()
	run()
	if counts["wecom"] != 1 || counts["email"] != 1 {
		t.Fatal(counts)
	}
}
