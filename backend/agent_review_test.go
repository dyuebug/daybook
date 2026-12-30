package backend

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"daybook/backend/internal/agent"
	"daybook/backend/internal/testutil"
)

func TestAgentReviewLocalFollowUp(t *testing.T) {
	db := testutil.Open(t)
	e := newEngine(db)
	model := &fakePlanner{output: `{"steps":[]}`}
	e.Model = model
	var p agent.Plan
	for i, text := range []string{"支出", "25", "午餐"} {
		m := turn(e, fmt.Sprint(i), text)
		m.ModelID, m.ModelRevision, m.ConversationID = "fake", 7, p.ConversationID
		state := "waiting_input"
		if i == 2 {
			state = "waiting_confirmation"
		}
		p = checkTurn(t, e, m, state)
		if model.calls != 0 {
			t.Fatal("缺参命令的补充内容不应交给模型")
		}
	}
	if len(p.Steps) != 1 || p.Steps[0].Args.Amount != "25.00" || p.Steps[0].Args.Title != "午餐" {
		t.Fatal("本机补充未正确绑定金额和标题")
	}
	countRows07(t, db, "finance_transactions", 0)
	c := replyTo(p, "pay", "confirm")
	checkTurn(t, e, c, "succeeded")
	checkTurn(t, e, c, "succeeded")
	countRows07(t, db, "finance_transactions WHERE amount=2500", 1)

	p = checkTurn(t, e, turn(e, "incomplete", "收入"), "waiting_input")
	m := turn(e, "long", strings.Repeat("字", 2000))
	m.ConversationID = p.ConversationID
	if _, err := e.Handle(context.Background(), m); !errors.Is(err, agent.ErrInput) {
		t.Fatalf("拼接后超长应明确拒绝，实际 %v", err)
	}
	m.Text = "查看任务"
	checkTurn(t, e, m, "succeeded")
	p = checkTurn(t, e, turn(e, "compound", "查看任务；支出"), "waiting_input")
	m = turn(e, "amount", "35 午饭")
	m.ModelID, m.ModelRevision, m.ConversationID = "fake", 7, p.ConversationID
	p = checkTurn(t, e, m, "waiting_confirmation")
	if model.calls != 0 || len(p.Steps) != 2 || p.Steps[1].Args.Amount != "35.00" {
		t.Fatal("复合命令末尾的补充参数未留在本机")
	}
	countRows07(t, db, "finance_transactions", 1)
}

func TestAgentReviewNumericEvidence(t *testing.T) {
	db := testutil.Open(t)
	e := newEngine(db)
	for i, tc := range []struct{ text, amount, want string }{
		{"合成账单 -25 元", "25", "waiting_input"},
		{"合成账单 .5 元", "5", "waiting_input"},
		{"合成账单 1,200 元", "200", "waiting_input"},
		{"合成账单 1e-5 元", "1", "waiting_input"},
		{"合成账单 2028-02-29", "29", "waiting_input"},
		{"合成账单 2028-02-29，金额为 25 元", "25.00", "waiting_confirmation"},
		{"合成账单 25.5元", "25.50", "waiting_confirmation"},
	} {
		m := turn(e, fmt.Sprint(i), tc.text)
		m.ModelID, m.ModelRevision = "fake", 7
		e.Model = &fakePlanner{output: fmt.Sprintf(`{"steps":[{"tool":"finance.preview","args":{"kind":"expense","title":"合成","amount":%q}}]}`, tc.amount)}
		t.Run(fmt.Sprint(i), func(t *testing.T) { checkTurn(t, e, m, tc.want) })
	}
	countRows07(t, db, "finance_transactions", 0)
}

func TestAgentReviewConflictingSteps(t *testing.T) {
	db := testutil.Open(t)
	e := newEngine(db)
	p := checkTurn(t, e, turn(e, "a", "新建任务 原标题"), "waiting_confirmation")
	checkTurn(t, e, replyTo(p, "b", "confirm"), "succeeded")
	p = checkTurn(t, e, turn(e, "c", "修改任务 1 新标题；完成任务 1"), "waiting_input")
	if _, err := e.Handle(context.Background(), replyTo(p, "invalid", "confirm")); !errors.Is(err, agent.ErrConflict) {
		t.Fatal("不应确认冲突步骤")
	}
	countRows07(t, db, "records WHERE title='原标题'", 1)
	p = checkTurn(t, e, turn(e, "d", "新建任务 第二项"), "waiting_confirmation")
	checkTurn(t, e, replyTo(p, "e", "confirm"), "succeeded")
	p = checkTurn(t, e, turn(e, "f", "修改任务 1 新标题；完成任务 2"), "waiting_confirmation")
	checkTurn(t, e, replyTo(p, "g", "confirm"), "succeeded")
	countRows07(t, db, "records WHERE title='新标题'", 1)
	countRows07(t, db, "records WHERE title='第二项' AND done=1", 1)
	testutil.Save(t, db, Record{Kind: "habit", Title: "阅读", Date: "2024-01-01"})
	checkTurn(t, e, turn(e, "h", "打卡 阅读；打卡 阅读"), "waiting_input")
	countRows07(t, db, "habit_events", 0)
}

func TestAgentReviewEmptyIntent(t *testing.T) {
	db := testutil.Open(t)
	e := newEngine(db)
	e.Model = &fakePlanner{output: "{\n  \"steps\": [\n  ]\n}"}
	m := turn(e, "a", "不确定")
	m.ModelID, m.ModelRevision = "fake", 7
	checkTurn(t, e, m, "waiting_input")
	countRows07(t, db, "records", 0)
}
