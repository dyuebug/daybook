package assistant

import (
	"errors"
	"regexp"
	"strings"

	"daybook/backend/internal/finance"
)

var (
	goalCue   = regexp.MustCompile(`储蓄|存钱|攒钱|目标|存了|攒了|进度|还差|差多少|存够|攒够|完成|每天要存|每月要存|还有多少天|剩余天数`)
	goalWords = regexp.MustCompile(`储蓄|存款|存钱|攒钱|目标|已保存|当前|目前|现在|今天|今日|截至|完成|进度|进展|到哪|还差|还要|还需|需要|存了|攒了|已存|存够|攒够|预计|日期|剩余天数|什么时候|何时|多久|每天|每月|要存|能存|多少|[存攒达成差距到没「」“”]`)
)

// 只在出现储蓄相关词时读取目标。nil 表示继续解析普通报表或临时金额测算。
func (t *ledgerTurn) advisorGoals(text string) ([]finance.SavingGoal, error) {
	if !goalCue.MatchString(text) || advisorTarget.MatchString(text) || strings.Contains(text, "预算目标") {
		return nil, nil
	}
	data, err := finance.Savings(t.DB)
	if err != nil || len(data.Goals) == 0 {
		return nil, err
	}
	var matched []finance.SavingGoal
	var name string
	for _, g := range data.Goals {
		label := strings.Join(strings.Fields(g.Name), "")
		if label == "" || len(label) < len(name) || !strings.Contains(text, label) {
			continue
		}
		if len(label) > len(name) {
			matched, name = nil, label
		}
		matched = append(matched, g)
	}
	rest := text
	if name != "" {
		rest = strings.ReplaceAll(text, name, "")
	}
	if !goalCue.MatchString(rest) || strings.Contains(rest, "预算") || strings.Contains(rest, "储蓄卡") {
		return nil, nil
	}
	if len(matched) > 1 {
		return nil, errors.New("目标名称不明确，请一次查询一个完整的储蓄目标名称")
	}
	if len(matched) == 0 && advisorKind(text) != "savings" {
		return nil, nil
	}
	if advisorGeneric.ReplaceAllString(goalWords.ReplaceAllString(rest, ""), "") != "" {
		return nil, errors.New("请写明一个已保存的目标全名，或问「我的储蓄目标进度如何」查看全部当前进度")
	}
	if len(matched) > 0 {
		return matched, nil
	}
	return data.Goals, nil
}
