package assistant

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"daybook/backend/internal/finance"
)

func (t *ledgerTurn) periodStart(anchor time.Time, offset int) time.Time {
	first := time.Date(anchor.Year(), anchor.Month()+time.Month(offset), 1, 0, 0, 0, 0, anchor.Location())
	days := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(int(t.Settings.MonthStart), days)-1)
}

func (t *ledgerTurn) monthStart() time.Time {
	start := t.periodStart(t.now, 0)
	if start.After(t.now) {
		start = t.periodStart(t.now, -1)
	}
	return start
}

func (t *ledgerTurn) month(args string) (string, error) {
	start := t.monthStart()
	if args != "" {
		d, err := time.ParseInLocation("2006-01", args, t.now.Location())
		if err != nil {
			return "", errors.New("月份格式应为 YYYY-MM")
		}
		start = t.periodStart(d, 0)
	}
	return t.summary(start, t.periodStart(start, 1).AddDate(0, 0, -1), 0, 0)
}

func (t *ledgerTurn) summary(start, end time.Time, account, category int64) (string, error) {
	from, to := start.Format(time.DateOnly), end.Format(time.DateOnly)
	r, err := finance.Report(t.DB, from, to)
	if err != nil {
		return "", err
	}
	var income, expense int64
	label := from + " 至 " + to
	if account != 0 {
		label += " · " + t.accountLabel(account)
	}
	cats := map[int64]bool{category: true}
	if category != 0 {
		label += " · " + t.categoryLabel(category)
		for _, c := range t.Categories {
			if c.ParentID == category {
				cats[c.ID] = true
			}
		}
	}
	for _, tr := range r.Items {
		if account != 0 && account != tr.AccountID || category != 0 && !cats[tr.CategoryID] {
			continue
		}
		i, x := finance.Totals(tr)
		income += i
		expense += x
	}
	return fmt.Sprintf("%s\n收入 ¥%s · 支出 ¥%s · 结余 ¥%s", label, finance.Money(income), finance.Money(expense), finance.Money(income-expense)), nil
}

var (
	queryCue    = regexp.MustCompile(`多少|统计|查账|查询|汇总|账单|收支|余额|^(?:上个?月|这个月|本月|今天|今日|昨天|最?近[7七]天).*(?:收入|支出)$`)
	queryTokens = regexp.MustCompile(`(?:帮我|请|一下|查查|查询|看看|查账|余额|统计|汇总|收支|收入|支出|今天|今日|昨天|上个?月|这个月|本月|最?近[7七]天|花费|花了|消费了?|合计|总共|一共|多少|多少钱|账单|有|钱|的|是|[?？。 ])`)
)

func (t *ledgerTurn) query(text string) (string, bool, error) {
	if !queryCue.MatchString(text) || moneyCandidate(text) {
		return "", false, nil
	}
	account, rest, e := t.account(text)
	if e != nil {
		return e.Error(), true, nil
	}
	if strings.Contains(rest, "余额") {
		for _, a := range t.Accounts {
			if a.ID == account {
				return fmt.Sprintf("%s 当前余额 ¥%s", a.Name, a.Balance), true, nil
			}
		}
		return "请写明需要查询余额的账户，如「微信余额」。", true, nil
	}
	start, end := t.monthStart(), t.now
	switch {
	case strings.Contains(rest, "上个月") || strings.Contains(rest, "上月"):
		start, end = t.periodStart(start, -1), start.AddDate(0, 0, -1)
	case strings.Contains(rest, "近七天") || strings.Contains(rest, "近7天"):
		start = end.AddDate(0, 0, -6)
	case strings.Contains(rest, "今天") || strings.Contains(rest, "今日"):
		start = end
	case strings.Contains(rest, "昨天"):
		start = end.AddDate(0, 0, -1)
		end = start
	}
	var category int64
	if name := queryTokens.ReplaceAllString(rest, ""); name != "" {
		category = t.category("expense", name)
		if category == 0 {
			category = t.category("income", name)
		}
		if category == 0 {
			return "请写明账期和已有分类，如「本月餐饮花了多少」。", true, nil
		}
	}
	answer, err := t.summary(start, end, account, category)
	return answer, true, err
}
