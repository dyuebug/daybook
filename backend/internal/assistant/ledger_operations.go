package assistant

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"daybook/backend/internal/finance"
)

var kindName = map[string]string{"income": "收入", "expense": "支出", "transfer": "转账", "refund": "退款", "borrow": "借入", "lend": "借出", "repay": "还款", "collect": "收回借款"}

func (t *ledgerTurn) details(v finance.Transaction) string {
	fields := []string{v.Date}
	if v.CategoryID != 0 {
		fields = append(fields, t.categoryLabel(v.CategoryID))
	}
	acct := t.accountLabel(v.AccountID)
	if v.ToAccountID != 0 {
		acct += " → " + t.accountLabel(v.ToAccountID)
	}
	return strings.Join(append(fields, acct), " · ")
}

func (t *ledgerTurn) post(tr finance.Transaction) (string, error) {
	saved, err := finance.Save(t.DB, tr, t.source)
	if err != nil {
		return "", err
	}
	if saved.Deleted {
		return "该消息对应的账单已删除，没有重复入账。", nil
	}
	t.LastID, t.LastVersion, t.LastAt = saved.ID, saved.Version, t.now.Unix()
	prefix := "已记"
	if tr.ID != 0 {
		prefix = "已修改"
	}
	return fmt.Sprintf("%s%s #%d ¥%s「%s」\n%s", prefix, kindName[saved.Type], saved.ID, saved.Amount, saved.Title, t.details(saved)), nil
}

func (t *ledgerTurn) confirm(text string) (string, bool, error) {
	switch text {
	case "确认记账", "取消记账", "确认删除", "取消删除":
	default:
		return "", false, nil
	}
	if len(t.Pending) == 0 || t.now.Unix() >= t.Expires {
		t.Pending = nil
		return "当前没有有效的待确认操作，请重新发送原始请求。", true, nil
	}
	if strings.HasSuffix(text, "删除") != (t.Operation == "delete") {
		return "操作不匹配，没有修改账本。", true, nil
	}
	pending := t.Pending
	t.Pending = nil
	if strings.HasPrefix(text, "取消") {
		return "已取消，未修改账本。", true, nil
	}
	if t.Operation == "delete" {
		if err := finance.Change(t.DB, pending[0].ID, pending[0].Version, true); err != nil {
			return "未能删除：" + err.Error(), true, nil
		}
		t.LastID = 0
		return fmt.Sprintf("已删除账单 #%d。", pending[0].ID), true, nil
	}
	saved, err := finance.SaveMany(t.DB, pending, t.source)
	if err != nil {
		return "未能确认入账：" + err.Error(), true, nil
	}
	t.LastID = 0
	for _, tr := range saved {
		if tr.Deleted {
			return "原消息已处理过，其中部分账单已删除。请在个人记账中核对。", true, nil
		}
	}
	return fmt.Sprintf("已确认并记入 %d 笔账单。", len(saved)), true, nil
}

var batchComma = regexp.MustCompile(`,([\p{Han}¥￥])`)
var splitSeparator = regexp.MustCompile(`[，；;、\n]|, +`)

func (t *ledgerTurn) splitBatch(text string) (string, bool) {
	// 保留 1,000 等金额中的千位逗号。
	parts := splitSeparator.Split(batchComma.ReplaceAllString(text, "，$1"), 10)
	if len(parts) < 2 || len(parts) > 8 {
		return "", false
	}
	var batch []finance.Transaction
	for _, part := range parts {
		part = strings.TrimSpace(part)
		r, ok, err := t.localEvent(part, false)
		if !ok || err != nil {
			return "", false
		}
		tr, err := t.build(r, part, false)
		if err != nil {
			return err.Error(), true
		}
		tr.RequestID = fmt.Sprintf("%s-%d", t.request, len(batch))
		batch = append(batch, tr)
	}
	t.Pending = batch
	t.Operation = "save"
	t.Expires = t.now.Add(10 * time.Minute).Unix()
	var b strings.Builder
	fmt.Fprintf(&b, "请核对以下 %d 笔，10 分钟内回复「确认记账」或「取消记账」", len(batch))
	for _, tr := range batch {
		fmt.Fprintf(&b, "\n%s ¥%s「%s」 · %s", kindName[tr.Type], tr.Amount, tr.Title, t.details(tr))
	}
	return b.String(), true
}

var (
	editAmount = regexp.MustCompile(`^(?:上一笔|刚才)(?:的)?金额(?:写错了?[，, ]*)?(?:改成|改为|是) *(` + moneyNumber + `) *(?:元|块钱|块)?$`)
	editField  = regexp.MustCompile(`^(?:上一笔|刚才)(?:的)?(分类|账户)?(?:改成|改为|是用|是)(.+?)(支付的|付的)?$`)
)

func (t *ledgerTurn) correct(text string) (string, bool, error) {
	del := text == "删除上一笔" || text == "撤销上一笔"
	value, field := editAmount.FindStringSubmatch(text), editField.FindStringSubmatch(text)
	if !del && value == nil && field == nil {
		return "", false, nil
	}
	if t.LastID == 0 || t.now.Unix()-t.LastAt > 24*60*60 {
		return "找不到本渠道 24 小时内唯一的上一笔账单。", true, nil
	}
	tr, err := finance.Get(t.DB, t.LastID)
	if err != nil || tr.Deleted || tr.Version != t.LastVersion || tr.Source != t.source {
		return "上一笔账单已变化，请在个人记账中核对。", true, nil
	}
	if del {
		t.Pending = []finance.Transaction{{ID: tr.ID, Version: tr.Version}}
		t.Operation = "delete"
		t.Expires = t.now.Add(10 * time.Minute).Unix()
		return fmt.Sprintf("将删除 #%d「%s」¥%s。10 分钟内回复「确认删除」或「取消删除」。", tr.ID, tr.Title, tr.Amount), true, nil
	}
	if tr.Type != "income" && tr.Type != "expense" {
		return "请在个人记账中修改这类关联交易。", true, nil
	}
	if value != nil {
		amount := parseMoney(value[1])
		if amount == 0 {
			return moneyHelp, true, nil
		}
		tr.Amount = finance.Money(amount)
	} else {
		name := strings.TrimSpace(field[2])
		cat := t.category(tr.Type, name)
		id, rest, e := t.account(name)
		switch {
		case field[1] != "分类" && id != 0 && rest == "" && e == nil:
			tr.AccountID = id
		case field[1] != "账户" && field[3] == "" && cat != 0:
			tr.CategoryID = cat
		default:
			return "没有修改，请写明已启用的账户或分类，如「上一笔分类改成餐饮/午餐」。", true, nil
		}
	}
	tr.RuleKeyword = ""
	answer, err := t.post(tr)
	return answer, true, err
}
