package assistant

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/webapi"
)

type advisorRequest struct {
	Question string `json:"question"`
	UseModel bool   `json:"useModel"`
}
type advisorResult struct {
	finance.Insight
	Method      string `json:"method"`
	Explanation string `json:"explanation"`
	ModelNotice string `json:"modelNotice"`
}

var (
	advisorWrite  = regexp.MustCompile(`(?i)新增|删除|撤销|取消|修改|创建|设置|调整|记一笔|帮我记|入账|转账给|导入|导出|执行SQL|\b(?:delete|insert|update|drop|select|sql)\b`)
	advisorIntent = []struct {
		kind string
		cue  *regexp.Regexp
	}{
		{"forecast", regexp.MustCompile(`预测|预估|估算|预计|下个?月.*(?:花|支出|消费|开销)`)},
		{"budget", regexp.MustCompile(`预算|超支|超标`)},
		{"savings", regexp.MustCompile(`储蓄|存钱|攒钱|存款目标|攒了|攒到|存下|存了|攒够|目标|[月年想要]存[0-9]|每个月存`)},
		{"anomaly", regexp.MustCompile(`异常|反常|不寻常|大额|异常值|不正常|离谱|异常开销`)},
		{"fixed", regexp.MustCompile(`固定|经常性|周期性|重复|每月都|定期|每个月都`)},
		{"comparison", regexp.MustCompile(`同比|环比|相比|对比|比上|比去年|比较|变化了|涨了|下降了`)},
		{"account", regexp.MustCompile(`余额|流水|还剩|还有多少钱|进出账|出入账|流入|流出`)},
		{"summary", regexp.MustCompile(`分类统计|收入|支出|消费|花费|花了|收支|结余|账单|开销|财务|总结|月报|年报|汇总|花销|开支|赚了|账目|花在哪|花多少|花掉|花去|进账|净收入|花得|花钱|花的|开了多少|多少钱|用了多少|用掉|记账情况`)},
	}
	advisorGroups    = regexp.MustCompile(`分类(?:消费|支出|统计|花费|开销)|各(?:个|项|类)?分类|按分类|各类支出|钱都?去哪了|花在?哪|花到哪|哪[个一]类|花得最多|花了最多`)
	advisorPrior     = regexp.MustCompile(`(?:比|和|与|跟)(上个?月|去年|上年|上周|上季度)(?:同期)?(?:相比|对比|比较)?`)
	advisorTarget    = regexp.MustCompile(`(?:目标|存下|攒下|存到|攒到|存够|攒够|储蓄|存钱|攒钱|存|攒|距离|离)(?:是|为|金额|达到|定为|:|：|人民币|¥|￥)*([0-9]+(?:,[0-9]+)*(?:\.[0-9]+)?)(万|千|元|块)?`)
	advisorBadTarget = errors.New("请写明一个正数目标金额，例如「今年储蓄目标30000元，完成了多少」")
	advisorUnknown   = errors.New("请写明已有的分类、账户或想了解的财务指标，例如「上月餐饮花了多少」")
	advisorAmbiguous = errors.New("请一次查询一个明确的账户或分类，重名分类请使用完整路径")
	advisorGeneric   = regexp.MustCompile(`请问|帮我|帮忙|给我|想知道|想了解|能不能|看一看|帮我查|算一下|一下我的|告诉我|查一查|请给出|给出|具体|大约|有多少|有几笔|有没有|几笔|一共花了|各自|总共花费|哪一项|月初|到今天|一下|看看|查查|看下|查下|查一下|查询|查看|分析|最近|这个|各个|各项|分类|账户|账号|总共|共计|一共|合计|归纳|收入|支出|消费|花费|花了|花销|开销|开支|收支|多少|哪些|结余|情况|余额|总结|用掉|用了|花掉|赚了|账目|进账|记账|详细|记录|分别|加起来|怎么样|算算|大概|可以|还有|总计|累计|报告|概况|概览|汇总|统计|期间|账单|明细|财务|上个|年度|月度|年报|月报|所有|全部|如何|总额|趋势|最多|哪里|哪儿|[请我的了钱有是和与跟在从到至比度查看里净总各每月日天近这段都花挣为帮算能不呀吧啊及吗呢内些类儿按?？、，,。！!：:~～—]`)
)

func advisorKind(text string) string {
	for _, intent := range advisorIntent {
		if intent.cue.MatchString(text) {
			return intent.kind
		}
	}
	return ""
}

func advisorAmount(text string) (int64, error) {
	matches := advisorTarget.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		if strings.ContainsAny(text, "0123456789万千元块¥￥") {
			return 0, advisorBadTarget
		}
		return 0, nil
	}
	if len(matches) > 1 {
		return 0, advisorBadTarget
	}
	m := matches[0]
	n := parseMoney(m[1])
	switch m[2] {
	case "万":
		n *= 10000
	case "千":
		n *= 1000
	}
	if n <= 0 || n > 999999999999999 {
		return 0, advisorBadTarget
	}
	return n, nil
}

// 仅在本地解析可识别的实体；重名、多个对象及未知分类不放宽为全部账单。
func (t *ledgerTurn) advisorCategory(text string) (int64, string, error) {
	var best string
	var id int64
	ambiguous := false
	names := make(map[int64]string, len(t.Categories))
	for _, c := range t.Categories {
		names[c.ID] = c.Name
	}
	for _, c := range t.Categories {
		path := ""
		if c.ParentID != 0 {
			path = names[c.ParentID] + "/" + c.Name
		}
		for _, label := range []string{path, c.Name} {
			if label == "" || !strings.Contains(text, label) || len(label) < len(best) {
				continue
			}
			if len(label) == len(best) && id != c.ID {
				ambiguous = true
				continue
			}
			if len(label) > len(best) {
				ambiguous = false
			}
			best, id = label, c.ID
		}
	}
	if ambiguous {
		return 0, "", advisorAmbiguous
	}
	if id != 0 {
		rest := strings.ReplaceAll(text, best, "")
		for _, c := range t.Categories {
			if strings.Contains(rest, c.Name) && c.Name != "" {
				return 0, "", advisorAmbiguous
			}
		}
		return id, rest, nil
	}
	for _, alias := range [][2]string{{"吃饭", "餐饮"}, {"吃喝", "餐饮"}, {"餐费", "餐饮"}, {"出行", "交通"}, {"早饭", "早餐"}, {"午饭", "午餐"}, {"晚饭", "晚餐"}, {"薪资", "工资"}, {"薪水", "工资"}, {"教育", "学习"}, {"通勤", "交通"}, {"居住", "住房"}} {
		if !strings.Contains(text, alias[0]) {
			continue
		}
		id = t.category("expense", alias[1])
		if id == 0 {
			id = t.category("income", alias[1])
		}
		if id != 0 {
			return id, strings.ReplaceAll(text, alias[0], ""), nil
		}
	}
	return 0, text, nil
}

func withoutAdvisorDates(text string) string {
	for _, re := range []*regexp.Regexp{advisorUntil, advisorRecent, advisorDay, advisorMonth, advisorYear, advisorRelative} {
		text = re.ReplaceAllString(text, "")
	}
	return text
}

func (t *ledgerTurn) advisorQuery(question string) (finance.InsightQuery, string, error) {
	q := finance.InsightQuery{}
	text := strings.Join(strings.Fields(question), "")
	if text == "" || utf8.RuneCountInString(question) > 300 || strings.ContainsRune(question, 0) {
		return q, "", errors.New("请填写不超过 300 字的财务问题")
	}
	if advisorWrite.MatchString(text) {
		return q, "", errors.New("财务助手仅支持只读查询，不能修改账本或执行命令")
	}
	// 目标可能与分类、账户或日期重名，先用完整目标名称匹配。
	if goals, err := t.advisorGoals(text); err != nil || goals != nil {
		return finance.InsightQuery{Kind: "savings", From: t.Today, To: t.Today, Goals: goals}, "", err
	}
	account, rest, err := t.account(text)
	if err != nil {
		return q, "", advisorAmbiguous
	}
	category, rest, err := t.advisorCategory(rest)
	if err != nil {
		return q, "", err
	}
	q.AccountID, q.CategoryID = account, category
	q.Kind = advisorKind(rest)
	if q.Kind == "summary" && advisorOdd.MatchString(rest) {
		q.Kind = "anomaly"
	}
	if q.Kind == "summary" && advisorChange.MatchString(rest) {
		q.Kind = "comparison"
	}
	if q.Kind == "" && (advisorInformal.MatchString(rest) || advisorGroups.MatchString(rest)) {
		q.Kind = "summary"
	}
	q.ByCategory = q.Kind == "summary" && category == 0 && advisorGroups.MatchString(rest) && !strings.Contains(rest, "收入")
	if q.Kind == "" && (category != 0 || account != 0) {
		q.Kind = "summary"
		if account != 0 && category == 0 {
			q.Kind = "account"
		}
	}
	if q.Kind == "account" && account == 0 {
		return q, "", errors.New("请写明要查询的账户名称，例如「微信余额和流水」")
	}
	if q.Kind == "account" && category != 0 {
		return q, "", errors.New("余额对应整个账户，请单独查询账户余额或分类收支")
	}
	if q.Kind == "savings" {
		if q.Target, err = advisorAmount(withoutAdvisorDates(rest)); err != nil {
			return q, "", err
		}
	}
	if q.Kind == "comparison" {
		yoy := strings.Contains(rest, "同比") || strings.Contains(rest, "去年") || strings.Contains(rest, "上年")
		mom := strings.Contains(rest, "环比")
		for _, m := range advisorPrior.FindAllStringSubmatch(rest, -1) {
			switch m[1] {
			case "上周", "上季度", "上月", "上个月":
				mom = true
			}
		}
		switch {
		case yoy && !mom:
			q.Compare = "yoy"
		case mom && !yoy:
			q.Compare = "mom"
		default:
			q.Compare = "both"
		}
		clean := advisorPrior.ReplaceAllString(rest, "")
		if advisorRelative.FindString(clean) == "" && !advisorMonth.MatchString(clean) && !advisorRecent.MatchString(clean) {
			switch {
			case strings.Contains(rest, "上周") && clean != rest:
				clean = "本周" + clean
			case strings.Contains(rest, "上季度") && clean != rest:
				clean = "本季度" + clean
			}
		}
		rest = clean
	}
	if err = t.advisorPeriod(rest, &q); err != nil {
		return q, "", err
	}
	if q.Kind == "summary" {
		remaining := advisorGroups.ReplaceAllString(withoutAdvisorDates(rest), "")
		remaining = advisorInformal.ReplaceAllString(remaining, "")
		residue := advisorGeneric.ReplaceAllString(remaining, "")
		if residue != "" {
			return q, "", advisorUnknown
		}
	}
	return q, rest, nil
}

func (a *Service) advise(ctx context.Context, in advisorRequest, local bool, now time.Time) (advisorResult, error) {
	var result advisorResult
	if !finance.Ready(a.DB) {
		return result, finance.ErrMigration
	}
	turn, err := a.newLedgerTurn(&state{}, now)
	if err != nil {
		return result, err
	}
	q, rest, err := turn.advisorQuery(in.Question)
	if err != nil {
		return result, err
	}
	result.Method = "local"
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	model := ""
	if in.UseModel && q.Goals != nil {
		result.ModelNotice = "已保存的储蓄目标仅在本机查询。"
	} else if in.UseModel {
		if local && turn.Settings.AllowModel && !turn.Settings.Privacy {
			if s, e := a.readState(); e == nil {
				model = s.Model
			}
		}
		if model == "" {
			result.ModelNotice = "本次未调用模型，请在电脑端检查模型和记账授权。"
		}
	}
	if model != "" {
		kind, ok := a.advisorModelKind(ctx, model, rest, q)
		if ok {
			if q.Kind == "" {
				q.Kind = kind
				if err = turn.advisorPeriod(rest, &q); err != nil {
					return result, err
				}
			}
			result.Method = "model"
		} else {
			model = ""
			result.ModelNotice = "模型未响应或意图未通过核对，已使用本地分析。"
		}
	}
	if q.Kind == "" {
		return result, advisorUnknown
	}
	result.Insight, err = finance.Analyze(a.DB, turn.State, q)
	if err != nil {
		return result, err
	}
	if model != "" {
		result.Explanation = a.advisorExplanation(ctx, model, result.Insight)
		if result.Explanation == "" {
			result.ModelNotice = "模型解读未通过核对或暂不可用，以下为本地计算结果。"
		}
	}
	return result, nil
}

// 独立查询入口，不进入带记账、确认和对话存储能力的聊天管道。
func (a *Service) ServeAdvisor(w http.ResponseWriter, r *http.Request, local bool) {
	var in advisorRequest
	w.Header().Set("Cache-Control", "no-store")
	if err := webapi.Decode(w, r, &in); err != nil {
		webapi.Fail(w, 400, err.Error())
		return
	}
	result, err := a.advise(r.Context(), in, local, time.Now())
	webapi.Result(w, result, err)
}
