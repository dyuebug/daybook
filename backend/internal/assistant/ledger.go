package assistant

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/records"
)

const (
	moneyDateExpr = `今天|昨天|前天|[0-9]{4}-[0-9]{2}-[0-9]{2}`
	moneyNumber   = `(?:[0-9]{1,3}(?:,[0-9]{3})+|[0-9]+)(?:\.[0-9]{1,2})?`
	moneyExpense  = `花了|支出|消费|付款|支付|付了`
	moneyIncome   = `到账|收入|赚了|收到`
	moneyHelp     = "没有入账。请逐笔发送明确的人民币金额和事项，例如 /expense 昨天 25 #餐饮 午饭 或 /income 8000 #工资 十二月工资。"
)

var (
	moneyDate    = regexp.MustCompile(moneyDateExpr)
	moneyLiteral = regexp.MustCompile(moneyNumber)
	moneyToken   = regexp.MustCompile(`^` + moneyNumber + `$`)
	moneyVerb    = regexp.MustCompile(moneyExpense + `|` + moneyIncome + `|买了`)
	yuan         = regexp.MustCompile(`(?:人民币|[¥￥]) *(` + moneyNumber + `)|(` + moneyNumber + `) *(?:元|块)`)
	incoming     = regexp.MustCompile(moneyIncome)
	moneyPrefix  = regexp.MustCompile(`^(?:请)?(?:帮我)?(?:记账|记一笔)[：:，, ]*`)
	// 只在完整短句中离线执行，要求明确单位，避免把数量或普通笔记当成钱。
	shortMoney = regexp.MustCompile(`^(` + moneyDateExpr +
		`)? *([\p{Han}]{1,16}) *(` + moneyExpense + `|` + moneyIncome + `) *(` + moneyNumber + `) *(?:元|块钱|块)[。！!]?$`)
	unsafeMoney = regexp.MustCompile(`[?？“”‘’"'《》「」\r\n$€£a-zA-Z]|不|没|别|无须|吗|呢|么|如何|多少|是否|为啥|谁|问|如果|假设|假如|比如|例如|举例|示例|解释|说|你|他|她|朋友|` +
		`计划|预计|打算|准备|预算|可能|大概|大约|待办|笔记|提醒|任务|查|删除|修改|取消|撤销|退回|退款|转账|明天|后天|昨晚|上周|上月|去年|本月|每月|每天|之前|以前|` +
		`多笔|两笔|合计|总共|分别|美元|美金|日元|欧元|港币|港元|韩元|英镑|外币|上个|下个|星期|上次|例子|转述|假定|假若|要是|若是|能否|似乎|将要|将会|应该|需要|估计|预估|未|想要`)
)

func ledgerMessage(text string) bool {
	command, _, _ := strings.Cut(text, " ")
	switch command {
	case "/income", "/expense", "/ledger":
		return true
	}
	return strings.Contains(text, "记账") || strings.Contains(text, "入账") ||
		moneyVerb.MatchString(text) && moneyLiteral.MatchString(text)
}

func ledgerDate(day string, now time.Time) string {
	switch day {
	case "", "今天":
		return now.Format(time.DateOnly)
	case "昨天":
		return now.AddDate(0, 0, -1).Format(time.DateOnly)
	case "前天":
		return now.AddDate(0, 0, -2).Format(time.DateOnly)
	}
	if !records.ValidDate(day) || day > now.Format(time.DateOnly) {
		return ""
	}
	return day
}

func parseMoney(raw string) float64 {
	if !moneyToken.MatchString(raw) {
		return 0
	}
	value, err := strconv.ParseFloat(strings.ReplaceAll(raw, ",", ""), 64)
	if err != nil || value > 1e9 {
		return 0
	}
	return value
}

func (a *Service) createMoney(kind, args string, now time.Time) (string, bool, error) {
	parts := strings.Fields(args)
	r := records.Record{Kind: kind, Date: now.Format(time.DateOnly)}
	if len(parts) > 0 && moneyDate.MatchString(parts[0]) {
		r.Date = ledgerDate(parts[0], now)
		parts = parts[1:]
	}
	if r.Date == "" || len(parts) < 2 || strings.ContainsAny(args, "\r\n") {
		return "", true, errors.New(moneyHelp)
	}
	raw := parts[0]
	for _, unit := range []string{"元", "块钱", "块"} {
		if value, ok := strings.CutSuffix(raw, unit); ok {
			raw = value
			break
		}
	}
	r.Amount = parseMoney(raw)
	parts = parts[1:]
	if tag, ok := strings.CutPrefix(parts[0], "#"); ok {
		if tag == "" || len(parts) < 2 {
			return "", true, errors.New(moneyHelp)
		}
		r.Tag, parts = tag, parts[1:]
	}
	r.Title = strings.Join(parts, " ")
	if r.Amount == 0 || yuan.MatchString(r.Title) || strings.Contains(r.Title, "/expense") || strings.Contains(r.Title, "/income") {
		return "", true, errors.New(moneyHelp)
	}
	return a.saveMoney(r)
}

func (a *Service) localMoney(text string, now time.Time) (string, bool, error) {
	m := shortMoney.FindStringSubmatch(moneyPrefix.ReplaceAllString(text, ""))
	if m == nil || unsafeMoney.MatchString(text) || nonActionRequest.MatchString(text) || moneyVerb.MatchString(m[2]) || moneyDate.MatchString(m[2]) {
		return "", false, nil
	}
	r := records.Record{Date: ledgerDate(m[1], now), Title: m[2], Kind: "expense", Amount: parseMoney(m[4])}
	if incoming.MatchString(m[3]) {
		r.Kind = "income"
	}
	if r.Date == "" || r.Amount == 0 {
		return moneyHelp, true, nil
	}
	return a.saveMoney(r)
}

// 从原文独立核对方向、日期和唯一金额。模型只负责抽取字段，不能补写事实。
func (a *Service) modelMoney(i agentAction, text string, now time.Time) (string, bool, error) {
	verbs := moneyVerb.FindAllString(text, 2)
	if unsafeMoney.MatchString(text) || nonActionRequest.MatchString(strings.TrimSpace(text)) ||
		len(verbs) != 1 || incoming.MatchString(verbs[0]) != (i.Action == "income") {
		return moneyHelp, true, nil
	}
	day := moneyDate.FindString(text)
	date := ledgerDate(day, now)
	if date == "" || i.Date != "" && date != ledgerDate(i.Date, now) {
		return moneyHelp, true, nil
	}
	text = strings.Replace(text, day, "", 1)
	m := yuan.FindStringSubmatch(text)
	if m == nil || parseMoney(m[1]+m[2]) != i.Amount {
		return moneyHelp, true, nil
	}
	rest := strings.Replace(text, m[0], "", 1)
	if moneyDate.MatchString(rest) || strings.ContainsAny(rest, "0123456789０１２３４５６７８９.+-负万亿") ||
		!strings.Contains(rest, strings.TrimSpace(i.Title)) || !strings.Contains(rest, i.Tag) || !strings.Contains(rest, i.Body) {
		return moneyHelp, true, nil
	}
	return a.saveMoney(records.Record{Kind: i.Action, Date: date, Title: i.Title, Amount: i.Amount, Tag: i.Tag, Body: i.Body})
}

func (a *Service) saveMoney(r records.Record) (string, bool, error) {
	if strings.TrimSpace(r.Tag) == "" {
		r.Tag = moneyCategory(r.Kind, strings.TrimSpace(r.Title))
	}
	if err := records.Save(a.DB, &r); err != nil {
		return "", true, err
	}
	name := "支出"
	if r.Kind == "income" {
		name = "收入"
	}
	return fmt.Sprintf("已记%s #%d ¥%.2f「%s」\n%s · %s", name, r.ID, r.Amount, r.Title, r.Date, r.Tag), true, nil
}

// 只对含义明确的常见事项默认分类，保留用户显式输入的分类。
func moneyCategory(kind, title string) string {
	if kind == "income" {
		switch title {
		case "工资", "月薪", "薪水":
			return "工资"
		case "奖金", "年终奖":
			return "奖金"
		}
		return ""
	}
	switch title {
	case "早饭", "早餐", "午饭", "午餐", "晚饭", "晚餐", "咖啡", "奶茶", "外卖", "夜宵":
		return "餐饮"
	case "地铁", "公交", "打车", "出租车", "高铁", "加油", "停车费":
		return "交通"
	case "房租", "电费", "水费", "燃气费", "物业费":
		return "居住"
	}
	return ""
}

func (a *Service) ledgerSummary(month string, now time.Time) (string, bool, error) {
	if month == "" {
		month = now.Format("2006-01")
	}
	start, err := time.Parse("2006-01", month)
	if err != nil || !records.ValidDate(month+"-01") {
		return "", true, errors.New("请使用 /ledger 或 /ledger YYYY-MM 查看月度收支")
	}
	s, err := records.Summary(a.DB, month+"-01", start.AddDate(0, 1, -1).Format(time.DateOnly))
	if err != nil {
		return "", true, err
	}
	return fmt.Sprintf("%s 月度收支\n收入 ¥%.2f · 支出 ¥%.2f · 结余 ¥%.2f", month, s.Income, s.Expense, s.Balance), true, nil
}
