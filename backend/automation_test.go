package backend

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func TestAutomationAPI(t *testing.T) {
	a := testApp(t)
	path := "/api/automation"
	instance := storage.Pref(a.db, "tasks.instance")
	testutil.Request(t, newApp(a.db, false).routes(), path, "", 403, "Authorization", "Bearer "+storage.Pref(a.db, "pair"))
	r := automationRule{Template: "drink", Enabled: true, Time: "08:15", Zone: "UTC", Channel: "local"}
	request := func(in automationInput, status int) string {
		t.Helper()
		body, _ := json.Marshal(in)
		return testutil.Request(t, a.routes(), path, string(body), status).Body.String()
	}
	in := automationInput{Action: "test", Instance: instance, Rule: r}
	if !strings.Contains(request(in, 200), "2000") {
		t.Fatal("未预览实际饮水目标")
	}
	if history, err := a.automationHistory(t.Context()); err != nil || len(history) != 0 {
		t.Fatal(history, err)
	}
	in.Rule.Time = "25:60"
	request(in, 400)
	in.Rule = r
	in.Action = "save"
	in.RequestID = "new-rule"
	in.Instance = "wrong"
	request(in, 409)
	in.Instance = instance
	in.Rule.Channel = "wechat"
	request(in, 403)
	in.Rule = r
	request(in, 200)
	request(in, 200)
	rules, err := a.automationRules(t.Context(), true)
	if err != nil || len(rules) != 1 || rules[0].Version != 1 {
		t.Fatal(rules, err)
	}
	create := in
	in.Rule = rules[0]
	in.Rule.Enabled = false
	request(in, 200)
	in.Rule.Enabled = true
	request(in, 409)
	in.Action = "delete"
	in.Rule.Version = 2
	request(in, 200)
	request(create, 409)
	if rules, err = a.automationRules(t.Context(), false); err != nil || len(rules) != 0 {
		t.Fatal(rules, err)
	}
}

func TestAutomationDiagnosticsAndStop(t *testing.T) {
	a := testApp(t)
	noticeSQL(t, a, "INSERT INTO automation_rules VALUES('bad-config',1,1,'invalid',0,'')")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := make(chan struct{})
	go func() { defer close(stopped); a.runAutomation(ctx) }()
	deadline := time.Now().Add(4 * time.Second)
	for a.jobs.Automation.Snapshot().LastFailure == nil {
		if time.Now().After(deadline) {
			t.Fatal("调度器未报告异常")
		}
		time.Sleep(time.Millisecond)
	}
	items := getNotifications(t, a, "")
	if len(items) != 1 || items[0].Title != "自动化规则异常" || !items[0].Pending {
		t.Fatal(items)
	}
	cancel()
	select {
	case <-stopped:
		if !a.jobs.Automation.Snapshot().Stopped {
			t.Fatal("调度器未停止")
		}
	case <-time.After(time.Second):
		t.Fatal("停止超时")
	}
}

func TestAutomationTemplates(t *testing.T) {
	a := testApp(t)
	now := time.Date(2028, 2, 27, 12, 0, 0, 0, time.UTC)
	day := now.Format(time.DateOnly)
	if err := finance.Init(a.db); err != nil {
		t.Fatal(err)
	}
	testutil.Save(t, a.db, Record{Kind: "task", Date: day, Title: "今日任务"})
	testutil.Save(t, a.db, Record{Kind: "habit", Date: day, Title: "散步"})
	count := testutil.Save(t, a.db, Record{Kind: "count", Date: day, Title: "周年"})
	if _, err := a.db.Exec("UPDATE countdown_meta SET pinned=1 WHERE record_id=?", count.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`INSERT INTO finance_schedules(info) VALUES('{"subscription":{"status":"active"},"next":"2028-02-27"}')`); err != nil {
		t.Fatal(err)
	}
	local, _ := calendarClients(t, a)
	event := calendarDay("automation-meeting", local.request("calendars", nil, 200)["defaultCalendarId"].(string))
	event["title"] = "重要会议 合成正文"
	local.create("events/create", event)
	a.jobs.Backup.Finish(now, errors.New("private"))
	want := map[string]string{"morning": "1 项未完成", "evening": "0 分钟", "weekly": "上周", "monthly": "2028-01", "tasks": "1 项任务", "drink": "2000", "habit": "1 项习惯", "meeting": "1 场", "subscription": "1 项订阅", "countdown": "1 项重要", "backup": "备份失败"}
	if len(automationTemplates) != len(want) {
		t.Fatal("模板数量不符")
	}
	for _, spec := range automationTemplates {
		msg, err := a.automationMessage(t.Context(), automationRule{Template: spec.ID, Zone: "UTC"}, now)
		if err != nil || !strings.Contains(msg, want[spec.ID]) || strings.Contains(msg, "合成正文") || strings.Contains(msg, "private") {
			t.Errorf("%s: %s %v", spec.ID, msg, err)
		}
	}
}

func TestAutomationClock(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	r := automationRule{Template: "drink", Time: "02:30"}
	if day, state := r.due(time.Date(2026, 3, 8, 3, 0, 0, 0, loc)); day != "2026-03-08" || state != "expired" {
		t.Fatal(day, state)
	}
	r.Time = "01:30"
	for _, hour := range []int{5, 6} {
		if day, state := r.due(time.Date(2026, 11, 1, hour, 31, 0, 0, time.UTC).In(loc)); day != "2026-11-01" || state != "" {
			t.Fatal(day, state)
		}
	}
	r.QuietStart, r.QuietEnd = "22:00", "06:30"
	now := time.Date(2026, 11, 1, 6, 31, 0, 0, time.UTC).In(loc)
	if _, state := r.due(now); state != "cancelled" {
		t.Fatal(state)
	}
	r.End = "2026-10-31"
	if day, _ := r.due(now); day != "" {
		t.Fatal(day)
	}
	r.End = ""
	r.Template = "weekly"
	if day, _ := r.due(now); day != "" {
		t.Fatal(day)
	}
}

func TestAutomationLocalPrivacyAndRestart(t *testing.T) {
	a := testApp(t)
	if err := finance.Init(a.db); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2028, 3, 1, 10, 0, 0, 0, time.UTC)
	r := automationRule{Template: "monthly", Channel: "local", Zone: "UTC", Time: "10:00", Enabled: true}
	in := automationInput{Instance: storage.Pref(a.db, "tasks.instance"), RequestID: "month-check", Action: "save", Rule: r}
	if status, problem := a.saveAutomation(t.Context(), in, now); status != 0 {
		t.Fatal(problem)
	}
	clock := func() time.Time { return now }
	for range 2 {
		a = newApp(a.db, true)
		if err := a.automationTick(t.Context(), clock, nil); err != nil {
			t.Fatal(err)
		}
	}
	history, err := a.automationHistory(t.Context())
	if err != nil || len(history) != 1 || history[0].State != "sent" || !strings.Contains(history[0].Message, "2028-02") {
		t.Fatal(history, err)
	}
	if _, err = a.db.Exec(`UPDATE finance_books SET settings=json_set(settings,'$.privacy',json('true'))`); err != nil {
		t.Fatal(err)
	}
	history, err = a.automationHistory(t.Context())
	if err != nil || len(history) != 1 || !strings.Contains(history[0].Message, "隐藏") {
		t.Fatal(history, err)
	}
	if v := automationRevision("first"); v == "" || v == automationRevision("second") || v == "first" {
		t.Fatal("未绑定授权代次")
	}
}

func fixtureAutomation(t *testing.T) (*App, time.Time) {
	t.Helper()
	a := testApp(t)
	now := time.Date(2026, 11, 1, 8, 15, 0, 0, time.UTC)
	r := automationRule{ID: "automation-fixture", Version: 1, Template: "drink", Enabled: true, Time: "08:15", Zone: "UTC", Channel: "wechat", Sensitive: true}
	raw, _ := json.Marshal(r)
	if _, err := a.db.Exec("INSERT INTO automation_rules VALUES(?,1,1,?,0,'mock')", r.ID, string(raw)); err != nil {
		t.Fatal(err)
	}
	return a, now
}

func TestAutomationDelivery(t *testing.T) {
	a, now := fixtureAutomation(t)
	clock := func() time.Time { return now }
	var sent atomic.Int32
	send := func(ctx context.Context, instance, binding string, grants []string, at time.Time, message string) (string, string) {
		if _, ok := ctx.Deadline(); !ok || instance == "" || binding != "mock" || grants[0] != "drink" || !strings.Contains(message, "2000") {
			t.Error("未核对业务参数或超时")
		}
		if err := a.db.PingContext(ctx); err != nil {
			t.Error("发送期间数据库被占用", err)
		}
		if sent.Add(1) == 1 {
			return "failed", "明确未发送"
		}
		return "unknown", "模拟回复丢失"
	}
	tick := func() {
		if err := a.automationTick(t.Context(), clock, send); err != nil {
			t.Error(err)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); tick() }()
	}
	wg.Wait()
	if sent.Load() != 1 {
		t.Fatal(sent.Load())
	}
	checkRetry := func(want int64) {
		t.Helper()
		w := testutil.Request(t, a.routes(), "/api/automation", "", 200)
		var view struct {
			History []struct {
				NextAt int64 `json:"nextAt"`
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || len(view.History) != 1 || view.History[0].NextAt != want {
			t.Fatalf("重试时间应为 %d，实际 %v，错误 %v", want, view.History, err)
		}
	}
	checkRetry(now.Add(time.Minute).Unix())
	now = now.Add(time.Minute)
	tick()
	checkRetry(0)
	now = now.Add(time.Hour)
	tick()
	a = newApp(a.db, true)
	if err := a.recoverAutomation(t.Context()); err != nil {
		t.Fatal(err)
	}
	tick()
	history, err := a.automationHistory(t.Context())
	if err != nil || len(history) != 1 || history[0].State != "unknown" || history[0].Attempts != 2 || sent.Load() != 2 {
		t.Fatal(history, err, sent.Load())
	}
	if _, err = a.db.Exec("UPDATE automation_runs SET state='sending'"); err != nil {
		t.Fatal(err)
	}
	if err = a.recoverAutomation(t.Context()); err != nil {
		t.Fatal(err)
	}
	tick()
	if sent.Load() != 2 {
		t.Fatal("重启重发")
	}
}

func TestAutomationReviewSensitiveTemplates(t *testing.T) {
	a := testApp(t)
	instance := storage.Pref(a.db, "tasks.instance")
	for _, name := range []string{"drink", "monthly", "subscription"} {
		r := automationRule{Template: name, Channel: "wechat", Enabled: true, Time: "08:15", Zone: "UTC"}
		if !r.sensitive() {
			t.Fatal("缺少单独授权要求", name)
		}
		in := automationInput{Instance: instance, RequestID: "review-" + name, Rule: r, Action: "save", AuthorizeWechat: true}
		data, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		testutil.Request(t, a.routes(), "/api/automation", string(data), 403)
	}
	if rules, err := a.automationRules(t.Context(), false); err != nil || len(rules) != 0 {
		t.Fatal("拒绝后不得留存规则", rules, err)
	}
}

func TestAutomationReviewTimeout(t *testing.T) {
	a, now := fixtureAutomation(t)
	calls := 0
	send := func(ctx context.Context, _, _ string, _ []string, _ time.Time, _ string) (string, string) {
		calls++
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 10*time.Second {
			t.Fatal("未限制发送时长")
		}
		<-ctx.Done()
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Fatal(ctx.Err())
		}
		return "unknown", "超时"
	}
	for _, delta := range []time.Duration{0, time.Hour} {
		if err := a.automationTick(t.Context(), func() time.Time { return now.Add(delta) }, send); err != nil {
			t.Fatal(err)
		}
	}
	h, err := a.automationHistory(t.Context())
	if err != nil || calls != 1 || len(h) != 1 || h[0].State != "unknown" || h[0].NextAt != 0 {
		t.Fatal(err, calls, h)
	}
}

func TestAutomationCancelInFlight(t *testing.T) {
	a, now := fixtureAutomation(t)
	ready := make(chan struct{})
	done := make(chan error, 1)
	send := func(ctx context.Context, _, _ string, _ []string, _ time.Time, _ string) (string, string) {
		close(ready)
		<-ctx.Done()
		if ctx.Err() != context.Canceled {
			t.Error("停用未及时取消")
		}
		return "unknown", "发送中断"
	}
	go func() { done <- a.automationTick(t.Context(), func() time.Time { return now }, send) }()
	select {
	case <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("发送未启动")
	}
	rules, err := a.automationRules(t.Context(), true)
	if err != nil || len(rules) != 1 {
		t.Fatal(rules, err)
	}
	r := rules[0]
	r.Enabled = false
	if code, problem := a.saveAutomation(t.Context(), automationInput{Action: "save", Rule: r}, now); code != 0 {
		t.Fatal(problem)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	history, err := a.automationHistory(t.Context())
	if err != nil || len(history) != 1 || history[0].State != "unknown" {
		t.Fatal(history, err)
	}
}

func TestAutomationRetryBoundaries(t *testing.T) {
	a, now := fixtureAutomation(t)
	clock := func() time.Time { return now }
	calls := 0
	send := func(context.Context, string, string, []string, time.Time, string) (string, string) {
		calls++
		return "failed", "模拟明确未发送"
	}
	tick := func() {
		t.Helper()
		if err := a.automationTick(t.Context(), clock, send); err != nil {
			t.Fatal(err)
		}
	}
	for range 4 {
		tick()
		now = now.Add(3 * time.Minute)
	}
	if calls != 3 {
		t.Fatalf("明确失败仅允许三次尝试，实际 %d", calls)
	}
	now = now.AddDate(0, 0, 1)
	tick()
	now = now.Add(18 * time.Hour)
	tick()
	h, err := a.automationHistory(t.Context())
	if err != nil || len(h) != 2 || h[0].State != "expired" || calls != 4 {
		t.Fatal(h, err, calls)
	}
	if _, err = a.db.Exec(`UPDATE automation_rules SET config=json_set(config,'$.sensitive',json('false'))`); err != nil {
		t.Fatal(err)
	}
	now = now.Add(7 * time.Hour)
	tick()
	h, err = a.automationHistory(t.Context())
	if err != nil || len(h) != 3 || h[0].State != "cancelled" || calls != 4 {
		t.Fatal(h, err, calls)
	}
}

func TestAutomationSummaryCalendarBoundaries(t *testing.T) {
	a := testApp(t)
	// 圣保罗 2018-11-04 当地 23:59 后直接到 01:00。跨日片段各占一分钟。
	const zone = "America/Sao_Paulo"
	boundary := time.Date(2018, 11, 4, 3, 0, 0, 0, time.UTC)
	for _, offset := range []time.Duration{-time.Minute, time.Minute, 24 * time.Hour} {
		task := testutil.Save(t, a.db, Record{Kind: "task", Date: "2018-11-04", Title: "合成任务"})
		noticeSQL(t, a, "UPDATE task_meta SET status='done',completed_at=? WHERE record_id=?", boundary.Add(offset).Unix(), task.ID)
	}
	noticeSQL(t, a, `INSERT INTO focus_sessions(id,mode,planned,started_at,elapsed,ended_at,state)
 VALUES(1,'countup',0,?1-60,120,?1+60,'finished')`, boundary.Unix())
	noticeSQL(t, a, "INSERT INTO focus_segments(session_id,started_at,ended_at) VALUES(1,?1-60,?1+60)", boundary.Unix())
	for _, tc := range []struct {
		template string
		offset   time.Duration
		want     string
	}{
		{"evening", time.Hour, "今日完成 1 项任务，实际专注 1 分钟。"},
		{"weekly", 25 * time.Hour, "上周完成 2 项任务，实际专注 2 分钟。"},
	} {
		msg, err := a.automationMessage(t.Context(), automationRule{Template: tc.template, Zone: zone}, boundary.Add(tc.offset))
		if err != nil || msg != tc.want {
			t.Errorf("%s: %q %v", tc.template, msg, err)
		}
	}
}

func TestAutomationDispatchWindow(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		advanceAt  int
	}{
		{"quiet", "cancelled", 2},
		{"midnight", "expired", 2},
		{"afterClaim", "cancelled", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, now := fixtureAutomation(t)
			noticeSQL(t, a, `UPDATE automation_rules SET config=json_set(config,'$.quietStart','08:16','$.quietEnd','09:00')`)
			now = now.Add(59 * time.Second)
			if tc.name == "midnight" {
				now = time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, time.UTC)
			}
			reads := 0
			clock := func() time.Time {
				reads++
				if reads >= tc.advanceAt {
					return now.Add(2 * time.Second)
				}
				return now
			}
			calls := 0
			send := func(context.Context, string, string, []string, time.Time, string) (string, string) {
				calls++
				return "sent", ""
			}
			if err := a.automationTick(t.Context(), clock, send); err != nil {
				t.Fatal(err)
			}
			h, err := a.automationHistory(t.Context())
			if err != nil || calls != 0 || len(h) != 1 || h[0].State != tc.want || h[0].Message != "" {
				t.Fatalf("发送 %d 次，历史 %+v，错误 %v", calls, h, err)
			}
		})
	}
}

func TestAutomationMissingClockBeforeActivation(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 8, 10, 0, 0, 0, loc)
	r := automationRule{Template: "morning", Time: "02:30", since: now.Unix()}
	if cycle, state := r.due(now); cycle != "" || state != "" {
		t.Fatalf("规则创建前的空缺时刻不应产生记录: %q %q", cycle, state)
	}
}

func TestAutomationRetryOnRestart(t *testing.T) {
	a, now := fixtureAutomation(t)
	calls := 0
	send := func(context.Context, string, string, []string, time.Time, string) (string, string) {
		calls++
		if calls < 3 {
			return "failed", "明确未发送"
		}
		return "sent", ""
	}
	for _, tc := range []struct{ seconds, wantCalls, retryAt int }{
		{0, 1, 60}, {59, 1, 60}, {60, 2, 180}, {179, 2, 180}, {180, 3, 0}, {400, 3, 0},
	} {
		a = newApp(a.db, true)
		if err := a.recoverAutomation(t.Context()); err != nil {
			t.Fatal(err)
		}
		clock := func() time.Time { return now.Add(time.Duration(tc.seconds) * time.Second) }
		if err := a.automationTick(t.Context(), clock, send); err != nil {
			t.Fatal(err)
		}
		h, err := a.automationHistory(t.Context())
		if err != nil || len(h) != 1 || calls != tc.wantCalls || h[0].Attempts != calls {
			t.Fatal(tc, h, calls, err)
		}
		if tc.retryAt == 0 {
			if h[0].NextAt != 0 || h[0].State != "sent" || h[0].Error != "" {
				t.Fatal(tc, h)
			}
		} else if h[0].State != "failed" || h[0].NextAt != now.Unix()+int64(tc.retryAt) {
			t.Fatal(tc, h)
		}
	}
}
