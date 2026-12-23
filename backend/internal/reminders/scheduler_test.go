package reminders

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/testutil"
	"daybook/backend/internal/webapi"
)

func testService(t testing.TB) *Service {
	t.Helper()
	return &Service{DB: testutil.Open(t)}
}
func request(t *testing.T, a *Service, path, body string, want int, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.Request(t, webapi.Guard(a.DB, true, a), path, body, want, headers...)
}

func TestDispatch(t *testing.T) {
	a := testService(t)
	if _, err := a.DB.Exec(`INSERT INTO channels VALUES ('wecom','{}'),('email','{}')`); err != nil {
		t.Fatal(err)
	}
	const day = "2024-02-29"
	now := time.Date(2024, 3, 1, 0, 3, 0, 0, time.Local)
	testutil.Save(t, a.DB, records.Record{Kind: "med", Date: day, Time: "23:59", Remind: true, Title: "私密药名"})
	testutil.Save(t, a.DB, records.Record{Kind: "task", Date: day, Time: "23:58", Remind: true, Title: "已完成", Done: true})
	testutil.Save(t, a.DB, records.Record{Kind: "task", Date: day, Time: "23:52", Remind: true, Title: "超出补发范围"})
	h := testutil.Save(t, a.DB, records.Record{Kind: "habit", Date: "2024-02-28", Time: "23:59", Remind: true, Title: "运动"})
	if err := records.Mark(a.DB, h.ID, day, true); err != nil {
		t.Fatal(err)
	}
	calls := map[string]int{}
	send := func(_ context.Context, channel string, _ notify.Config, text string) error {
		if strings.Contains(text, "私密药名") || !strings.Contains(text, "用药") {
			t.Fatalf("unexpected notification %q", text)
		}
		calls[channel]++
		if channel == "email" {
			return errors.New("mock failure")
		}
		return nil
	}
	for _, step := range []struct{ sec, count int }{{0, 1}, {20, 1}, {60, 2}, {179, 2}, {180, 3}, {480, 3}} {
		if err := a.Dispatch(now.Add(time.Duration(step.sec)*time.Second), send); err != nil {
			t.Fatal(err)
		}
		if calls["wecom"] != 1 || calls["email"] != step.count {
			t.Fatalf("at %ds got %v", step.sec, calls)
		}
	}
	settings, err := a.settings()
	if err != nil {
		t.Fatal(err)
	}
	status := settings["channels"].(map[string]string)
	if status["email"] != "failed" || status["wecom"] != "sent" {
		t.Fatalf("status %v", status)
	}
}

func TestDispatchRetryAfterCompletion(t *testing.T) {
	a := testService(t)
	if _, err := a.DB.Exec(`INSERT INTO channels VALUES ('feishu','{}')`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2024, 3, 1, 12, 0, 0, 0, time.Local)
	task := records.Record{Kind: "task", Date: "2024-03-01", Time: "12:00", Remind: true, Title: "午餐"}
	first := testutil.Save(t, a.DB, task)
	task.Title = "散步"
	testutil.Save(t, a.DB, task)
	attempts := 0
	send := func(_ context.Context, _ string, _ notify.Config, text string) error {
		attempts++
		if attempts <= 2 {
			return errors.New("mock failure")
		}
		if !strings.Contains(text, "散步") {
			t.Fatal("completed task retried")
		}
		return nil
	}
	if err := a.Dispatch(now, send); err != nil {
		t.Fatal(err)
	}
	if err := records.Mark(a.DB, first.ID, first.Date, true); err != nil {
		t.Fatal(err)
	}
	for _, delay := range []time.Duration{time.Minute, 5 * time.Minute} {
		if err := a.Dispatch(now.Add(delay), send); err != nil {
			t.Fatal(err)
		}
	}
	if attempts != 3 {
		t.Fatalf("expected two attempts and one retry, got %d calls", attempts)
	}
}

// 30 天共 10,000 条饮水记录，仅测量统计查询，不含数据生成和 HTTP 传输。
