package finance

import (
	"cmp"
	"database/sql"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"time"
)

type periodTotals struct {
	income, expense int64
	count           int
}

func (p *periodTotals) add(income, expense int64) {
	p.income += income
	p.expense += expense
	p.count++
}

func statFilter(q InsightQuery, flow string) map[string]string {
	f := insightFilter(q, "stats")
	if flow != "" {
		f["flow"] = flow
	}
	return f
}

// 百分比仅在输出时取一位小数，避免分子乘 1000 溢出。
func statPercent(n, d int64) string {
	if d <= 0 {
		return "—"
	}
	return new(big.Rat).Mul(big.NewRat(n, d), big.NewRat(100, 1)).FloatString(1) + "%"
}

func coreInsight(db *sql.DB, s State, q InsightQuery, out *Insight) error {
	if q.Kind == "budget" {
		return budgetInsight(s, q, out)
	}
	if q.Kind == "account" {
		return accountInsight(db, q, out)
	}
	out.Title = "收支总结"
	if q.Period == "year" {
		out.Title = "年度财务总结"
	} else if q.Period == "month" {
		out.Title = "月度财务总结"
	}
	if q.Kind == "comparison" {
		out.Title = "收支对比"
	}
	if q.ByCategory {
		out.Title = "分类消费"
	}
	for _, a := range s.Accounts {
		if a.ID == q.AccountID {
			out.Title = a.Name + " · " + out.Title
		}
	}
	flow := "expense"
	for _, c := range s.Categories {
		if c.ID == q.CategoryID {
			flow = c.Direction
			out.Title = c.Name + " · " + out.Title
		}
	}
	out.Basis = "仅统计纳入收支的账单，退款按发生日冲减支出。转账只计手续费，借贷只计利息。"
	current, err := readPeriod(db, s, q, out, flow)
	if err != nil {
		return err
	}
	if current.count == 0 {
		out.Notice, out.Signal = "所选时段没有符合条件的收支记录，数据不足。", "insufficient"
		return nil
	}
	net := current.income - current.expense
	out.Metrics = []InsightValue{
		{"收入", Money(current.income), true, statFilter(q, "income")},
		{"净支出", Money(current.expense), true, statFilter(q, "expense")},
		{"结余", Money(net), true, statFilter(q, "")},
	}
	if q.Kind == "comparison" {
		return compareInsight(db, s, q, out, current, flow)
	}
	switch {
	case net < 0:
		out.Signal, out.Summary = "deficit", "本期支出高于收入。"
	case net > 0:
		out.Signal, out.Summary = "surplus", "本期收入高于支出。"
	default:
		out.Signal, out.Summary = "even", "本期收支相抵。"
	}
	if q.ByCategory {
		out.Metrics = []InsightValue{out.Metrics[1]}
		out.Summary, out.Signal = "按一级分类汇总净支出，已扣除退款。", "category"
	} else if q.CategoryID != 0 {
		out.Summary = "按所选分类及其子分类汇总。"
		out.Signal = "category"
	}
	out.Summary += fmt.Sprintf("共有 %d 笔记录计入统计。", current.count)
	return nil
}

// 复用 Report 读取同一快照中的交易，汇总与图表共享 Totals 的计算口径。
func readPeriod(db *sql.DB, s State, q InsightQuery, out *Insight, flow string) (periodTotals, error) {
	var sum periodTotals
	report, err := Report(db, q.From, q.To)
	if err != nil {
		return sum, err
	}
	if q.Kind == "summary" && q.ByCategory {
		return expenseGroups(report.Items, s, q, out), nil
	}
	start, _ := time.Parse(time.DateOnly, q.From)
	monthly := start.AddDate(0, 0, 31).Format(time.DateOnly) <= q.To
	var part periodTotals
	var group InsightQuery
	flush := func() {
		if part.count == 0 {
			return
		}
		label := group.From
		if monthly {
			label = label[:7]
		}
		amount := part.expense
		if flow == "income" {
			amount = part.income
		}
		out.Chart = append(out.Chart, InsightValue{label, Money(amount), true, statFilter(group, flow)})
		out.Rows = append(out.Rows, InsightRow{[]string{label, Money(part.income), Money(part.expense), Money(part.income - part.expense)}, statFilter(group, "")})
	}
	for _, t := range report.Items {
		i, x := Totals(t)
		if (i == 0 && x == 0) || !insightMatch(t, s, q) {
			continue
		}
		sum.add(i, x)
		if q.Kind != "summary" {
			continue
		}
		// Report 按日期倒序，记录每一段有流水的日期，点击时限定到原查询范围。
		if t.Date < group.From || group.From == "" {
			flush()
			group, part = q, periodTotals{}
			group.From, group.To = t.Date, t.Date
			if monthly {
				group.From = max(q.From, t.Date[:7]+"-01")
				group.To = min(q.To, monthDay(t.Date, 31))
			}
		}
		part.add(i, x)
	}
	if q.Kind == "summary" && sum.count > 0 {
		flush()
		slices.Reverse(out.Chart)
		out.Columns = []string{"日期", "收入", "净支出", "结余"}
		out.MoneyColumns = []int{1, 2, 3}
		out.Basis += " 图表展示有记录日期的净支出。"
		if flow == "income" {
			out.Basis = "按统计口径汇总所选收入分类，图表仅展示有记录的日期。"
		}
	}
	return sum, nil
}

// 各分类共用本次报表。无分类的转账手续费和借款利息单列，保证合计可核对。
func expenseGroups(items []Transaction, s State, q InsightQuery, out *Insight) periodTotals {
	var sum periodTotals
	names := map[int64]string{0: "未分类费用"}
	parents := make(map[int64]int64)
	for _, c := range s.Categories {
		names[c.ID], parents[c.ID] = c.Name, c.ParentID
	}
	groups := make(map[int64]periodTotals)
	var ids []int64
	for _, t := range items {
		_, x := Totals(t)
		if x == 0 || !insightMatch(t, s, q) {
			continue
		}
		id := t.CategoryID
		if p := parents[id]; p != 0 {
			id = p
		}
		part, exists := groups[id]
		if !exists {
			ids = append(ids, id)
		}
		part.add(0, x)
		groups[id] = part
		sum.add(0, x)
	}
	slices.SortStableFunc(ids, func(a, b int64) int { return cmp.Compare(groups[b].expense, groups[a].expense) })
	out.Columns, out.MoneyColumns = []string{"分类", "笔数", "净支出"}, []int{2}
	for _, id := range ids {
		q.CategoryID = id
		filter := statFilter(q, "expense")
		if id == 0 {
			filter["categoryId"] = "0"
		}
		part := groups[id]
		value := Money(part.expense)
		out.Chart = append(out.Chart, InsightValue{names[id], value, true, filter})
		out.Rows = append(out.Rows, InsightRow{[]string{names[id], strconv.Itoa(part.count), value}, filter})
	}
	return sum
}

func accountInsight(db *sql.DB, q InsightQuery, out *Insight) error {
	if q.AccountID == 0 || q.CategoryID != 0 {
		return invalid
	}
	report, err := Report(db, q.From, q.To)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(report.Accounts, func(a Account) bool { return a.ID == q.AccountID })
	if index == -1 {
		return invalid
	}
	a := report.Accounts[index]
	out.Title = a.Name + " · 账户流水"
	out.Basis = "期末余额包含期初余额。流入和流出按实际账户变动计，含转账、借贷、校准及未计入收支统计的流水。"
	if q.To < a.OpeningDate {
		out.Notice, out.Signal = "该账户在所选时段尚未启用，无法提供余额和流水。", "insufficient"
		return nil
	}
	var in, spent int64
	count := 0
	for _, t := range report.Items {
		for _, entry := range t.Entries {
			if entry.AccountID != a.ID {
				continue
			}
			n := cents(entry.Delta)
			in += max(n, 0)
			spent += max(-n, 0)
			count++
			if count <= 20 {
				out.Rows = append(out.Rows, InsightRow{
					[]string{t.Date + " " + t.Time, t.Title, entry.Delta},
					map[string]string{"id": strconv.FormatInt(t.ID, 10)},
				})
			}
		}
	}
	incoming, outgoing := insightFilter(q, ""), insightFilter(q, "")
	incoming["flow"], outgoing["flow"] = "inflow", "outflow"
	out.Metrics = []InsightValue{
		{"期末余额", a.Balance, true, insightFilter(q, "")},
		{"流入", Money(in), true, incoming},
		{"流出", Money(spent), true, outgoing},
	}
	out.Columns, out.MoneyColumns = []string{"交易时间", "事项", "账户变动"}, []int{2}
	switch {
	case count == 0:
		out.Notice, out.Signal = "所选时段没有流水，余额按已有账目计算。", "insufficient"
	case in > spent:
		out.Summary, out.Signal = "本期资金净流入。", "inflow"
	case in < spent:
		out.Summary, out.Signal = "本期资金净流出。", "outflow"
	default:
		out.Summary, out.Signal = "本期资金进出相抵。", "even"
	}
	if count > 20 {
		out.Summary += fmt.Sprintf("共 %d 笔，表格显示最近 20 笔，点击卡片查看全部。", count)
	}
	return nil
}

func budgetInsight(s State, q InsightQuery, out *Insight) error {
	out.Title = "预算执行情况"
	if q.AccountID != 0 {
		out.Notice, out.Signal = "现有预算按账本或分类设置，请移除账户名称后查询。", "insufficient"
		return nil
	}
	out.Basis = "展示与查询时段重叠的预算。按每份预算完整起止日期和记账设置分别计算，退款冲减已用额，总预算和分类预算不相加。"
	out.Columns = []string{"预算", "周期", "额度", "已用", "剩余", "执行率", "状态"}
	out.MoneyColumns = []int{2, 3, 4}
	var exceeded, near int
	for _, b := range s.Budgets {
		if b.To < q.From || b.From > q.To || q.CategoryID != 0 && b.CategoryID != q.CategoryID {
			continue
		}
		amount, used := cents(b.Amount), cents(b.Used)
		status := "正常"
		switch {
		case used > amount:
			status = "超支"
			exceeded++
		case used == amount:
			status = "预算用尽"
			near++
		case used >= (amount*b.Threshold+99)/100:
			status = "接近预算"
			near++
		}
		f := insightFilter(InsightQuery{From: b.From, To: b.To, CategoryID: b.CategoryID}, "budget")
		out.Rows = append(out.Rows, InsightRow{
			[]string{b.Name, b.From + " 至 " + b.To, b.Amount, b.Used, Money(amount - used), statPercent(used, amount), status}, f,
		})
	}
	if len(out.Rows) == 0 {
		out.Notice, out.Signal = "没有匹配的预算。请先在预算页面设置相应时段和分类的预算。", "insufficient"
		return nil
	}
	out.Signal = "normal"
	if exceeded > 0 {
		out.Signal = "over"
	} else if near > 0 {
		out.Signal = "near"
	}
	out.Summary = fmt.Sprintf("共 %d 份预算，%d 份超支，%d 份已达提醒阈值或用尽。", len(out.Rows), exceeded, near)
	if len(out.Rows) == 1 {
		row := out.Rows[0]
		out.Metrics = []InsightValue{{"预算额度", row.Cells[2], true, row.Filter}, {"已用", row.Cells[3], true, row.Filter}, {"剩余", row.Cells[4], true, row.Filter}}
	}
	return nil
}

func compareInsight(db *sql.DB, s State, q InsightQuery, out *Insight, current periodTotals, flow string) error {
	out.Columns, out.MoneyColumns = []string{"对比", "参考区间", "收入", "收入变化", "净支出", "支出变化"}, []int{2, 4}
	out.Basis += " 变化率为本期与参考期之差除以参考期金额。参考期缺少账单或基数不为正时不计算变化率。"
	out.Summary = "表中列出参考期金额，以及本期相较参考期的变化率。"
	out.Signal = "insufficient"
	addChart := func(label string, period InsightQuery, p periodTotals) {
		if q.CategoryID == 0 || flow == "income" {
			out.Chart = append(out.Chart, InsightValue{label + "收入", Money(p.income), true, statFilter(period, "income")})
		}
		if flow == "expense" {
			out.Chart = append(out.Chart, InsightValue{label + "净支出", Money(p.expense), true, statFilter(period, "expense")})
		}
	}
	addChart("本期", q, current)
	for _, mode := range []string{"mom", "yoy"} {
		if q.Compare != "" && q.Compare != "both" && q.Compare != mode {
			continue
		}
		label := map[string]string{"mom": "环比", "yoy": "同比"}[mode]
		base := q
		base.From, base.To = comparisonDates(q.From, q.To, q.Period, s.Settings.MonthStart, mode == "yoy")
		if !validDate(base.From) || !validDate(base.To) {
			out.Notice += label + "参考期超出账本日期范围。"
			continue
		}
		before, err := readPeriod(db, s, base, out, flow)
		if err != nil {
			return err
		}
		rangeText := base.From + " 至 " + base.To
		if before.count == 0 {
			out.Rows = append(out.Rows, InsightRow{Cells: []string{label, rangeText, "—", "—", "—", "—"}})
			out.Notice += label + "参考期没有收支记录，数据不足。"
			continue
		}
		income := statPercent(current.income-before.income, before.income)
		expense := statPercent(current.expense-before.expense, before.expense)
		out.Rows = append(out.Rows, InsightRow{[]string{label, rangeText, Money(before.income), income, Money(before.expense), expense}, statFilter(base, "")})
		addChart(label+"参考期", base, before)
		if income != "—" || expense != "—" {
			out.Signal = "comparison"
		} else {
			out.Notice += label + "参考期缺少正数基数，无法计算变化率。"
		}
	}
	return nil
}

// 比较完整账期取上期全部日期，未完账期只比较同期。先锚定月初，再向短月最后一天收缩。
func comparisonDates(from, to, unit string, anchor int64, yearly bool) (string, string) {
	start, _ := time.Parse(time.DateOnly, from)
	end, _ := time.Parse(time.DateOnly, to)
	shift := func(d time.Time, months, day int) time.Time {
		first := time.Date(d.Year(), d.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
		return first.AddDate(0, 0, min(day, first.AddDate(0, 1, -1).Day())-1)
	}
	dates := func(a, b time.Time) (string, string) {
		return a.Format(time.DateOnly), b.Format(time.DateOnly)
	}
	span := map[string]int{"month": 1, "quarter": 3, "year": 12}[unit]
	if span == 0 {
		if yearly {
			return dates(shift(start, -12, start.Day()), shift(end, -12, end.Day()))
		}
		days := int(end.Sub(start)/(24*time.Hour)) + 1
		if unit == "week" {
			days = 7
		}
		return dates(start.AddDate(0, 0, -days), end.AddDate(0, 0, -days))
	}
	offset := -span
	if yearly {
		offset = -12
	}
	day := start.Day()
	if unit == "month" && anchor > 0 && anchor <= 31 && shift(start, 0, int(anchor)) == start {
		day = int(anchor)
	}
	prior := shift(start, offset, day)
	last := shift(start, offset+span, day).AddDate(0, 0, -1)
	if end.Before(shift(start, span, day).AddDate(0, 0, -1)) {
		until := shift(end, offset, end.Day())
		if until.Before(prior) || day != 1 {
			until = prior.AddDate(0, 0, int(end.Sub(start)/(24*time.Hour)))
		}
		if until.Before(last) {
			last = until
		}
	}
	return dates(prior, last)
}
