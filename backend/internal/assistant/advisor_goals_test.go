package assistant

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/finance"
)

func TestAdvisorSavedGoals(t *testing.T) {
	a := testApp(t)
	assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"action-test"}`)
	enableFinanceModel(t, a)
	a.modelTransport = assistantTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("已保存目标的查询不应外发")
		return nil, nil
	})
	now := time.Now()
	turn, err := a.newLedgerTurn(&state{}, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = finance.Save(a.DB, finance.Transaction{
		Type: "income", AccountID: 1, CategoryID: turn.category("income", "工资"), RequestID: "funds",
		Amount: "500", IncludeInStats: true, Date: turn.Today,
	}, "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"name":"旅游","target":"100","initial":"150","requestId":"travel",`,
		`{"name":"应急金","target":"500","initial":"200","requestId":"emergency",`,
	} {
		body += `"status":"active","start":"` + turn.Today + `","due":"` + turn.Today + `","icon":"⭐","accountId":1,"initialAccountId":1}`
		w := httptest.NewRecorder()
		finance.ServeHTTP(a.DB, true, w, httptest.NewRequest("POST", "/api/finance/savings/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	ask := func(question string) advisorResult {
		t.Helper()
		r, e := a.advise(context.Background(), advisorRequest{Question: question, UseModel: true}, true, now)
		if e != nil || r.Method != "local" || r.ModelNotice == "" || len(r.Rows) == 0 || len(r.Metrics) < 2 {
			t.Fatalf("%s => %+v %v", question, r, e)
		}
		return r
	}
	if r := ask("我的储蓄目标进度如何？"); len(r.Rows) != 2 || r.Metrics[0].Value != "350.00" || r.Metrics[1].Value != "300.00" {
		t.Fatalf("超额存入不能冲抵其他目标的差额 %+v", r)
	}
	if r := ask("旅游目标还差多少？"); len(r.Rows) != 1 || r.Rows[0].Cells[0] != "旅游" || r.Metrics[1].Value != "0.00" {
		t.Fatalf("同名分类不应干扰目标查询 %+v", r)
	}
	if r := ask("应急金预计什么时候完成？"); len(r.Rows) != 1 || r.Rows[0].Cells[0] != "应急金" || r.Notice == "" {
		t.Fatalf("初始资金不能用于推算速度 %+v", r)
	}
	if r := ask("应急金还有多少天？"); !strings.Contains(r.Summary, "0 天") {
		t.Fatalf("到期日应显示剩余零天 %+v", r)
	}
	if r := ask("旅游完成了吗？"); !strings.Contains(r.Summary, "已完成") {
		t.Fatalf("已完成状态不正确 %+v", r)
	}
	for _, question := range []string{"新车目标进度", "旅游和应急金的储蓄目标", "修改应急金目标", "储蓄目标-1元"} {
		if _, err = a.advise(context.Background(), advisorRequest{Question: question}, true, now); err == nil {
			t.Fatalf("目标不明、写入和错误金额须拒绝：%s", question)
		}
	}
	r, err := a.advise(context.Background(), advisorRequest{Question: "今年储蓄目标30000元，完成了多少？"}, true, now)
	if err != nil || len(r.Metrics) < 2 || r.Metrics[0].Value != "500.00" || r.Metrics[1].Value != "30000.00" {
		t.Fatalf("临时目标测算不受已存金额影响 %+v %v", r, err)
	}
}
