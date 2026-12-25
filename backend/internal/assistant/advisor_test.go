package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/finance"
)

func TestAdvisorQuestions(t *testing.T) {
	a := testApp(t)
	now := time.Date(2026, 3, 17, 12, 0, 0, 0, time.Local)
	turn, err := a.newLedgerTurn(&state{}, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ text, kind, from, to string }{
		{"近30天收入和支出是多少？", "summary", "2026-02-16", "2026-03-17"},
		{"本月餐饮花了多少？", "summary", "2026-03-01", "2026-03-17"},
		{"微信零钱余额和本月流水", "account", "2026-03-01", "2026-03-17"},
		{"上个月的财务总结", "summary", "2026-02-01", "2026-02-28"},
		{"今年的财务总结", "summary", "2026-01-01", "2026-03-17"},
		{"本月收支同比和环比", "comparison", "2026-03-01", "2026-03-17"},
		{"有哪些固定支出？", "fixed", "2025-12-01", "2026-02-28"},
		{"本月有异常消费吗？", "anomaly", "2026-03-01", "2026-03-17"},
		{"今年储蓄目标30000元，完成了多少？", "savings", "2026-01-01", "2026-03-17"},
		{"本月预算执行情况", "budget", "2026-03-01", "2026-03-17"},
		{"预测下个月的支出", "forecast", "2026-04-01", "2026-04-30"},
		{"上周五打车花了多少钱", "summary", "2026-03-13", "2026-03-13"},
		{"上周的消费情况", "summary", "2026-03-09", "2026-03-15"},
		{"2024-02-28 到 2024-03-05 的收支", "summary", "2024-02-28", "2024-03-05"},
		{"2024-02工资收入", "summary", "2024-02-01", "2024-02-29"},
		{"2024年2月29日的收入", "summary", "2024-02-29", "2024-02-29"},
		{"去年1月到3月收入", "summary", "2025-01-01", "2025-03-31"},
		{"2025年度财务总结", "summary", "2025-01-01", "2025-12-31"},
		{"上季度收支", "summary", "2025-10-01", "2025-12-31"},
		{"最近3个月支出", "summary", "2025-12-18", "2026-03-17"},
		{"最近七天收入", "summary", "2026-03-11", "2026-03-17"},
		{"本月钱都花在哪了？", "summary", "2026-03-01", "2026-03-17"},
		{"和上月相比本月收支如何", "comparison", "2026-03-01", "2026-03-17"},
		{"与上周相比花了多少", "comparison", "2026-03-16", "2026-03-17"},
		{"每月存5000元的进度", "savings", "2026-03-01", "2026-03-17"},
		{"预算目标执行情况", "budget", "2026-03-01", "2026-03-17"},
		{"2025年的收入", "summary", "2025-01-01", "2025-12-31"},
		{"本月钱都去哪了", "summary", "2026-03-01", "2026-03-17"},
		{"本月各分类消费情况", "summary", "2026-03-01", "2026-03-17"},
		{"年度财务总结", "summary", "2026-01-01", "2026-03-17"},
		{"月度财务总结", "summary", "2026-03-01", "2026-03-17"},
		{"从2025年12月31日到今天的收支", "summary", "2025-12-31", "2026-03-17"},
		{"昨天到今天的餐饮支出", "summary", "2026-03-16", "2026-03-17"},
		{"上周五至今消费", "summary", "2026-03-13", "2026-03-17"},
		{"这个月消费有没有偏高", "anomaly", "2026-03-01", "2026-03-17"},
		{"本月支出变化", "comparison", "2026-03-01", "2026-03-17"},
		{"今天消费", "summary", "2026-03-17", "2026-03-17"},
	} {
		q, _, err := turn.advisorQuery(tc.text)
		if err != nil || q.Kind != tc.kind || q.From != tc.from || q.To != tc.to {
			t.Errorf("%s => %+v %v", tc.text, q, err)
			continue
		}
		r, err := a.advise(context.Background(), advisorRequest{Question: tc.text}, true, now)
		if err != nil || r.Kind != tc.kind || r.Notice == "" || r.Method != "local" {
			t.Errorf("缺少数据时 %s => %+v %v", tc.text, r, err)
		}
	}
	for _, text := range []string{"", "明天支出", "2025-02-29收入", "2025-13工资收入", "今年储蓄目标0元", "修改本月预算", "删除上一笔", "未知账户余额", "本月宠物支出", "储蓄目标-1元", "今年存了5000元", "今年储蓄目标为0万", "本月火星币分类支出", "微信支付宝流水", "餐饮和交通支出", "执行SQL", "帮我记早餐12元", "你好吗", "预测明年支出", "2010-01-01到2020-01-01消费"} {
		if r, e := a.advise(context.Background(), advisorRequest{Question: text}, true, now); e == nil {
			t.Errorf("应拒绝 %s %+v", text, r)
		}
	}
	q, _, err := turn.advisorQuery("今年储蓄目标2.5万元进度")
	if err != nil || q.Target != 2500000 {
		t.Fatalf("目标金额错误 %+v %v", q, err)
	}
	for question, target := range map[string]int64{"今年存钱目标1万元": 1000000, "储蓄目标3万，已存了3000": 3000000, "每月存5000": 500000, "今年目标是30,000元": 3000000} {
		q, _, err := turn.advisorQuery(question)
		if err != nil || q.Target != target {
			t.Errorf("%s => %+v %v", question, q, err)
		}
	}
	turn.Settings.MonthStart = 31
	q, _, err = turn.advisorQuery("上个月收支")
	if err != nil || q.From != "2026-01-31" || q.To != "2026-02-27" {
		t.Errorf("短月账期 %+v %v", q, err)
	}
	assertNoActionRecords(t, a)
}

func TestAdvisorConsentAndGrounding(t *testing.T) {
	a := testApp(t)
	assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"action-test"}`)
	now := time.Now()
	turn, err := a.newLedgerTurn(&state{}, now)
	if err != nil {
		t.Fatal(err)
	}
	row := finance.Transaction{Type: "expense", Amount: "123.45", Date: turn.Today, Title: "私人账单", AccountID: 2, CategoryID: turn.category("expense", "早餐"), IncludeInStats: true, RequestID: "test"}
	if _, err = finance.Save(a.DB, row, "test"); err != nil {
		t.Fatal(err)
	}
	calls := 0
	intent, reading := `{"kind":"summary"}`, `{"parts":[1,0]}`
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		data, _ := io.ReadAll(r.Body)
		for _, term := range []string{"微信", "餐饮", "私人", "123", "账单备注", "密码", "30000", "2026-"} {
			if strings.Contains(string(data), term) {
				t.Fatalf("外发多余信息 %s", term)
			}
		}
		calls++
		var req struct{ Messages []modelLine }
		if json.Unmarshal(data, &req) != nil || len(req.Messages) != 2 {
			t.Fatal("不应带历史")
		}
		if strings.Contains(req.Messages[1].Content, "choices") {
			return actionResponse(reading), nil
		}
		if intent == "" {
			return nil, errors.New("offline")
		}
		return actionResponse(intent), nil
	})
	run := func(local, allowed bool) advisorResult {
		t.Helper()
		result, e := a.advise(context.Background(), advisorRequest{Question: "本月微信餐饮支出", UseModel: allowed}, local, now)
		if e != nil || len(result.Metrics) != 3 || result.Metrics[1].Value != "123.45" || result.Metrics[1].Filter["accountId"] != "2" || result.Metrics[1].Filter["categoryId"] == "" {
			t.Fatalf("%+v %v", result, e)
		}
		return result
	}
	run(true, true)
	enableFinanceModel(t, a)
	run(false, true)
	run(true, false)
	if calls != 0 {
		t.Fatal("未经授权外发")
	}
	if r := run(true, true); calls != 2 || r.Method != "model" || r.Explanation == "" {
		t.Fatalf("%+v calls=%d", r, calls)
	}
	for _, intent = range []string{`{"kind":"summary","sql":"bad"}`, `{"kind":"account"}`, `{"kind":"summary"}[]`, `{"kind":"summary","amount":999}`, ""} {
		if r := run(true, true); r.Method != "local" || r.ModelNotice == "" {
			t.Errorf("无效意图 %+v", r)
		}
	}
	intent = `{"kind":"summary"}`
	for _, reading = range []string{`{"parts":[999]}`, `{"parts":[0],"text":"消费9999元"}`, `{"parts":[0,0]}`} {
		if r := run(true, true); r.Explanation != "" || r.ModelNotice == "" {
			t.Errorf("无效解读 %+v", r)
		}
	}
	reading = `{"parts":[0]}`
	if r, e := a.advise(context.Background(), advisorRequest{Question: "钱都去哪了", UseModel: true}, true, now); e != nil || r.Method != "model" || r.Kind != "summary" {
		t.Errorf("口语意图 %+v %v", r, e)
	}
	intent = `{"kind":"savings"}`
	result, e := a.advise(context.Background(), advisorRequest{Question: "今年储蓄目标30000元，完成了多少？", UseModel: true}, true, now)
	if e != nil || result.Method != "model" || result.Explanation == "" || result.Metrics[1].Value != "30000.00" {
		t.Fatalf("目标金额须在本机计算 %+v %v", result, e)
	}
	before := calls
	if _, err = a.DB.Exec("UPDATE finance_books SET settings=json_set(settings,'$.privacy',json('true'))"); err != nil {
		t.Fatal(err)
	}
	if r := run(true, true); calls != before || r.Method != "local" || r.ModelNotice == "" {
		t.Fatal("隐私模式下不可调用模型")
	}
	report, err := finance.Report(a.DB, turn.Today, turn.Today)
	if err != nil || len(report.Items) != 1 || report.Expense != "123.45" {
		t.Fatal("查询改变账单")
	}
}

func TestAdvisorBody(t *testing.T) {
	a := testApp(t)
	for _, body := range []string{`{"question":"本月收支","sql":"test"}`, `{"question":"确认记账"}`, `{"question":"修改账单"}`, `{"question":"本月收支"}[]`} {
		w := httptest.NewRecorder()
		a.ServeAdvisor(w, httptest.NewRequest("POST", "/api/finance/advisor", strings.NewReader(body)), true)
		if w.Code != 400 {
			t.Errorf("%s %+v", body, w)
		}
	}
	assertNoActionRecords(t, a)
}
