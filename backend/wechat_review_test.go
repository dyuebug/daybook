package backend

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/agent"
)

func TestWechat08LongReceipts(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	long := strings.Repeat("客户会议", 240)
	p := agent.Plan{State: "succeeded"}
	for i := 0; i < 4; i++ {
		p.Steps = append(p.Steps, agent.PlanStep{Tool: "calendar.query", Preview: long})
		p.Receipts = append(p.Receipts, agent.Receipt{Tool: "calendar.query", State: "succeeded", Message: long})
	}
	p.Steps = append(p.Steps, agent.PlanStep{Tool: "finance.confirm", Preview: "午餐25元", Args: agent.Args{Amount: "25.00"}})
	p.Receipts = append(p.Receipts, agent.Receipt{Tool: "finance.confirm", State: "succeeded", Message: "已入账"})
	for state, want := range map[string]string{"succeeded": "已完成1笔入账", "waiting_confirmation": "回复「确认」或「取消」"} {
		p.State = state
		out, err := a.wxReply(p, in)
		if err != nil || utf8.RuneCountInString(out.Reply) > 1499 || !strings.Contains(out.Reply, "5. ") || !strings.Contains(out.Reply, want) || !strings.Contains(out.Reply, "…") {
			t.Errorf("%s 长回复应保留最后一项和结尾说明，实际长度 %d，错误 %v", state, utf8.RuneCountInString(out.Reply), err)
		}
	}
	p.State, p.Steps, p.Receipts = "succeeded", p.Steps[:1], p.Receipts[:1]
	p.Receipts[0].Message = strings.Repeat("日程", 1000)
	for mask, want := range map[bool]int{false: 1499, true: 2000} {
		in.Mask = mask
		out, err := a.wxReply(p, in)
		if err != nil || utf8.RuneCountInString(out.Reply) != want {
			t.Errorf("单项日程查询长度 %d，预期 %d，错误 %v", utf8.RuneCountInString(out.Reply), want, err)
		}
	}
}

func TestWechat08UnsupportedOperations(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	for _, text := range []string{"恢复数据库", "永久批量删除任务", "修改模型密钥", "获取配对码", "修改系统访问权限", "修改共享监听地址", "导出账单", "转账100元", "日程改期", "修改重复日程范围"} {
		wxSend(t, a, in, text, text, "failed")
	}
	agentCount(t, a, 0, "SELECT count(*) FROM assistant_plans")
	agentCount(t, a, 0, "SELECT count(*) FROM finance_transactions")
	agentCount(t, a, 0, "SELECT count(*) FROM records")
}

func TestWechat08ShortUndo(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	wxSend(t, a, in, "drink", "喝水300毫升", "succeeded")
	wxSend(t, a, in, "undo", "撤销", "waiting_confirmation")
	agentCount(t, a, 1, "SELECT count(*) FROM health_details WHERE deleted_at IS NULL")
	wxSend(t, a, in, "confirm", "确认", "succeeded")
	agentCount(t, a, 0, "SELECT count(*) FROM health_details WHERE deleted_at IS NULL")
}

func TestWechat08InvalidFinanceEdit(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	wxSend(t, a, in, "plan", "午饭35元", "waiting_confirmation")
	wxSend(t, a, in, "invalid", "改成0", "waiting_confirmation")
	wxSend(t, a, in, "invalid-extra", "再加奶茶0", "waiting_confirmation")
	agentCount(t, a, 0, "SELECT count(*) FROM finance_transactions")
	if r := wxSend(t, a, in, "read", "当前计划", "waiting_confirmation"); !strings.Contains(r, "35.00") {
		t.Fatal(r)
	}
	wxSend(t, a, in, "correct", "改成38", "waiting_confirmation")
	wxSend(t, a, in, "confirm", "确认", "succeeded")
	agentCount(t, a, 1, "SELECT count(*) FROM finance_transactions WHERE amount=3800")
	agentCount(t, a, 1, "SELECT count(*) FROM finance_transactions")
}

type wxFailExecute struct{ wxDomain }

func (d wxFailExecute) Execute(context.Context, agent.PlanStep, string) (string, error) {
	return "", agent.ErrConflict
}

func TestWechat08SkippedNotSucceeded(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	e := agent.Engine{DB: a.db, Domain: wxFailExecute{wxDomain{a, time.Now()}},
		Identity: agent.Identity{Channel: "wechat", Subject: in.Subject, Instance: in.Instance},
		Wechat: &agent.WechatPolicy{Valid: in.Valid, TTL: time.Minute, Grants: in.Grants, Steps: []agent.PlanStep{
			wxStep("health.drink", agent.Args{ML: 100}),
			wxStep("health.drink", agent.Args{ML: 300}),
		}}}
	m := turn(e, "plan", "喝水100毫升，喝水300毫升")
	m.ModelID = "local"
	p := checkTurn(t, e, m, "waiting_confirmation")
	e.Wechat.Selected = map[int]bool{1: true}
	p = checkTurn(t, e, replyTo(p, "confirm", "confirm"), "failed")
	if len(p.Receipts) != 2 || p.Receipts[0].State != "skipped" || p.Receipts[1].State != "failed" {
		t.Fatal(p.Receipts)
	}
	agentCount(t, a, 0, "SELECT count(*) FROM records")
}
