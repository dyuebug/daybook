package assistant

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/finance"
)

// 复杂交易必须完整匹配，避免把引用、计划或混合请求作为实际发生的资金变动。
const tradeAmount = `(` + moneyNumber + `)(?:元|块钱|块)?`

var (
	transferBefore = regexp.MustCompile(`^(?:从)?(.+?)转(?:账)?(?:了)?` + tradeAmount + `(?:到|至|给)(.+)$`)
	transferAfter  = regexp.MustCompile(`^(?:从)?(.+?)转(?:账)?(?:到|至|入|给)(.+?)` + tradeAmount + `$`)
	creditPayment  = regexp.MustCompile(`^(.+?)还(?:了)?(.+?)` + tradeAmount + `$`)
	refundID       = regexp.MustCompile(`^(?:账单)?#([0-9]+)(?:退款|退了|退回)` + tradeAmount + `$`)
	refundTitle    = regexp.MustCompile(`^(` + moneyDateExpr + `)的?([\p{Han}]{1,30}?)(?:退款|退了|退回)` + tradeAmount + `$`)
	loanEvent      = regexp.MustCompile(`^(借入|借出|借给|还给|收回借款)([\p{Han}]{2,10})` + tradeAmount + `$`)
)

func (t *ledgerTurn) wholeAccount(name string) int64 {
	id, rest, err := t.account(name)
	if err != nil || rest != "" {
		return 0
	}
	return id
}
func (t *ledgerTurn) complexTrade(text string) (string, bool, error) {
	text = strings.ReplaceAll(strings.Trim(text, " 。！!"), " ", "")
	if !strings.ContainsAny(text, "转还借退") {
		return "", false, nil
	}
	tr := finance.Transaction{RequestID: t.request, Date: t.now.Format(time.DateOnly), Time: t.now.Format("15:04")}
	var amount string
	switch {
	case refundID.MatchString(text):
		m := refundID.FindStringSubmatch(text)
		tr.OriginalTransactionID, _ = strconv.ParseInt(m[1], 10, 64)
		tr.Type, amount = "refund", m[2]
	case refundTitle.MatchString(text):
		m := refundTitle.FindStringSubmatch(text)
		day := ledgerDate(m[1], t.now)
		if day == "" {
			return moneyHelp, true, nil
		}
		r, err := finance.Report(t.DB, day, day)
		if err != nil {
			return "", true, err
		}
		for _, v := range r.Items {
			if v.Type != "expense" || v.Title != m[2] {
				continue
			}
			if tr.OriginalTransactionID != 0 {
				return "有多笔同名支出，请指定账单编号，如「#123退款10元」。", true, nil
			}
			tr.OriginalTransactionID = v.ID
		}
		if tr.OriginalTransactionID == 0 {
			return "没有找到对应支出，请指定账单编号。", true, nil
		}
		tr.Type, amount = "refund", m[3]
	case loanEvent.MatchString(text):
		m := loanEvent.FindStringSubmatch(text)
		if unsafeMoney.MatchString(text) || ambiguousNumber.MatchString(text) || uncertainMoney.MatchString(text) || otherDate.MatchString(text) || otherCurrency.MatchString(text) || strings.ContainsAny(m[2], "还借转欠") {
			return moneyHelp, true, nil
		}
		tr.Type = map[string]string{"借入": "borrow", "借出": "lend", "借给": "lend", "还给": "repay", "收回借款": "collect"}[m[1]]
		tr.Party, amount = m[2], m[3]
		tr.Title = kindName[tr.Type] + " · " + tr.Party
		tr.AccountID = t.Settings.DefaultAccountID
		if tr.Type == "borrow" || tr.Type == "collect" {
			tr.AccountID = t.Settings.IncomeAccountID
		}
		if tr.Type == "repay" || tr.Type == "collect" {
			expected := map[string]string{"repay": "borrow", "collect": "lend"}[tr.Type]
			var matches int
			for _, v := range t.Loans {
				if v.Type == expected && v.Party == tr.Party && v.Remaining != "0.00" {
					tr.LoanID = v.ID
					matches++
				}
			}
			if matches != 1 {
				return "未找到唯一的未结借款，请在个人记账中指定原借款。", true, nil
			}
		}
	case transferBefore.MatchString(text), transferAfter.MatchString(text), creditPayment.MatchString(text):
		m := transferBefore.FindStringSubmatch(text)
		credit := false
		if m == nil {
			m = transferAfter.FindStringSubmatch(text)
			if m == nil {
				m = creditPayment.FindStringSubmatch(text)
				credit = true
			}
			m[2], m[3] = m[3], m[2]
		}
		tr.AccountID, tr.ToAccountID = t.wholeAccount(m[1]), t.wholeAccount(m[3])
		if credit {
			for _, a := range t.Accounts {
				if a.ID == tr.ToAccountID && a.Nature != "liability" {
					tr.ToAccountID = 0
				}
			}
		}
		if tr.AccountID == 0 || tr.ToAccountID == 0 || tr.AccountID == tr.ToAccountID {
			return "没有入账，请写明两个不同的可用账户，如「银行卡转100元到微信」。", true, nil
		}
		tr.Type, amount = "transfer", m[2]
	default:
		if financialAction.MatchString(text) {
			return "没有入账。转账请写明两个账户，退款请写明原账单，如「#123退款10元」。", true, nil
		}
		return "", false, nil
	}
	n := parseMoney(amount)
	if n == 0 {
		return moneyHelp, true, nil
	}
	tr.Amount = finance.Money(n)
	item := draftItem{Inferred: []string{"date", "time"}}
	if tr.Type == "refund" {
		original, err := finance.Get(t.DB, tr.OriginalTransactionID)
		if err != nil || original.Type != "expense" || original.Deleted {
			return "没有找到对应支出，请指定账单编号。", true, nil
		}
		tr.AccountID, tr.CategoryID = original.AccountID, original.CategoryID
		tr.Title = "退款 · " + original.Title
		item.Inferred = append(item.Inferred, "accountId", "categoryId")
	} else if tr.Type != "transfer" {
		item.Inferred = append(item.Inferred, "accountId")
	} else {
		tr.Title = "转账"
	}
	item.Transaction = tr
	return t.preview([]draftItem{item}), true, nil
}
