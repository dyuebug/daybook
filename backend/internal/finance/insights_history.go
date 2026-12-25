package finance

import (
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const anomalyMinSamples = 5

// 用中位数的两倍保留偶数样本的半分精度，判定时不先四舍五入。
func twiceMedian(values []int64) int64 {
	slices.Sort(values)
	n := len(values)
	return values[(n-1)/2] + values[n/2]
}

// 仅选择已结束的三个账期。每次都按原始账期锚点重算，避免短月造成日期漂移。
func forecastDates(today string, anchor int64) [4]string {
	first, _ := time.Parse(time.DateOnly, today[:7]+"-01")
	if today < monthDay(today, anchor) {
		first = first.AddDate(0, -1, 0)
	}
	var dates [4]string
	for i := range dates {
		dates[i] = monthDay(first.AddDate(0, i-3, 0).Format(time.DateOnly), anchor)
	}
	return dates
}

func historyInsight(db *sql.DB, s State, q InsightQuery, out *Insight) error {
	out.Signal = "insufficient"
	out.Title = map[string]string{
		"fixed": "固定支出", "anomaly": "消费异常分析", "savings": "储蓄目标进度", "forecast": "下个账期支出预测",
	}[q.Kind]
	for _, c := range s.Categories {
		if c.ID == q.CategoryID {
			out.Title = c.Name + " · " + out.Title
		}
	}
	for _, a := range s.Accounts {
		if a.ID == q.AccountID {
			out.Title = a.Name + " · " + out.Title
		}
	}
	if q.Kind == "savings" && q.Target <= 0 {
		if len(q.Goals) != 0 {
			savedGoalsProgress(q.Goals, out)
			return nil
		}
		out.Notice = "请先创建储蓄目标，或写明目标金额按期间结余测算，例如「今年储蓄目标 30000 元，完成了多少？」"
		return nil
	}
	if q.Kind == "forecast" {
		return spendingForecast(db, s, q, out)
	}
	from := q.From
	if q.Kind == "anomaly" {
		start, _ := time.Parse(time.DateOnly, q.From)
		from = max("1900-01-01", start.AddDate(0, 0, -90).Format(time.DateOnly))
	}
	report, err := Report(db, from, q.To)
	if err != nil {
		return err
	}
	items := slices.DeleteFunc(report.Items, func(t Transaction) bool { return !insightMatch(t, s, q) })
	switch q.Kind {
	case "fixed":
		fixedSpending(items, q, out)
	case "anomaly":
		spendingAnomalies(items, q, out)
	case "savings":
		savingsProgress(items, q, out)
	default:
		return invalid
	}
	return nil
}

func historyRow(t Transaction, amounts ...string) InsightRow {
	f := map[string]string{"from": t.Date, "to": t.Date, "id": strconv.FormatInt(t.ID, 10)}
	return InsightRow{Cells: append([]string{t.Date, t.Title}, amounts...), Filter: f}
}

// 明细接口单次接受至多 100 个 ID。超过上限时提供分组入口，避免截断结果。
const detailBatchSize = 100

type historyGroup struct {
	total   int64
	ids     []string
	batches []int64
}

func (g *historyGroup) add(id, amount int64) {
	if len(g.ids)%detailBatchSize == 0 {
		g.batches = append(g.batches, 0)
	}
	g.ids = append(g.ids, strconv.FormatInt(id, 10))
	g.total += amount
	g.batches[len(g.batches)-1] += amount
}

func (g *historyGroup) details(q InsightQuery, out *Insight, label string) map[string]string {
	for i, amount := range g.batches {
		start := i * detailBatchSize
		end := min(start+detailBatchSize, len(g.ids))
		f := insightFilter(q, "stats")
		f["ids"] = strings.Join(g.ids[start:end], ",")
		if len(g.batches) == 1 {
			return f
		}
		name := fmt.Sprintf("%s %d–%d 笔", label, start+1, end)
		out.Chart = append(out.Chart, InsightValue{name, Money(amount), true, f})
	}
	return nil
}

func fixedSpending(items []Transaction, q InsightQuery, out *Insight) {
	out.Basis = "与统计页一致，按周期任务生成及已关联订阅且计入统计的实际支出计算。占比以退款前总支出为分母，含手续费和还款利息。"
	var fixed, gross historyGroup
	for _, t := range items {
		_, amount := totals(t)
		if amount <= 0 {
			continue
		}
		gross.add(t.ID, amount)
		if t.Source == "schedule" || t.SubscriptionID != 0 {
			fixed.add(t.ID, amount)
			if len(out.Rows) < 20 {
				out.Rows = append(out.Rows, historyRow(t, Money(amount)))
			}
		}
	}
	if gross.total == 0 {
		out.Notice = "这段时间没有计入统计的支出，无法计算固定支出占比。"
		return
	}
	filter := fixed.details(q, out, "固定支出")
	out.Metrics = []InsightValue{
		{"固定支出", Money(fixed.total), true, filter},
		{"退款前总支出", Money(gross.total), true, gross.details(q, out, "总支出")},
		{"固定支出占比", statPercent(fixed.total, gross.total), false, filter},
	}
	if len(out.Chart) > 0 {
		out.Basis += " 点击图表可按时间倒序分组查看明细。"
	}
	count := len(fixed.ids)
	if count == 0 {
		out.Notice = "这段时间还没有周期任务支出或已关联订阅的付款，手动记录的重复消费未计入固定支出。"
		return
	}
	out.Columns, out.MoneyColumns = []string{"日期", "事项", "固定支出"}, []int{2}
	out.Signal = "fixed"
	out.Summary = fmt.Sprintf("共 %d 笔固定支出，按时间从近到远列出。", count)
	if count > len(out.Rows) {
		out.Notice = "仅列出最近 20 笔，合计包含全部固定支出。"
	}
}

func savingsProgress(items []Transaction, q InsightQuery, out *Insight) {
	out.Basis = "目标金额取自本次提问，不保存。以期间统计收入减去净支出计算结余，转账本金和期初余额不计入。负结余时进度按零计，缺口包含当期赤字。"
	var income, expense int64
	seen := false
	for _, t := range items {
		i, e := totals(t)
		income += i
		expense += e
		seen = seen || i != 0 || e != 0
	}
	if !seen {
		out.Notice = "这段时间没有可统计的收支，无法计算储蓄进度。"
		return
	}
	saved := income - expense
	filter := insightFilter(q, "stats")
	out.Metrics = []InsightValue{
		{"期间结余", Money(saved), true, filter},
		{"储蓄目标", Money(q.Target), true, nil},
		{"距目标还差", Money(max(q.Target-saved, 0)), true, filter},
		{"完成进度", statPercent(max(0, saved), q.Target), false, filter},
	}
	out.Chart = []InsightValue{{"统计收入", Money(income), true, statFilter(q, "income")}, {"净支出", Money(expense), true, statFilter(q, "expense")}}
	out.Signal = "progress"
	switch {
	case saved >= q.Target:
		out.Signal = "reached"
		out.Summary = "这段时间的结余已达到目标。"
	case saved < 0:
		out.Summary = "这段时间的支出超过收入。"
	default:
		out.Summary = "这段时间的结余还未达到目标。"
	}
}

func spendingAnomalies(items []Transaction, q InsightQuery, out *Insight) {
	out.Basis = "取查询开始日前 90 天同一分类至少 5 笔计入统计的消费。单笔超过历史中位数的 3 倍时标记为偏高。按退款前金额比较，结果仅供核对。"
	items = slices.DeleteFunc(items, func(t Transaction) bool { return t.Type != "expense" || !t.IncludeInStats })
	// Report 按日期倒序。切分后基准样本不含查询时段的交易。
	split := len(items)
	for i, t := range items {
		if t.Date < q.From {
			split = i
			break
		}
	}
	current := items[:split]
	history := map[int64][]int64{}
	for _, t := range items[split:] {
		history[t.CategoryID] = append(history[t.CategoryID], cents(t.Amount))
	}
	if len(current) == 0 {
		out.Notice = "这段时间没有可供分析的消费记录。"
		return
	}
	thresholds := map[int64]int64{}
	for id, sample := range history {
		if len(sample) >= anomalyMinSamples {
			thresholds[id] = 3 * twiceMedian(sample)
		}
	}
	skipped := 0
	var flags historyGroup
	for _, t := range current {
		threshold, ok := thresholds[t.CategoryID]
		if !ok {
			skipped++
			continue
		}
		value := cents(t.Amount)
		if value*2 > threshold {
			flags.add(t.ID, value)
			if len(out.Rows) < 20 {
				out.Rows = append(out.Rows, historyRow(t, t.Amount, Money(threshold/2+1)))
			}
		}
	}
	if skipped == len(current) {
		out.Notice = "历史样本不足，查询起始日前 90 天内同一分类需至少 5 笔消费。"
		return
	}
	if skipped > 0 {
		out.Notice = fmt.Sprintf("另有 %d 笔消费因同类历史样本不足，未参与比较。", skipped)
	}
	count := len(flags.ids)
	out.Signal = "normal"
	out.Summary = fmt.Sprintf("已比较 %d 笔消费，其中 %d 笔金额明显偏高。", len(current)-skipped, count)
	if count > 0 {
		out.Signal = "anomaly"
		filter := flags.details(q, out, "偏高消费")
		if len(out.Chart) > 0 {
			out.Basis += " 点击图表可按时间倒序分组查看全部偏高消费。"
		}
		out.Metrics = []InsightValue{{"偏高消费合计", Money(flags.total), true, filter}}
		out.Columns, out.MoneyColumns = []string{"日期", "事项", "消费金额", "标记起点"}, []int{2, 3}
	}
	if count > len(out.Rows) {
		out.Summary += "仅列出最近 20 笔。"
	}
}

func spendingForecast(db *sql.DB, s State, q InsightQuery, out *Insight) error {
	if !validDate(s.Today) || s.Settings.MonthStart < 1 || s.Settings.MonthStart > 31 {
		return invalid
	}
	out.Basis = "以最近 3 个已结束账期的净支出算术平均值估算，四舍五入到分。每期至少需要 1 笔正向支出。已扣除退款，包含转账手续费与还款利息，未考虑季节变化。"
	dates := forecastDates(s.Today, s.Settings.MonthStart)
	previousDay := func(day string) string {
		t, _ := time.Parse(time.DateOnly, day)
		return t.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	if !validDate(dates[0]) {
		out.Notice = "历史账期不足，无法估算。"
		return nil
	}
	q.From, q.To = dates[0], previousDay(dates[3])
	report, err := Report(db, q.From, q.To)
	if err != nil {
		return err
	}
	var spent [3]int64
	var counts [3]int
	for _, t := range report.Items {
		if !insightMatch(t, s, q) {
			continue
		}
		_, value := totals(t)
		for i := range spent {
			if t.Date >= dates[i] && t.Date < dates[i+1] {
				spent[i] += value
				if value > 0 {
					counts[i]++
				}
				break
			}
		}
	}
	out.Columns = []string{"历史账期", "支出笔数", "净支出"}
	out.MoneyColumns = []int{2}
	var sum int64
	for i, value := range spent {
		sum += value
		p := q
		p.From, p.To = dates[i], previousDay(dates[i+1])
		filter := statFilter(p, "expense")
		net := Money(value)
		if counts[i] == 0 && value == 0 {
			net, filter = "无记录", nil
		}
		out.Rows = append(out.Rows, InsightRow{[]string{p.From + " 至 " + p.To, strconv.Itoa(counts[i]), net}, filter})
		out.Chart = append(out.Chart, InsightValue{p.From[:7], Money(value), true, filter})
	}
	if slices.Contains(counts[:], 0) {
		out.Notice = "历史记录不足，最近 3 个完整账期中有账期未记录支出，暂不提供估算。"
		out.Chart = nil
		return nil
	}
	if sum <= 0 {
		out.Notice = "退款抵消了历史支出，无法可靠估算下期支出。"
		return nil
	}
	out.Signal = "forecast"
	out.Estimated = true
	out.Summary = "按最近三个完整账期的平均消费水平估算下期净支出。"
	out.Metrics = []InsightValue{{"下期净支出（估算）", Money((sum + 1) / 3), true, statFilter(q, "expense")}}
	return nil
}
