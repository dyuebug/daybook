package reminders

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/jobs"
	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/tasks"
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
	testutil.Save(t, a.DB, records.Record{Kind: "task", Date: day, Time: "23:59", Remind: true, Title: "测试任务"})
	testutil.Save(t, a.DB, records.Record{Kind: "med", Date: day, Time: "23:59", Remind: true, Title: "私密药名"})
	testutil.Save(t, a.DB, records.Record{Kind: "task", Date: day, Time: "23:58", Remind: true, Title: "已完成", Done: true})
	testutil.Save(t, a.DB, records.Record{Kind: "task", Date: day, Time: "23:52", Remind: true, Title: "超出补发范围"})
	h := testutil.Save(t, a.DB, records.Record{Kind: "habit", Date: "2024-02-28", Time: "23:59", Remind: true, Title: "运动"})
	if err := records.Mark(a.DB, h.ID, day, true); err != nil {
		t.Fatal(err)
	}
	calls := map[string]int{}
	send := func(_ context.Context, channel string, _ notify.Config, text string) error {
		if strings.Contains(text, "私密药名") || !strings.Contains(text, "测试任务") {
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

func TestRunStopsBeforeNextDelivery(t *testing.T) {
	a := testService(t)
	if _, err := a.DB.Exec(`INSERT INTO channels VALUES ('wecom','{}'),('email','{}')`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	testutil.Save(t, a.DB, records.Record{Kind: "task", Date: now.Format(time.DateOnly), Time: now.Format("15:04"), Remind: true, Title: "测试"})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	registry := jobs.NewRegistry()
	calls := 0
	a.Run(ctx, func(_ context.Context, _ string, _ notify.Config, _ string) error {
		calls++
		cancel()
		return nil
	}, registry)
	if calls != 1 || !registry.Records.Snapshot().Stopped || !registry.Calendar.Snapshot().Stopped {
		t.Fatalf("停服前后累计发送 %d 次", calls)
	}
	var sent, queued int
	err := a.DB.QueryRow("SELECT sum(state='sent' AND attempts=1),sum(state='queued' AND attempts=0) FROM deliveries").Scan(&sent, &queued)
	if err != nil || sent != 1 || queued != 1 {
		t.Fatal(sent, queued, err)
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

func TestTaskRetryAfterTimezoneChanges(t *testing.T) {
	a := testService(t)
	if _, err := a.DB.Exec("INSERT INTO channels VALUES ('wecom','{}')"); err != nil {
		t.Fatal(err)
	}
	if err := tasks.SetTimezone(a.DB, "UTC"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	testutil.Save(t, a.DB, records.Record{Kind: "task", Title: "跨区重试", Date: "2026-03-01", Time: "12:00", Remind: true})
	calls := 0
	send := func(context.Context, string, notify.Config, string) error {
		calls++
		if calls == 1 {
			return errors.New("首次失败")
		}
		return nil
	}
	for _, step := range []struct {
		zone      string
		sec, want int
	}{
		{"UTC", 0, 1}, {"UTC", 40, 1}, {"America/Los_Angeles", 60, 1},
		{"UTC", 80, 2}, {"UTC", 100, 2},
	} {
		if err := tasks.SetTimezone(a.DB, step.zone); err != nil {
			t.Fatal(err)
		}
		if err := a.Dispatch(now.Add(time.Duration(step.sec)*time.Second), send); err != nil || calls != step.want {
			t.Fatalf("第 %d 秒 %s，已发送 %d 次，预期 %d 次，err=%v", step.sec, step.zone, calls, step.want, err)
		}
	}
}

func TestFutureTaskBatchDoesNotBlockCountdown(t *testing.T) {
	a := testService(t)
	if err := tasks.SetTimezone(a.DB, "America/Los_Angeles"); err != nil {
		t.Fatal(err)
	}
	// 这批任务原本已入队，切换时区后要等到 UTC 20:00 才能发。
	if _, err := a.DB.Exec(`INSERT INTO channels VALUES ('wecom','{}');
	 WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<32)
	 INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
	 SELECT 'task','改区','2026-03-01','12:00','','',0,0,0,0,1,1 FROM seq;
	 INSERT INTO deliveries(record,date,time,channel,state)
	 SELECT id,date,time,'wecom','queued' FROM records WHERE kind='task'`); err != nil {
		t.Fatal(err)
	}
	old := time.Local
	time.Local = time.UTC
	defer func() { time.Local = old }()
	now := time.Date(2026, 3, 1, 12, 1, 0, 0, time.UTC)
	testutil.Save(t, a.DB, records.Record{Kind: "count", Title: "纪念日", Date: "2026-03-01", Time: "12:01", Remind: true})
	var sent []string
	err := a.Dispatch(now, func(_ context.Context, _ string, _ notify.Config, text string) error {
		sent = append(sent, text)
		return nil
	})
	if err != nil || len(sent) != 1 || !strings.Contains(sent[0], "纪念日") {
		t.Fatalf("未到期的待办影响了倒数日提醒: %v, %v", sent, err)
	}
}
