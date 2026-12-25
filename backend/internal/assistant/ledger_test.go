package assistant

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/records"
)

func TestLedgerCommands(t *testing.T) {
	a := testApp(t)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local)
	for _, tc := range []struct{ text, want string }{
		{"/expense 昨天 25.50 #餐饮 午饭", "2026-12-31 · 餐饮"},
		{"/income 8,000 #工资 十二月工资", "¥8000.00"},
		{"/income 前天 20元 #奖金 比赛奖金", "2026-12-30 · 奖金"},
		{"/expense 2024-02-29 0.01 手续费", "2024-02-29 · 其他"},
		{"昨天午饭花了25.50元", "¥25.50「午饭」"},
		{"工资到账8000元", "¥8000.00「工资」"},
		{"早饭花了5块钱", "¥5.00「早饭」"},
		{"/ledger", "收入 ¥16000.00 · 支出 ¥5.00 · 结余 ¥15995.00"},
		{"/ledger 2026-12", "收入 ¥20.00 · 支出 ¥51.00 · 结余 ¥-31.00"},
		{"/ledger 2024-02", "结余 ¥-0.01"},
	} {
		if got, ok, err := a.executeCommand(tc.text, now); err != nil || !ok || !strings.Contains(got, tc.want) {
			t.Fatalf("%q 收到 %q %v %v", tc.text, got, ok, err)
		}
	}
}

func TestLedgerRejectsInvalidCommand(t *testing.T) {
	a := testApp(t)
	for _, text := range []string{
		"/expense", "/income 5 #奖金", "/income 5 # 奖金", "/expense -2 早餐", "/expense 1,23 早餐",
		"/expense 1.005 早餐", "/expense 1e2 早餐", "/expense 0 早餐", "/expense NaN 早餐", "/expense 1000000000.01 早餐",
		"/expense 2024-02-30 25 午饭", "/expense 9998-12-31 25 午饭", "/income 5 工资\n/expense 2 午饭", "/ledger 2026-13",
	} {
		if _, ok, err := a.executeCommand(text, time.Now()); !ok || err == nil {
			t.Errorf("未拒绝 %q", text)
		}
	}
	assertNoActionRecords(t, a)
}

func TestLocalMoneyChannels(t *testing.T) {
	for _, source := range []string{"web", "wechat", "qq"} {
		t.Run(source, func(t *testing.T) {
			a := testApp(t)
			a.modelTransport = assistantTransport(func(*http.Request) (*http.Response, error) {
				t.Fatal("短句不应发送到模型")
				return nil, nil
			})
			assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"action-test"}`)
			answer, err := a.run(context.Background(), input{Action: "chat", Text: "午饭花了25元"}, source, false)
			if err != nil || !strings.Contains(answer, "已记支出") {
				t.Fatalf("未入账 %q %v", answer, err)
			}
			items, err := records.List(a.DB, records.Filter{Day: time.Now().Format(time.DateOnly), Kind: "expense"})
			if err != nil || len(items) != 1 || items[0].Amount != 25 || items[0].Title != "午饭" || items[0].Remind {
				t.Fatalf("入账错误 %+v %v", items, err)
			}
		})
	}
}

func TestLedgerModelExtraction(t *testing.T) {
	a := testApp(t)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local)
	result := `{"action":"expense","date":"昨天","title":"地铁","tag":"交通","amount":3.5}`
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		return actionResponse(result), nil
	})
	s := state{Model: "action-test"}
	got, err := a.reply(context.Background(), &s, "帮我记一笔，昨天地铁支出3.50元，分类交通", now)
	if err != nil || !strings.Contains(got, "¥3.50「地铁」\n2026-12-31 · 交通") {
		t.Fatalf("未识别支出 %q %v", got, err)
	}
	result = `{"action":"income","title":"稿费","amount":250}`
	got, err = a.reply(context.Background(), &s, "今天收到稿费250元，请记账", now)
	if err != nil || !strings.Contains(got, "已记收入") {
		t.Fatalf("未识别收入 %q %v", got, err)
	}
}

func TestLedgerModelNeedsSourceEvidence(t *testing.T) {
	a := testApp(t)
	result := `{"action":"expense","title":"午饭","amount":25}`
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		return actionResponse(result), nil
	})
	for _, text := range []string{
		"你午饭花了25元", "不要记账：午饭花了25元", "假如午饭花了25元", "午饭花了25元吗？", "“午饭花了25元”",
		"明天午饭花了25元", "记到笔记：午饭花了25元", "午饭花了25美元", "午饭花了25日元", "我买了25份午饭",
		"记账，午饭花了25元，晚饭花了30元", "记账，午饭花了25元和3元", "记账，午饭花了-25元",
		"记账，午饭花了25.001元", "记账，午饭花了多少元",
		"记账，午饭25元", "记账，午饭花了25万元", "记账，午饭花了25元，明天提醒我",
		"上个月午饭花了25元", "举个例子午饭花了25元", "假若午饭花了25元",
	} {
		_, _, _ = a.executeCommand(text, time.Now())
		_, _, _ = a.handleAgentAction(context.Background(), "action-test", text, time.Now())
		assertNoActionRecords(t, a)
	}
	// 原句本身有效，只有模型结果（午饭支出 25 元）与原句不符。
	for _, tc := range []struct{ text, want string }{
		{"记账，午饭花了250元", "¥250.00「午饭」"},
		{"记账，午饭收入25元", "已记收入"},
		{"记账，晚饭支出25元", "¥25.00「晚饭」"},
	} {
		_, _, _ = a.handleAgentAction(context.Background(), "action-test", tc.text, time.Now())
		assertNoActionRecords(t, a)
		local := testApp(t)
		if got, ok, err := local.executeCommand(tc.text, time.Now()); !ok || err != nil || !strings.Contains(got, tc.want) {
			t.Fatalf("本地应按原文入账 %q，得到 %q %v", tc.text, got, err)
		}
	}
	for _, result = range []string{
		`{"action":"expense","title":"午饭","amount":25,"date":"昨天"}`,
		`{"action":"expense","title":"午饭","amount":25,"tag":"模型编造"}`,
		`{"action":"expense","title":"午饭","amount":25,"time":"10:00"}`,
		`{"action":"expense","title":"午饭","amount":25,"body":"模型编造"}`,
		`{"action":"expense","title":"午饭","amount":0}`,
	} {
		_, _, _ = a.handleAgentAction(context.Background(), "action-test", "帮我记账，午饭支出25元", time.Now())
		assertNoActionRecords(t, a)
	}
}

func TestLedgerHistoryStaysLocal(t *testing.T) {
	a := testApp(t)
	assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"action-test"}`)
	calls := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		calls++
		var req struct{ Messages []modelLine }
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 || !strings.Contains(req.Messages[1].Content, "你好") {
			t.Fatal("记账历史不应作为上下文发送给模型")
		}
		return actionResponse("你好"), nil
	})
	for _, text := range []string{"帮我记账：午饭花了25元", "/income 8000 月薪", "/ledger", "你好"} {
		assistantRequest(t, a, `{"action":"chat","text":`+jsonString(text)+"}")
	}
	s, err := a.readState()
	if err != nil || calls != 1 || len(s.Current) != 8 || !strings.Contains(s.Current[1].Text, "餐饮") || !strings.Contains(s.Current[3].Text, "工资") || !strings.Contains(s.Current[5].Text, "7975.00") {
		t.Fatalf("本地记账历史或分类错误，calls=%d err=%v", calls, err)
	}
}
