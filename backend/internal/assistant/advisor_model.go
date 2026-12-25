package assistant

import (
	"context"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"daybook/backend/internal/finance"
)

// 外发内容由固定词表构造，未知词、专名、金额、问题原文和历史消息均不外发。
var advisorTerms = regexp.MustCompile(`收入|支出|收支|消费|花费|开支|花了|花销|钱去哪了|钱都去哪了|钱都花在哪了|钱都花哪了|入不敷出|月光|挣了|剩下|结余|花在哪里|开销|账单|账目|财务|总结|年报|月报|报告|回顾|复盘|概览|流水|还有多少钱|余额|进出账|同比|环比|比较|对比|比上月|比去年|增长|变化|多了|少了|上升|下降|固定|重复|每个月都|经常性|定期|周期性|每月都|异常|反常|不寻常|不正常|有问题|离谱|大额|偏高|不对劲|储蓄|目标|存钱|攒钱|进度|预算|超支|超标|用完|剩余|预测|预计|预估|估算|下个月|下月|会花|多少钱|多少|情况|分析|趋势`)

func (a *Service) advisorJSON(ctx context.Context, model, prompt string, payload any, out any) bool {
	data, err := json.Marshal(payload)
	if err != nil {
		return false
	}
	answer, err := a.askModel(ctx, model, []modelLine{{Role: "system", Content: prompt}, {Role: "user", Content: string(data)}})
	if err != nil {
		return false
	}
	d := json.NewDecoder(strings.NewReader(answer))
	d.DisallowUnknownFields()
	return d.Decode(out) == nil && d.Decode(new(any)) == io.EOF
}

func (a *Service) advisorModelKind(ctx context.Context, model, rest string, q finance.InsightQuery) (string, bool) {
	terms := advisorTerms.FindAllString(rest, 24)
	if len(terms) == 0 {
		return "", false
	}
	input := map[string]any{"terms": terms, "period": q.Period, "account": q.AccountID != 0, "category": q.CategoryID != 0}
	var decision struct {
		Kind string `json:"kind"`
	}
	const prompt = `按顺序理解脱敏的财务问题词组，选择唯一只读报表。summary 收支概览，account 账户余额流水，comparison 同比环比，fixed 固定开支，anomaly 消费异常，savings 储蓄进度，budget 预算执行，forecast 下期支出预测。不明确时选 unknown。只返回 {"kind":"报表英文名"}，禁止返回数值、查询代码或解释。`
	if !a.advisorJSON(ctx, model, prompt, input, &decision) {
		return "", false
	}
	if q.Kind != "" {
		return decision.Kind, decision.Kind == q.Kind
	}
	// 本地未识别的口语提问也须有相应原文证据，禁止生成账户、时间或金额。
	switch decision.Kind {
	case "summary":
		return decision.Kind, advisorInformal.MatchString(rest)
	case "comparison":
		return decision.Kind, advisorChange.MatchString(rest)
	case "anomaly":
		return decision.Kind, advisorOdd.MatchString(rest)
	}
	return "", false
}

var (
	advisorInformal = regexp.MustCompile(`钱都?去哪了|钱都花哪了|入不敷出|月光|挣了|剩下|回顾|复盘|概览`)
	advisorChange   = regexp.MustCompile(`增长|变化|多了|少了|上升|下降`)
	advisorOdd      = regexp.MustCompile(`有问题|偏高|不对劲`)
)

// 解读仅能组合服务端已核实且适用于本次报表的解释句，模型自由文本不进入响应。
var advisorReading = map[string][]string{
	"summary":    {"结余按收入减去净支出计算。", "核对某段时间的收支时，可打开日期行查看组成账单。", "退款会在收到退款的日期冲减净支出。"},
	"account":    {"账户流水包含转账和借贷本金，金额可能与收支统计不同。", "期末余额还包含查询开始前的余额。", "可从流水逐笔核对账户变动。"},
	"comparison": {"变化率使用参考期金额作分母。", "对比时请留意两段日期是否覆盖相同天数。", "若参考期金额为零，可以对照两期金额查看变化。"},
	"budget":     {"同一笔消费可能同时计入总预算和分类预算。", "核对已用额度时，应以预算的完整起止日期为准。", "退款会冲减相应的预算用量。"},
	"fixed":      {"可逐笔检查持续发生的支出是否仍有必要。", "固定支出与某个月的总支出需要分开看。"},
	"anomaly":    {"偏高仅代表金额超过历史门槛，仍需结合实际用途判断。", "可核对一次性大额消费、重复扣费与退款情况。"},
	"forecast":   {"估算反映过去完整账期的平均支出水平。", "近期的一次性大额消费会抬高均值。", "季节性开支可能让实际支出偏离估算。"},
	"savings":    {"这里按所选期间的收支结余衡量进度。", "账户之间转移资金不会增加统计结余。", "调整提问中的目标金额可重新测算。"},
}

// 信号由报表计算，候选句只对已查证的情况开放。
var advisorSignalReading = map[string]string{
	"surplus":  "本期有结余，可以结合储蓄目标查看进度。",
	"deficit":  "本期出现赤字，可以先按分类核对较大的支出。",
	"inflow":   "净流入可能包含转入资金，核对收入时可另查收支总结。",
	"outflow":  "净流出可能包含转出资金，可打开流出明细核对。",
	"over":     "可从超支的预算行逐笔核对已计入预算的交易。",
	"near":     "有预算已达到提醒阈值，可核对剩余额度和周期结束日期。",
	"anomaly":  "表中列出了偏高消费，可打开明细核对商家和用途。",
	"reached":  "期间结余已覆盖本次提问中的储蓄目标。",
	"progress": "目标缺口按本次目标减去期间结余计算。",
	"forecast": "估算使用三个完整账期，当前尚未结束的账期未参与计算。",
}

func (a *Service) advisorExplanation(ctx context.Context, model string, r finance.Insight) string {
	choices := advisorReading[r.Kind]
	if line := advisorSignalReading[r.Signal]; line != "" {
		choices = append([]string{line}, choices...)
	}
	if r.Signal == "category" {
		choices = []string{"子分类的交易会汇入相应的一级分类。", "退款按发生日冲减净支出，可打开明细核对。"}
	}
	if r.Signal == "insufficient" || r.Signal == "" && r.Notice != "" {
		choices = []string{"缺少可比数据时，不能据此判断消费趋势。", "可以核对查询时段、筛选范围和账单记录是否完整。"}
	}
	if len(choices) < 2 {
		return ""
	}
	var selection struct {
		Parts []int `json:"parts"`
	}
	const prompt = `根据报表类型、核实的汇总信号、是否为估算，从候选解读句中挑选最适合解释本次结果的一至两句并排序。只返回 JSON {"parts":[0,1]}，索引从 0 开始，不得补写金额、结论或自由文本。`
	input := map[string]any{"report": r.Kind, "signal": r.Signal, "estimate": r.Estimated, "choices": choices}
	if !a.advisorJSON(ctx, model, prompt, input, &selection) || len(selection.Parts) < 1 || len(selection.Parts) > 2 {
		return ""
	}
	var b strings.Builder
	for j, i := range selection.Parts {
		if i < 0 || i >= len(choices) || j > 0 && selection.Parts[0] == i {
			return ""
		}
		b.WriteString(choices[i])
	}
	return b.String()
}
