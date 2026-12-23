package reminders

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/testutil"
)

type deliveryTransport func(*http.Request) (*http.Response, error)

func (f deliveryTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestScheduledQQFailureDetail(t *testing.T) {
	a := testService(t)
	request(t, a, "/api/settings", `{"action":"connect","kind":"qq","config":{"appId":"998877","secret":"private-key","target":"c2c","openid":"private-owner"}}`, 200)
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.Local)
	testutil.Save(t, a.DB, records.Record{Kind: "task", Title: "测试", Date: now.Format(time.DateOnly), Time: "09:00", Remind: true})
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	calls := 0
	http.DefaultTransport = deliveryTransport(func(req *http.Request) (*http.Response, error) {
		defer req.Body.Close()
		calls++
		body := `{"access_token":"private-token"}`
		status := 200
		switch req.URL.Path {
		case "/app/getAppAccessToken":
		case "/v2/users/private-owner/messages":
			body = `{"code":112233,"message":"private-platform-response"}`
			status = 403
		default:
			return nil, errors.New("unexpected fake request")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if err := a.Dispatch(now, notify.Send); err != nil {
		t.Fatal(err)
	}
	info := deliveryStatus(t, a, "queued")
	if calls != 2 || info.Reason != "QQ 消息发送失败 · HTTP 403，QQ 错误码 112233" {
		t.Fatal(calls, info)
	}
	a.testSender = notify.Send
	probe := request(t, a, "/api/settings", `{"action":"test","kind":"qq"}`, 502)
	if !strings.Contains(probe.Body.String(), info.Reason) || strings.Contains(probe.Body.String(), "private-") {
		t.Fatal("测试投递未正确脱敏")
	}
	if after := deliveryStatus(t, a, "queued"); after != info {
		t.Fatal("手动测试影响了定时状态")
	}
}

func deliveryStatus(t *testing.T, a *Service, want string) deliveryInfo {
	t.Helper()
	var response struct {
		Channels   map[string]string
		Deliveries map[string]deliveryInfo
	}
	w := request(t, a, "/api/settings", "", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Channels["qq"] != want {
		t.Fatalf("want %s, got %s", want, response.Channels["qq"])
	}
	return response.Deliveries["qq"]
}

func TestDeliveryStatusAfterChangingTime(t *testing.T) {
	a := testService(t)
	now := time.Date(2026, 12, 22, 23, 52, 0, 0, time.Local)
	day := now.Format(time.DateOnly)
	countdown := testutil.Save(t, a.DB, records.Record{Kind: "count", Title: "倒数日", Date: day, Time: "01:23", Remind: true})
	task := testutil.Save(t, a.DB, records.Record{Kind: "task", Title: "提前完成", Date: day, Time: "23:52", Remind: true, Done: true})
	if _, err := a.DB.Exec(`INSERT INTO channels VALUES('qq','{}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(`INSERT INTO deliveries(record,date,time,channel,state,attempts) VALUES
 (?1,?3,'01:20','qq','queued',1),(?1,?3,'01:23','qq','failed',3),(?2,?3,'01:25','qq','queued',2)`, countdown.ID, task.ID, day); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		info := deliveryStatus(t, a, "failed")
		if info.Planned != day+" 01:23" || info.Attempts != 3 || info.Reason != "" {
			t.Fatal("旧记录误报", info)
		}
		if err := a.Dispatch(now, func(context.Context, string, notify.Config, string) error {
			t.Fatal("改期或已完成的事项不应发送")
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	var retired, total int
	if err := a.DB.QueryRow("SELECT sum(state='cancelled'),count(*) FROM deliveries").Scan(&retired, &total); err != nil || retired != 2 || total != 3 {
		t.Fatal(retired, total, err)
	}
}

func TestDeliveryStatusPausedAndRetried(t *testing.T) {
	a := testService(t)
	if _, err := a.DB.Exec("INSERT INTO channels VALUES('qq','{}')"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.Local)
	task := testutil.Save(t, a.DB, records.Record{Kind: "task", Title: "复习", Date: now.Format(time.DateOnly), Time: "09:00", Remind: true})
	calls := 0
	send := func(context.Context, string, notify.Config, string) error {
		calls++
		if calls == 1 {
			return errors.New("untrusted/platform-response-123")
		}
		return nil
	}
	if err := a.Dispatch(now, send); err != nil {
		t.Fatal(err)
	}
	info := deliveryStatus(t, a, "queued")
	if info.Attempts != 1 || !strings.Contains(info.Reason, "QQ") || strings.Contains(info.Reason, "untrusted") {
		t.Fatal(info)
	}
	if err := records.Mark(a.DB, task.ID, task.Date, true); err != nil {
		t.Fatal(err)
	}
	if err := a.Dispatch(now.Add(time.Minute), send); err != nil {
		t.Fatal(err)
	}
	if info := deliveryStatus(t, a, "ready"); info.Planned != "" {
		t.Fatal(info)
	}
	if err := records.Mark(a.DB, task.ID, task.Date, false); err != nil {
		t.Fatal(err)
	}
	if err := a.Dispatch(now.Add(2*time.Minute), send); err != nil {
		t.Fatal(err)
	}
	if info := deliveryStatus(t, a, "sent"); info.Attempts != 2 || info.Reason != "" || calls != 2 {
		t.Fatal(info, calls)
	}
	var n int
	if err := a.DB.QueryRow("SELECT count(*) FROM prefs WHERE key LIKE 'delivery.error.%'").Scan(&n); err != nil || n != 0 {
		t.Fatal("重试成功后残留旧错误", n, err)
	}
}

func TestDeliveryFailurePersisted(t *testing.T) {
	a := testService(t)
	if _, err := a.DB.Exec("INSERT INTO channels VALUES('qq','{}')"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.Local)
	testutil.Save(t, a.DB, records.Record{Kind: "task", Title: "复习", Date: now.Format(time.DateOnly), Time: "09:00", Remind: true})
	for _, delay := range []int{0, 1, 3} {
		err := a.Dispatch(now.Add(time.Duration(delay)*time.Minute), func(context.Context, string, notify.Config, string) error { return context.DeadlineExceeded })
		if err != nil {
			t.Fatal(err)
		}
	}
	restored := &Service{DB: a.DB}
	info := deliveryStatus(t, restored, "failed")
	if info.Attempts != 3 || !strings.Contains(info.Reason, "超时") {
		t.Fatal(info)
	}
}
