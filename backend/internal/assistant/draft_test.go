package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/finance"
)

const draftExample = "昨天早上微信买早餐12元，中午支付宝吃饭25元，\n晚上打车花了30元，今天银行卡收到工资8000元。"

func TestDraftExample(t *testing.T) {
	a := testApp(t)
	now := time.Date(2027, 1, 1, 12, 45, 0, 0, time.Local)
	s := state{}
	turn, err := a.newLedgerTurn(&s, now)
	if err != nil {
		t.Fatal(err)
	}
	result, err := turn.parseDrafts(context.Background(), draftExample, "", true)
	if err != nil || len(result.Items) != 4 {
		t.Fatalf("%+v %v", result, err)
	}
	for i, w := range []struct{ date, clock, amount, kind, account, category string }{
		{"2026-12-31", "08:00", "12.00", "expense", "微信零钱", "餐饮/早餐"},
		{"2026-12-31", "12:00", "25.00", "expense", "支付宝", "餐饮/午餐"},
		{"2026-12-31", "20:00", "30.00", "expense", "现金", "交通/打车"},
		{"2027-01-01", "12:45", "8000.00", "income", "银行卡", "工资"},
	} {
		item := result.Items[i]
		tr := item.Transaction
		if tr.Date != w.date || tr.Time != w.clock || tr.Amount != w.amount || tr.Type != w.kind || turn.accountLabel(tr.AccountID) != w.account || turn.categoryLabel(tr.CategoryID) != w.category {
			t.Errorf("第%d笔 %+v %s %s", i+1, item, turn.accountLabel(tr.AccountID), turn.categoryLabel(tr.CategoryID))
		}
		if !slices.Contains(item.Inferred, "time") || slices.Contains(item.Inferred, "accountId") != (i == 2) || !slices.Contains(item.Inferred, "categoryId") || slices.Contains(item.Inferred, "date") != (i == 1 || i == 2) {
			t.Errorf("%d 推断标记 %v", i, item.Inferred)
		}
	}
	send := func(msg, expected string) {
		got, err := a.reply(context.Background(), &s, msg, now)
		if err != nil || !strings.Contains(got, expected) {
			t.Fatalf("%s => %s %v", msg, got, err)
		}
	}
	send(draftExample, "请核对以下 4 笔")
	send("修改第1笔 昨天微信早餐15元", "¥15.00")
	send("删除第2笔", "请核对以下 3 笔")
	assertNoActionRecords(t, a)
	send("确认记账", "记入 3 笔")
	send("确认记账", "没有有效")
	report, err := finance.Report(a.DB, "2026-12-31", "2027-01-01")
	if err != nil || len(report.Items) != 3 || report.Expense != "45.00" || report.Income != "8000.00" {
		t.Fatalf("%+v %v", report, err)
	}
}

func TestDraftMetadataAndDates(t *testing.T) {
	a := testApp(t)
	turn, err := a.newLedgerTurn(&state{}, time.Date(2027, 1, 4, 9, 50, 0, 0, time.Local))
	if err != nil {
		t.Fatal(err)
	}
	result, err := turn.parseDrafts(context.Background(), "上周五下午3点半微信在星巴克买咖啡18元，备注加冰 #工作日 #通勤；前天08:12早餐10元", "", true)
	if err != nil || len(result.Items) != 2 {
		t.Fatalf("%+v %v", result, err)
	}
	item := result.Items[0]
	tr := item.Transaction
	if tr.Merchant != "星巴克" || tr.Note != "加冰" || tr.Date != "2027-01-01" || tr.Time != "15:30" || !slices.Equal(tr.Tags, []string{"工作日", "通勤"}) || slices.Contains(item.Inferred, "time") {
		t.Fatalf("%+v", item)
	}
	if result.Items[1].Transaction.Date != "2027-01-02" || result.Items[1].Transaction.Time != "08:12" {
		t.Fatalf("%+v", result)
	}
	for _, text := range []string{"今天午饭12元，晚饭5.001元", "午饭12元，打车多少钱", "昨天下午25:45咖啡12元", "今天咖啡12美元", "明天早餐12元", "午饭25元，晚饭", "今天午饭25元，备注打车30元"} {
		if _, err := turn.parseDrafts(context.Background(), text, "", true); err == nil {
			t.Errorf("误识别 %s", text)
		}
	}
	assertNoActionRecords(t, a)
}

func TestDraftConfirmation(t *testing.T) {
	a := testApp(t)
	r, err := a.parseLedger(context.Background(), "早餐12元，打车30元", true)
	if err != nil {
		t.Fatal(err)
	}
	in := draftConfirmation{RequestID: "draft-test", Items: []finance.Transaction{r.Items[0].Transaction, r.Items[1].Transaction}}
	if _, err = a.confirmLedger(in); err == nil {
		t.Fatal("缺少明确确认")
	}
	in.Confirm = true
	in.Items[1].AccountID = -1
	if _, err = a.confirmLedger(in); err == nil {
		t.Fatal("无效账户")
	}
	assertNoActionRecords(t, a)
	in.Items[1] = r.Items[1].Transaction
	in.Items[0].Amount = "12.50"
	for i := 0; i < 2; i++ {
		if count, err := a.confirmLedger(in); err != nil || count != 2 {
			t.Fatalf("%d %v", count, err)
		}
	}
	in.Items[0].ID = 1
	if _, err = a.confirmLedger(in); err == nil {
		t.Fatal("不允许编辑已有交易")
	}
	date := in.Items[0].Date
	report, err := finance.Report(a.DB, date, date)
	if err != nil || len(report.Items) != 2 || report.Expense != "42.50" {
		t.Fatalf("%+v %v", report, err)
	}
}

func TestDraftModelPrivacyAndEvidence(t *testing.T) {
	a := testApp(t)
	assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"action-test"}`)
	const msg = "咖啡18元，收到工资8000元"
	const valid = `[{"action":"expense","title":"咖啡","tag":"餐饮","amount":"18"},{"action":"income","title":"工资","tag":"工资","amount":8000}]`
	answer := valid
	calls := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		calls++
		var req struct{ Messages []modelLine }
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 || req.Messages[1].Content != msg || strings.Contains(req.Messages[0].Content, "微信零钱") {
			t.Fatal("泄露上下文")
		}
		if answer == "" {
			return nil, errors.New("offline")
		}
		return actionResponse(answer), nil
	})
	check := func(local bool, method string, notice bool) {
		r, err := a.parseLedger(context.Background(), msg, local)
		if err != nil || r.Method != method || len(r.Items) != 2 || (r.Notice != "") != notice || r.Items[0].Transaction.Amount != "18.00" {
			t.Fatalf("%+v %v", r, err)
		}
	}
	check(true, "local", false)
	enableFinanceModel(t, a)
	check(false, "local", false)
	if calls != 0 {
		t.Fatal("未授权发送到模型")
	}
	check(true, "model", false)
	for _, answer = range []string{"", valid + "[]", "[]", strings.Replace(valid, "18", "180", 1), strings.Replace(valid, "expense", "task", 1), strings.Replace(valid, "咖啡", "编造", 1), strings.Replace(valid, `"18"`, `18,"accountId":1`, 1), strings.Replace(valid, `"18"`, `18,"merchant":"编造"`, 1)} {
		check(true, "local", true)
	}
	assertNoActionRecords(t, a)
}

func TestDraftUnfamiliarMerchantAndTagList(t *testing.T) {
	a := testApp(t)
	turn, err := a.newLedgerTurn(&state{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d := draftEvidence{source: "风铃花艺98元，标签 生日，家人", day: turn.now.Format(time.DateOnly), clock: "08:30"}
	if err := d.metadata(turn); err != nil {
		t.Fatal(err)
	}
	intent := draftIntent{agentAction: agentAction{Action: "expense", Amount: "98", Title: "风铃花艺", Tag: "人情"}, Merchant: "风铃花艺"}
	item, err := d.fromModel(turn, intent)
	if err != nil || item.Transaction.Merchant != "风铃花艺" || !slices.Equal(item.Transaction.Tags, []string{"生日", "家人"}) {
		t.Fatalf("%+v %v", item, err)
	}
	result, err := turn.parseDrafts(context.Background(), "微信早餐12元，标签 工作日，通勤；地铁3元", "", true)
	if err != nil || len(result.Items) != 2 || !slices.Equal(result.Items[0].Transaction.Tags, []string{"工作日", "通勤"}) {
		t.Fatalf("%+v %v", result, err)
	}
	assertNoActionRecords(t, a)
}

func TestDraftSpokenTimeAndAmounts(t *testing.T) {
	a := testApp(t)
	turn, err := a.newLedgerTurn(&state{}, time.Date(2027, 1, 4, 9, 50, 0, 0, time.Local))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"昨天早上微信买早餐12元然后晚上八点半打车30元",
		"昨天买了2杯咖啡12元，标签 #工作日 #早餐；晚上八点半打车30元",
	} {
		result, err := turn.parseDrafts(context.Background(), text, "", true)
		if err != nil || len(result.Items) != 2 {
			t.Fatalf("%s %+v %v", text, result, err)
		}
		first, second := result.Items[0].Transaction, result.Items[1]
		if first.Amount != "12.00" || second.Transaction.Amount != "30.00" || second.Transaction.Time != "20:30" || second.Transaction.Date != "2027-01-03" || slices.Contains(second.Inferred, "time") {
			t.Errorf("%s %+v", text, result)
		}
		if strings.Contains(text, "标签") && !slices.Equal(first.Tags, []string{"工作日", "早餐"}) {
			t.Errorf("标签错误 %+v", first)
		}
	}
	for _, text := range []string{"买了2杯咖啡", "买了2杯咖啡12元18元", "晚上二十五点打车30元"} {
		if _, err := turn.parseDrafts(context.Background(), text, "", true); err == nil {
			t.Errorf("误识别 %s", text)
		}
	}
	assertNoActionRecords(t, a)
}
