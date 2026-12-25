package assistant

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/finance"
)

func TestLedgerBatchRequiresConfirmation(t *testing.T) {
	a := testApp(t)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local)
	s := state{source: "web", scope: "local-test", request: "batch-one"}
	answer, err := a.reply(context.Background(), &s, "午饭25元，打车32元", now)
	if err != nil || !strings.Contains(answer, "请核对以下 2 笔") {
		t.Fatalf("预览失败 %q %v", answer, err)
	}
	report, err := finance.Report(a.DB, now.Format(time.DateOnly), now.Format(time.DateOnly))
	items := report.Items
	if err != nil || len(items) != 0 {
		t.Fatalf("确认前不应入账 %+v %v", items, err)
	}
	s.request = "confirm-one"
	answer, err = a.reply(context.Background(), &s, "确认记账", now.Add(time.Minute))
	if err != nil || !strings.Contains(answer, "已确认并记入 2 笔") {
		t.Fatalf("确认失败 %q %v", answer, err)
	}
	report, err = finance.Report(a.DB, now.Format(time.DateOnly), now.Format(time.DateOnly))
	items = report.Items
	if err != nil || len(items) != 2 {
		t.Fatalf("确认后应有两笔 %+v %v", items, err)
	}
	before := ledgerVersions(t, a)
	s.request = "confirm-again"
	answer, err = a.reply(context.Background(), &s, "确认记账", now.Add(2*time.Minute))
	if err != nil || !strings.Contains(answer, "没有有效") || ledgerVersions(t, a) != before {
		t.Fatalf("重复确认不应再次入账 %q %v", answer, err)
	}
}

func TestLedgerCorrectAndDeleteRequireScopedRecentRecord(t *testing.T) {
	a := testApp(t)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local)
	s := state{source: "web", scope: "local-test", request: "first"}
	answer, err := confirmedReply(t, a, &s, "午饭25元", now)
	if err != nil || !strings.Contains(answer, "已记支出") {
		t.Fatalf("记账失败 %q %v", answer, err)
	}
	s.request = "edit"
	answer, err = confirmedReply(t, a, &s, "上一笔改成餐饮/午餐", now.Add(time.Minute))
	if err != nil || !strings.Contains(answer, "已修改") {
		t.Fatalf("纠正失败 %q %v", answer, err)
	}
	s.request = "delete"
	answer, err = a.reply(context.Background(), &s, "删除上一笔", now.Add(2*time.Minute))
	if err != nil || !strings.Contains(answer, "确认删除") {
		t.Fatalf("删除预览失败 %q %v", answer, err)
	}
	report, err := finance.Report(a.DB, now.Format(time.DateOnly), now.Format(time.DateOnly))
	items := report.Items
	if err != nil || len(items) != 1 {
		t.Fatalf("确认前删除不应生效 %+v %v", items, err)
	}
	s.request = "delete-confirm"
	answer, err = a.reply(context.Background(), &s, "确认删除", now.Add(3*time.Minute))
	if err != nil || !strings.Contains(answer, "已删除") {
		t.Fatalf("删除确认失败 %q %v", answer, err)
	}
	report, err = finance.Report(a.DB, now.Format(time.DateOnly), now.Format(time.DateOnly))
	items = report.Items
	if err != nil || len(items) != 0 {
		t.Fatalf("确认后账单应删除 %+v %v", items, err)
	}
}

func TestLedgerSmartPhrasesAndPrivacy(t *testing.T) {
	a := testApp(t)
	a.modelTransport = assistantTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("未授权时不应访问模型")
		return nil, nil
	})
	assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"action-test"}`)
	send := func(msg string) (string, error) {
		return a.run(context.Background(), input{Action: "chat", Text: msg}, "web", false)
	}
	for _, tc := range []struct {
		msg, want string
		confirm   bool
	}{
		{"微信买了杯瑞幸15.9", "餐饮/饮料 · 微信零钱", true},
		{"支付宝充话费100", "通讯/话费 · 支付宝", true},
		{"今天中午吃黄焖鸡22元", "餐饮/午餐 · 现金", true},
		{"公司发工资8500", "工资 · 银行卡", true},
		{"买了2杯拿铁一共36元", "¥36.00「拿铁」", true},
		{"刚才金额写错了，是38元", "¥38.00", true},
		{"刚才是支付宝支付的", "餐饮/饮料 · 支付宝", true},
		{"今天支付宝餐饮花了多少", "支出 ¥38.00", false},
		{"上个月餐饮花了多少", "支出 ¥0.00", false},
		{"微信余额", "¥-15.90", false},
		{"今天午饭25元，打车35元", "请核对", false},
		{"确认删除", "操作不匹配", false},
		{"取消记账", "已取消", false},
		{"工资1,000元", "¥1000.00", true},
		{"我和朋友聚餐158元", "餐饮/聚餐", true},
		{"和同事聚餐78元", "餐饮/聚餐", true},
		{"我请同学吃饭59元", "餐饮", true},
		{"早餐10元,地铁3元", "请核对以下 2 笔", false},
		{"取消记账", "已取消", false},
		{"确认记账", "没有有效", false},
	} {
		checkLedgerResponse(t, a, tc.msg, tc.want, tc.confirm, send)
	}
	s, err := a.readState()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range s.Current {
		if !line.LocalOnly {
			t.Errorf("财务消息未隔离 %q", line.Text)
		}
	}
}

func TestLedgerRulesReplaysAndDeletion(t *testing.T) {
	a := testApp(t)
	ctx := context.Background()
	turn, err := a.newLedgerTurn(&state{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.DB.Exec("INSERT INTO finance_rules(keyword,direction,category,account,priority,enabled) VALUES('山姆','expense',?,3,100,1)", turn.category("expense", "购物/日用品"))
	if err != nil {
		t.Fatal(err)
	}
	send := func(req, msg, want string, confirm bool) {
		run := func(text string) (string, error) {
			id := req
			if text == "确认记账" {
				id += "-confirm"
			}
			return a.run(ctx, input{Action: "chat", Text: text, RequestID: id}, "web", false)
		}
		checkLedgerResponse(t, a, msg, want, confirm, run)
	}
	send("abc", "山姆258元", "购物/日用品 · 支付宝", true)
	send("abc", "山姆258元", "购物/日用品 · 支付宝", true)
	send("def", "微信山姆258元，分类餐饮", "餐饮 · 微信零钱", true)
	send("qry", "今天收支", "支出 ¥516.00", false)
	send("del", "删除上一笔", "确认删除", false)
	send("done", "确认删除", "已删除", false)
	send("def", "微信山姆258元，分类餐饮", "没有重复入账", true)
	send("qry2", "今天收支", "支出 ¥258.00", false)
}

func TestLedgerAccountDirectionRefundAndLoans(t *testing.T) {
	a := testApp(t)
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.Local)
	s := state{}
	for _, tc := range []struct {
		msg, want string
		confirm   bool
	}{
		{"银行卡转1000到微信", "银行卡 → 微信零钱", true},
		{"微信转到银行卡100元", "微信零钱 → 银行卡", true},
		{"昨天午饭25元", "餐饮/午餐", true},
		{"昨天的午饭退了10块", "已记退款", true},
		{"上个月餐饮花了多少", "支出 ¥25.00", false},
		{"最近七天餐饮花了多少", "支出 ¥15.00", false},
		{"借入小王100元", "已记借入", true},
		{"还给小王50元", "已记还款", true},
		{"借给小李100元", "已记借出", true},
		{"收回借款小李20元", "已记收回借款", true},
	} {
		checkLedgerResponse(t, a, tc.msg, tc.want, tc.confirm, func(msg string) (string, error) {
			return a.reply(context.Background(), &s, msg, now)
		})
	}
	report, err := finance.Report(a.DB, "2023-12-31", "2024-01-01")
	if err != nil || report.Income != "0.00" || report.Expense != "15.00" || len(report.Items) != 8 {
		t.Fatalf("统计不正确 %+v %v", report, err)
	}
}

func TestLedgerScopedConfirmationAndVersion(t *testing.T) {
	a := testApp(t)
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local)
	s := state{source: "qq", scope: "a"}
	send := func(msg string) string {
		answer, err := a.reply(context.Background(), &s, msg, now)
		if err != nil {
			t.Fatal(err)
		}
		return answer
	}
	send("午饭25元，地铁3元")
	s.scope = "b"
	send("确认记账")
	send("午饭25元，地铁3元")
	now = now.Add(11 * time.Minute)
	send("确认记账")
	for _, text := range []string{"如果银行卡转100元到微信", "不要银行卡转账100元到微信", "银行卡转了100元到微信吗", "我想给朋友转500元", "红包100元", "我有10000元存款", "电脑17", "信用卡买耳机399", "我买了25块饼干", "明天借给小李300元", "借给小李300元吗", "朋友说他聚餐30元", "朋友花了30元", "我和朋友聚餐没花30元", "明天和同事聚餐78元"} {
		if got := send(text); strings.Contains(got, "确认记账") {
			t.Fatalf("不明确的交易不应生成草稿 %q => %q", text, got)
		}
	}
	assertNoActionRecords(t, a)
	if got, err := confirmedReply(t, a, &s, "打车32元", now); err != nil || !strings.Contains(got, "已记支出") {
		t.Fatalf("未确认入账 %s %v", got, err)
	}
	tr, err := finance.Get(a.DB, s.Ledgers["qq"].LastID)
	if err != nil {
		t.Fatal(err)
	}
	tr.Amount = "45.00"
	if _, err := finance.Save(a.DB, tr, "web"); err != nil {
		t.Fatal(err)
	}
	if got := send("上一笔金额改为38元"); !strings.Contains(got, "已变化") {
		t.Fatal(got)
	}
	tr, err = finance.Get(a.DB, tr.ID)
	if err != nil || tr.Amount != "45.00" {
		t.Fatalf("覆盖了新版本 %+v %v", tr, err)
	}
}

func TestLedgerShortMonthBoundaries(t *testing.T) {
	a := testApp(t)
	if _, err := a.DB.Exec("UPDATE finance_books SET settings=json_set(settings,'$.monthStart',31)"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2024, 3, 15, 12, 0, 0, 0, time.Local)
	for _, tc := range []struct{ msg, want string }{
		{"上个月餐饮花了多少", "2024-01-31 至 2024-02-28"},
		{"本月餐饮花了多少", "2024-02-29 至 2024-03-15"},
		{"/ledger 2024-02", "2024-02-29 至 2024-03-30"},
	} {
		got, ok, err := a.executeCommand(tc.msg, now)
		if err != nil || !ok || !strings.Contains(got, tc.want) {
			t.Fatalf("%q => %q %v, 期望 %q", tc.msg, got, err, tc.want)
		}
	}
}
