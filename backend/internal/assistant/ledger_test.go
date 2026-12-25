package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/finance"
)

// 预览不能新增或修改任何已有交易。确认必须沿用原会话，模拟真实的两次消息。
func ledgerVersions(t *testing.T, a *Service) string {
	t.Helper()
	var versions string
	err := a.DB.QueryRow("SELECT coalesce(group_concat(id || '-' || version ORDER BY id),'') FROM finance_transactions").Scan(&versions)
	if err != nil {
		t.Fatal(err)
	}
	return versions
}

func previewAndConfirm(t *testing.T, a *Service, text string, send func(string) (string, error)) (string, error) {
	t.Helper()
	before := ledgerVersions(t, a)
	preview, err := send(text)
	if err != nil || !strings.Contains(preview, "确认记账") {
		t.Fatalf("%q 未生成预览 %q %v", text, preview, err)
	}
	if got := ledgerVersions(t, a); got != before {
		t.Fatalf("%q 确认前交易已发生变化 %s -> %s", text, before, got)
	}
	return send("确认记账")
}

func checkLedgerResponse(t *testing.T, a *Service, msg, want string, confirm bool, send func(string) (string, error)) {
	t.Helper()
	var answer string
	var err error
	if confirm {
		answer, err = previewAndConfirm(t, a, msg, send)
	} else {
		answer, err = send(msg)
	}
	if err != nil || !strings.Contains(answer, want) {
		t.Fatalf("%q => %q %v，预期包含 %q", msg, answer, err, want)
	}
}

func confirmedReply(t *testing.T, a *Service, s *state, text string, now time.Time) (string, error) {
	t.Helper()
	return previewAndConfirm(t, a, text, func(msg string) (string, error) {
		return a.reply(context.Background(), s, msg, now)
	})
}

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
		s := state{}
		checkLedgerResponse(t, a, tc.text, tc.want, !strings.HasPrefix(tc.text, "/ledger"), func(msg string) (string, error) {
			return a.reply(context.Background(), &s, msg, now)
		})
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
			answer, err := previewAndConfirm(t, a, "午饭25元", func(msg string) (string, error) {
				return a.run(context.Background(), input{Action: "chat", Text: msg}, source, false)
			})
			if err != nil || !strings.Contains(answer, "已记支出") {
				t.Fatalf("未入账 %q %v", answer, err)
			}
			report, err := finance.Report(a.DB, time.Now().Format(time.DateOnly), time.Now().Format(time.DateOnly))
			if err != nil || len(report.Items) != 1 || report.Items[0].Amount != "25.00" || report.Items[0].Title != "午饭" || report.Items[0].Type != "expense" {
				t.Fatalf("入账错误 %+v %v", report.Items, err)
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
	got, err := confirmedReply(t, a, &s, "帮我记一笔，昨天地铁支出3.50元，分类交通", now)
	if err != nil || !strings.Contains(got, "¥3.50「地铁」\n2026-12-31 · 交通") {
		t.Fatalf("未识别支出 %q %v", got, err)
	}
	result = `{"action":"income","title":"稿费","amount":250}`
	got, err = confirmedReply(t, a, &s, "今天收到稿费250元，请记账", now)
	if err != nil || !strings.Contains(got, "已记收入") {
		t.Fatalf("未识别收入 %q %v", got, err)
	}
}

func TestLedgerNaturalDescriptions(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		text, kind, title, tag, day string
		amount                      float64
	}{
		{"今天买菜花了32元", "expense", "买菜", "购物", "2027-01-01", 32},
		{"下班打车花了32元", "expense", "打车", "交通", "2027-01-01", 32},
		{"昨晚吃火锅286元", "expense", "火锅", "餐饮", "2026-12-31", 286},
		{"收到稿费500元", "income", "稿费", "兼职", "2027-01-01", 500},
		{"午饭支出25元", "expense", "午饭", "餐饮", "2027-01-01", 25},
		{"我买了耳机299元", "expense", "耳机", "购物", "2027-01-01", 299},
		{"买了2杯拿铁花了36元", "expense", "拿铁", "餐饮", "2027-01-01", 36},
		{"今天买了杯奶茶16", "expense", "奶茶", "餐饮", "2027-01-01", 16},
		{"点了2份外卖 42.50元", "expense", "外卖", "餐饮", "2027-01-01", 42.5},
		{"买了2张电影票88元", "expense", "电影票", "娱乐", "2027-01-01", 88},
		{"今天发工资8000元", "income", "发工资", "工资", "2027-01-01", 8000},
		{"领到奖金800元", "income", "奖金", "奖金", "2027-01-01", 800},
		{"今天咖啡 18 元", "expense", "咖啡", "餐饮", "2027-01-01", 18},
		{"咖啡 18", "expense", "咖啡", "餐饮", "2027-01-01", 18},
		{"下班打车32元", "expense", "打车", "交通", "2027-01-01", 32},
		{"记账，午饭25元", "expense", "午饭", "餐饮", "2027-01-01", 25},
		{"昨天利息到账￥2.55", "income", "利息", "利息", "2026-12-31", 2.55},
	} {
		t.Run(tc.text, func(t *testing.T) {
			a := testApp(t)
			got, err := confirmedReply(t, a, &state{}, tc.text, now)
			if err != nil {
				t.Fatalf("未识别 %q %v", got, err)
			}
			report, err := finance.Report(a.DB, tc.day, tc.day)
			state, stateErr := finance.GetState(a.DB)
			if err != nil || stateErr != nil || len(report.Items) != 1 || report.Items[0].Type != tc.kind || categoryTestLabel(state, report.Items[0].CategoryID) != tc.tag || report.Items[0].Title != tc.title || report.Items[0].Amount != fmt.Sprintf("%.2f", tc.amount) {
				t.Fatalf("自然描述未正确入账 %q %#v %v", got, report.Items, err)
			}
		})
	}
}

func categoryTestLabel(s finance.State, id int64) string {
	for _, c := range s.Categories {
		if c.ID == id {
			if c.ParentID == 0 {
				return c.Name
			}
			for _, p := range s.Categories {
				if p.ID == c.ParentID {
					return p.Name
				}
			}
		}
	}
	return ""
}

func TestLooksLikeAgentActionDoesNotTreatOrdinaryNumbersAsLedger(t *testing.T) {
	for _, text := range []string{"这台手机型号是 iPhone 17 吗？", "今年是哪一年？", "我有第17个问题", "今年是2026年", "型号是手机17", "跑步5公里"} {
		if looksLikeAgentAction(text) {
			t.Fatalf("普通数字消息不应触发 Agent %q", text)
		}
	}
}

func TestLedgerModelNeedsSourceEvidence(t *testing.T) {
	a := testApp(t)
	enableFinanceModel(t, a)
	turn, err := a.newLedgerTurn(&state{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	result := `{"action":"expense","title":"午饭","amount":25}`
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		return actionResponse(result), nil
	})
	checkRejectedModel := func(text string) {
		t.Helper()
		_, _, _ = a.extractAction(context.Background(), "action-test", text, time.Now(), turn)
		if len(turn.Pending) != 0 {
			t.Fatalf("无效模型输出生成了草稿 %s => %s", text, result)
		}
		assertNoActionRecords(t, a)
	}
	for _, text := range []string{
		"你午饭花了25元", "不要记账：午饭花了25元", "假如午饭花了25元", "午饭花了25元吗？", "“午饭花了25元”",
		"明天午饭花了25元", "记到笔记：午饭花了25元", "午饭花了25美元", "午饭花了25日元", "我买了25份午饭",
		"记账，午饭花了25元，晚饭花了30元", "记账，午饭花了25元和3元", "记账，午饭花了-25元",
		"记账，午饭花了25.001元", "记账，午饭花了多少元",
		"记账，午饭花了25万元", "记账，午饭花了25元，明天提醒我",
		"上个月午饭花了25元", "举个例子午饭花了25元", "假若午饭花了25元", "打算午饭25元", "午饭25元贵吗", "我买了25块饼干", "午饭25 晚饭36", "今天咖啡18杯", "今天午饭25元，晚饭也要25元", "明天要花25元买午饭", "午饭预算25元", "午饭25元起", "帮我记一下：午饭花了25元", "午饭花了25元左右", "午饭25块蛋糕", "午饭花了25元，收入25元",
	} {
		_, _, _ = a.executeCommand(text, time.Now())
		checkRejectedModel(text)
	}
	// 原句本身有效，只有模型结果（午饭支出 25 元）与原句不符。
	for _, tc := range []struct{ text, want string }{
		{"记账，午饭花了250元", "¥250.00「午饭」"},
		{"记账，午饭收入25元", "已记收入"},
		{"记账，晚饭支出25元", "¥25.00「晚饭」"},
	} {
		checkRejectedModel(tc.text)
		local := testApp(t)
		if got, err := confirmedReply(t, local, &state{}, tc.text, time.Now()); err != nil || !strings.Contains(got, tc.want) {
			t.Fatalf("本地应按原文入账 %q，得到 %q %v", tc.text, got, err)
		}
	}
	for _, result = range []string{
		`{"action":"expense","title":"午饭","amount":25,"date":"昨天"}`,
		`{"action":"expense","title":"午饭","amount":25,"time":"10:00"}`,
		`{"action":"expense","title":"午饭","amount":25,"body":"模型编造"}`,
		`{"action":"expense","title":"午饭","amount":0}`,
	} {
		checkRejectedModel("帮我记账，午饭支出25元")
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
	for _, text := range []string{"帮我记账：午饭花了25元", "确认记账", "/income 8000 月薪", "确认记账", "/ledger", "咖啡 18", "取消记账", "昨晚吃火锅286元", "确认记账", "你好"} {
		assistantRequest(t, a, `{"action":"chat","text":`+jsonString(text)+"}")
	}
	s, err := a.readState()
	if err != nil || calls != 1 || len(s.Current) != 20 || !strings.Contains(s.Current[3].Text, "餐饮") || !strings.Contains(s.Current[7].Text, "工资") || !strings.Contains(s.Current[9].Text, "7975.00") {
		t.Fatalf("本地记账历史或分类错误，calls=%d err=%v", calls, err)
	}
}

func confirmedModelMoney(t *testing.T, a *Service, intent agentAction, text string, now time.Time) (string, error) {
	t.Helper()
	s := state{}
	turn, err := a.newLedgerTurn(&s, now)
	if err != nil {
		t.Fatal(err)
	}
	return previewAndConfirm(t, a, text, func(msg string) (string, error) {
		if msg == "确认记账" {
			return a.reply(context.Background(), &s, msg, now)
		}
		answer, handled, err := turn.modelMoney(intent, msg)
		if !handled {
			t.Fatalf("未处理模型结果 %q", msg)
		}
		return answer, err
	})
}

func TestMoneyModelCategories(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local)
	for _, tc := range []struct{ text, kind, title, tag, want string }{
		{"昨晚吃火锅25元", "expense", "火锅", "餐饮", "餐饮"},
		{"下班打车25元", "expense", "打车", "交通", "交通"},
		{"昨天在楼下买了一束花，花了25元", "expense", "一束花", "购物", "购物"},
		{"午饭支出25元", "expense", "午饭", "模型编造", "餐饮"},
		{"午饭支出25元", "expense", "午饭", "工资", "餐饮"},
		{"收到稿费25元", "income", "稿费", "餐饮", "兼职"},
		{"修伞花了25元", "expense", "修伞", "未知", "其他"},
	} {
		a := testApp(t)
		got, err := confirmedModelMoney(t, a, agentAction{Action: tc.kind, Title: tc.title, Tag: tc.tag, Amount: "25"}, tc.text, now)
		if err != nil || !strings.Contains(got, " · "+tc.want) {
			t.Errorf("%q 得到 %q %v", tc.text, got, err)
		}
	}
}
func TestModelClassifiesUnfamiliarEvent(t *testing.T) {
	a := testApp(t)
	enableFinanceModel(t, a)
	calls := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		calls++
		return actionResponse(`{"action":"expense","title":"修伞","amount":12.5,"tag":"日用"}`), nil
	})
	got, err := confirmedReply(t, a, &state{Model: "action-test"}, "修伞花了12.5元", time.Now())
	if err != nil || calls != 1 || !strings.Contains(got, " · 购物/日用品") {
		t.Fatalf("未使用模型分类 %q %v calls=%d", got, err, calls)
	}
}
func TestNaturalAmountSafety(t *testing.T) {
	for _, text := range []string{"午饭 25.001元", "工资-500元", "今天打车12元，午饭30元", "昨天今天咖啡18元", "咖啡18美元", "下周打车32元", "我想买了咖啡18元", "房租报价3000元", "我收到500元", "我看到打车32元", "大前天咖啡18元", "咖啡2杯", "买了2杯咖啡18", "买了2杯拿铁18元和25元", "买了1杯咖啡和2份外卖30元", "买了3.5斤水果25元", "今天收到25元", "午饭花了5元和20元", "买了2杯咖啡每杯18元", "打车￥1.234", "买了25块巧克力", "收到一笔钱500元", "电脑 17", "我今天跑了5公里", "买了25本书", "咖啡18元贵不贵", "今晚要吃火锅286元", "手机型号17", "我打算下班打车32元", "午饭花了25元，记到笔记", "买菜支出25元收入"} {
		a := testApp(t)
		_, _, _ = a.executeCommand(text, time.Now())
		assertNoActionRecords(t, a)
	}
}
func TestLedgerComplexDescriptionUsesModel(t *testing.T) {
	a := testApp(t)
	enableFinanceModel(t, a)
	calls := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		calls++
		return actionResponse(`{"action":"expense","title":"书籍","date":"2024-02-29","amount":38.5,"tag":"购物"}`), nil
	})
	got, err := confirmedReply(t, a, &state{Model: "action-test"}, "2024-02-29 在街角的小店买了一本书籍，花了38.50元", time.Now())
	if err != nil || calls != 1 || !strings.Contains(got, "¥38.50「书籍」") || !strings.Contains(got, "2024-02-29 · 购物") {
		t.Fatalf("复杂描述 %q %v calls=%d", got, err, calls)
	}
}

func TestMoneyOnlyCueCannotCreateTaskOrNote(t *testing.T) {
	a := testApp(t)
	enableFinanceModel(t, a)
	for _, answer := range []string{`{"action":"task","title":"买花"}`, `{"action":"note","title":"买花","body":"买花"}`} {
		a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
			defer r.Body.Close()
			return actionResponse(answer), nil
		})
		got, err := a.reply(context.Background(), &state{Model: "action-test"}, "我在楼下买了一束花25元", time.Now())
		if err != nil || got != moneyHelp {
			t.Fatalf("意外操作 %q %v", got, err)
		}
		assertNoActionRecords(t, a)
	}
}
func TestOnlyExplicitTotalCanBeBooked(t *testing.T) {
	a := testApp(t)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local)
	const text = "昨晚在店里买了2杯拿铁，花了36元"
	turn, err := a.newLedgerTurn(&state{}, now)
	if err != nil {
		t.Fatal(err)
	}
	intent := agentAction{Action: "expense", Title: "拿铁", Tag: "餐饮", Amount: "2"}
	for _, wrong := range []json.Number{"2", "18", "72"} {
		intent.Amount = wrong
		got, _, err := turn.modelMoney(intent, text)
		if err != nil || got != moneyHelp || len(turn.Pending) != 0 {
			t.Fatalf("模型金额 %v 误记 %s %v", wrong, got, err)
		}
		assertNoActionRecords(t, a)
	}
	intent.Amount = "36"
	got, err := confirmedModelMoney(t, a, intent, text, now)
	if err != nil || !strings.Contains(got, "¥36.00「拿铁」") || !strings.Contains(got, "2026-12-31 · 餐饮") {
		t.Fatalf("总金额识别错误 %q %v", got, err)
	}
}
func TestModelUnderstandsServiceOutsideCategoryList(t *testing.T) {
	a := testApp(t)
	enableFinanceModel(t, a)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local)
	calls := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		calls++
		return actionResponse(`{"action":"expense","title":"给猫洗了澡","tag":"日用","amount":68}`), nil
	})
	got, err := confirmedReply(t, a, &state{Model: "action-test"}, "昨晚给猫洗了澡68元", now)
	if err != nil || calls != 1 || !strings.Contains(got, "¥68.00「给猫洗了澡」") || !strings.Contains(got, "2026-12-31 · 购物/日用品") {
		t.Fatalf("陌生服务未按模型分类 %s %v %d", got, err, calls)
	}
}

func enableFinanceModel(t *testing.T, a *Service) {
	t.Helper()
	if _, err := a.DB.Exec("UPDATE finance_books SET settings=json_set(settings,'$.allowModel',json('true'))"); err != nil {
		t.Fatal(err)
	}
}
