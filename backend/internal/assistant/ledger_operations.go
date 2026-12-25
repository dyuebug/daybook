package assistant

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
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

func (t *ledgerTurn) receipt(saved finance.Transaction, edited bool) string {
	if saved.Deleted {
		return "该消息对应的账单已删除，没有重复入账。"
	}
	t.LastID, t.LastVersion, t.LastAt = saved.ID, saved.Version, t.now.Unix()
	prefix := "已记"
	if edited {
		prefix = "已修改"
	}
	return fmt.Sprintf("%s%s #%d ¥%s「%s」\n%s", prefix, kindName[saved.Type], saved.ID, saved.Amount, saved.Title, t.details(saved))
}

func (t *ledgerTurn) confirm(text string) (string, bool, error) {
	switch text {
	case "确认记账", "取消记账", "确认删除", "取消删除":
	default:
		return "", false, nil
	}
	if len(t.Pending) == 0 || t.now.Unix() >= t.Expires {
		t.Pending, t.Inferred = nil, nil
		return "当前没有有效的待确认操作，请重新发送原始请求。", true, nil
	}
	if strings.HasSuffix(text, "删除") != (t.Operation == "delete") {
		return "操作不匹配，没有修改账本。", true, nil
	}
	pending := t.Pending
	t.Pending, t.Inferred = nil, nil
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
	if len(saved) == 1 {
		return t.receipt(saved[0], pending[0].ID != 0), true, nil
	}
	t.LastID = 0
	for _, tr := range saved {
		if tr.Deleted {
			return "原消息已处理过，其中部分账单已删除。请在个人记账中核对。", true, nil
		}
	}
	return fmt.Sprintf("已确认并记入 %d 笔账单。", len(saved)), true, nil
}

var draftCommand = regexp.MustCompile(`^(删除|修改)第([1-8])笔(?:[ ：:]+(.+))?$`)
var inferredNames = map[string]string{"date": "日期", "time": "时间", "type": "类型", "accountId": "账户", "categoryId": "分类"}

func (t *ledgerTurn) preview(items []draftItem) string {
	t.Pending = nil
	t.Inferred = nil
	for i, item := range items {
		tr := item.Transaction
		if len(items) > 1 {
			tr.RequestID = fmt.Sprintf("%s-%d", t.request, i)
		}
		t.Pending = append(t.Pending, tr)
		t.Inferred = append(t.Inferred, item.Inferred)
	}
	t.Operation = "save"
	t.Expires = t.now.Add(10 * time.Minute).Unix()
	return t.previewText()
}

func (t *ledgerTurn) previewText() string {
	var b strings.Builder
	fmt.Fprintf(&b, "请核对以下 %d 笔，尚未入账。10 分钟内回复「确认记账」或「取消记账」。", len(t.Pending))
	if t.Pending[0].ID != 0 {
		fmt.Fprintf(&b, "将修改账单 #%d。", t.Pending[0].ID)
	}
	for i, tr := range t.Pending {
		fmt.Fprintf(&b, "\n%d. %s ¥%s「%s」\n%s · %s", i+1, kindName[tr.Type], tr.Amount, tr.Title, t.details(tr), tr.Time)
		if tr.Merchant != "" {
			fmt.Fprintf(&b, " · 商家 %s", tr.Merchant)
		}
		if tr.Note != "" {
			fmt.Fprintf(&b, " · 备注 %s", tr.Note)
		}
		for _, tag := range tr.Tags {
			fmt.Fprintf(&b, " #%s", tag)
		}
		if i < len(t.Inferred) && len(t.Inferred[i]) > 0 {
			labels := []string{}
			for _, k := range t.Inferred[i] {
				labels = append(labels, inferredNames[k])
			}
			fmt.Fprintf(&b, "（推断 %s）", strings.Join(labels, "、"))
		}
	}
	if t.Pending[0].ID == 0 && (t.Pending[0].Type == "income" || t.Pending[0].Type == "expense") {
		b.WriteString("\n可发「修改第1笔 早餐15元」重新描述，或「删除第1笔」移除草稿。")
	}
	if len([]rune(b.String())) > 3000 {
		t.Pending, t.Inferred = nil, nil
		return "预览太长，请拆开发送，未入账。"
	}
	return b.String()
}

func (t *ledgerTurn) editDraft(ctx context.Context, text, model string) (string, error) {
	m := draftCommand.FindStringSubmatch(text)
	n, _ := strconv.Atoi(m[2])
	if t.Operation != "save" || n > len(t.Pending) || t.now.Unix() >= t.Expires || len(t.Pending) != len(t.Inferred) {
		return "没有对应的有效草稿，请重新发送。", nil
	}
	i := n - 1
	old := t.Pending[i]
	if old.ID != 0 || old.Type != "income" && old.Type != "expense" {
		return "此操作请取消后重新发送。", nil
	}
	if m[1] == "删除" && m[3] == "" {
		t.Pending = append(t.Pending[:i], t.Pending[i+1:]...)
		t.Inferred = append(t.Inferred[:i], t.Inferred[i+1:]...)
		if len(t.Pending) == 0 {
			return "已取消，未修改账本。", nil
		}
	} else if m[1] == "修改" && m[3] != "" {
		result, err := t.parseDrafts(ctx, m[3], model, false)
		if err != nil || len(result.Items) != 1 {
			return "请完整描述一笔收支，原草稿未变。", nil
		}
		item := result.Items[0]
		item.Transaction.RequestID = old.RequestID
		t.Pending[i], t.Inferred[i] = item.Transaction, item.Inferred
	} else {
		return "请发送「修改第1笔 早餐15元」或「删除第1笔」。", nil
	}
	return t.previewText(), nil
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
	return t.preview([]draftItem{{Transaction: tr}}), true, nil
}
