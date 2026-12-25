package assistant

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"daybook/backend/internal/finance"
)

const maxDrafts = 8

type draftItem struct {
	Transaction finance.Transaction `json:"transaction"`
	Inferred    []string            `json:"inferred"`
	Source      string              `json:"source"`
}
type draftResult struct {
	Items  []draftItem `json:"items"`
	Method string      `json:"method"`
	Notice string      `json:"notice"`
}

var (
	draftBreak   = regexp.MustCompile(`[，。；;、\r\n]+|, +`)
	draftJoin    = regexp.MustCompile(`(元|块钱|块)\s*(?:然后|接着|随后|再去|又)\s*`)
	draftComma   = regexp.MustCompile(`,([^0-9])`)
	draftContext = regexp.MustCompile(`^(?:分类|备注|标签|商家|#|请记账)`)
	draftClock   = regexp.MustCompile(`([0-9]{1,2}|二十[一二三四五六七八九]?|十[一二三四五六七八九]?|[零一二三四五六七八九两])(?:[:：]([0-9]{2})|点(?:(半)|([0-9]{1,2})分)?)`)
	draftPeriod  = regexp.MustCompile(`凌晨|早晨|早上|今早|上午|中午|下午|晚上|昨晚|今晚|傍晚`)
	periodHour   = map[string]int{"凌晨": 2, "早上": 8, "早晨": 8, "今早": 8, "上午": 10, "中午": 12, "下午": 15, "傍晚": 18, "晚上": 20, "昨晚": 20, "今晚": 20}
	draftTag     = regexp.MustCompile(`[#＃]([\p{Han}\w/-]+)`)
	draftMeta    = regexp.MustCompile(`(?:备注|商家|标签)[：: ]*`)
	draftStore   = regexp.MustCompile(`(?:在|去)([\p{Han}a-zA-Z0-9·]{2,24}?)(?:买|点了|吃|喝|消费|花了|支付|付款|用餐)`)
	commonStore  = regexp.MustCompile(`瑞幸咖啡|瑞幸|星巴克|肯德基|麦当劳|美团|京东|淘宝|滴滴|盒马|山姆|便利蜂|全家|蜜雪冰城|喜茶|奈雪的茶`)
	tagSep       = regexp.MustCompile(`[,，、\s]+`)
	errDraft     = errors.New("请逐笔写明已发生的事项和人民币金额，并检查日期与时间")
)

// 不拆开千位金额、事项与付款说明、备注等属于同一笔的片段。
func draftParts(text string) []string {
	text = strings.TrimSpace(text)
	text = strings.TrimSuffix(strings.TrimSuffix(text, "，请记账"), ",请记账")
	text = draftJoin.ReplaceAllString(text, "$1，")
	chunks := draftBreak.Split(draftComma.ReplaceAllString(text, "，$1"), -1)
	var parts []string
	for _, raw := range chunks {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		n := len(parts)
		if n > 0 && (!moneyCandidate(parts[n-1]) || (draftContext.MatchString(p) || strings.Contains(parts[n-1], "标签")) && !moneyCandidate(p)) {
			parts[n-1] += "，" + p
		} else {
			parts = append(parts, p)
		}
	}
	return parts
}

type draftEvidence struct {
	source, text, day, clock, merchant, note string
	tags                                     []string
	inferred                                 []string
}

func (d *draftEvidence) metadata(t *ledgerTurn) error {
	d.tags = []string{}
	// 保留旧版 #分类 写法，其他 #关键词 作为标签。
	d.text = draftTag.ReplaceAllStringFunc(d.source, func(s string) string {
		name := strings.TrimLeft(s, "#＃")
		if !strings.Contains(d.source, "标签") && strings.HasSuffix(d.source, s) && (t.category("expense", name) != 0 || t.category("income", name) != 0) {
			return "分类" + name
		}
		d.tags = append(d.tags, name)
		return ""
	})
	matches := draftMeta.FindAllStringIndex(d.text, -1)
	for i, m := range matches {
		end := len(d.text)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		val := strings.Trim(d.text[m[1]:end], " ，,")
		field := strings.TrimRight(d.text[m[0]:m[1]], "：: ")
		if field == "标签" && val == "" && len(d.tags) > 0 {
			continue
		}
		if val == "" || yuan.MatchString(val) {
			return errDraft
		}
		switch field {
		case "备注":
			d.note = val
		case "商家":
			d.merchant = val
		case "标签":
			d.tags = append(d.tags, tagSep.Split(val, -1)...)
		}
	}
	if len(matches) > 0 {
		d.text = d.text[:matches[0][0]]
	}
	d.text = strings.Trim(d.text, " ，,")
	if len(d.tags) > 50 || len(d.merchant) > 500 {
		return errDraft
	}
	for _, v := range d.tags {
		if len(v) > 160 || invalidActionTitle(v) {
			return errDraft
		}
	}
	if d.merchant == "" {
		if m := draftStore.FindStringSubmatch(d.text); m != nil {
			d.merchant = m[1]
		} else {
			d.merchant = commonStore.FindString(d.text)
		}
	}
	return nil
}

func (d *draftEvidence) temporal(t *ledgerTurn, previous string) error {
	period := draftPeriod.FindString(d.text)
	day := moneyDate.FindString(d.text)
	if day == "" && period != "今早" && period != "今晚" {
		d.inferred = append(d.inferred, "date")
		d.day = previous
	} else {
		d.day = ledgerDate(day, t.now)
	}
	if d.day == "" || strings.Contains(d.text, "大前天") {
		return errDraft
	}
	d.text = strings.TrimSpace(strings.Replace(d.text, day, "", 1))
	if moneyDate.MatchString(d.text) {
		return errDraft
	}
	clock := draftClock.FindStringSubmatch(d.text)
	if clock == nil {
		d.inferred = append(d.inferred, "time")
		d.clock = t.now.Format("15:04")
		if h, ok := periodHour[period]; ok {
			d.clock = fmt.Sprintf("%02d:00", h)
		}
	} else {
		hour := parseHour(clock[1])
		minute, _ := strconv.Atoi(clock[2] + clock[4])
		if clock[3] != "" {
			minute = 30
		}
		if hour > 23 || minute > 59 {
			return errDraft
		}
		if periodHour[period] >= 12 && hour < 12 && (period != "中午" || hour <= 5) {
			hour += 12
		}
		if period == "凌晨" && hour == 12 {
			hour = 0
		}
		d.clock = fmt.Sprintf("%02d:%02d", hour, minute)
		d.text = strings.TrimSpace(strings.Replace(d.text, clock[0], "", 1))
	}
	// 时段用于细分餐饮，解析事项时移除，避免将其误当作商户。
	d.text = strings.TrimSpace(strings.Replace(d.text, period, "", 1))
	if draftPeriod.MatchString(d.text) || draftClock.MatchString(d.text) {
		return errDraft
	}
	return nil
}

func (d draftEvidence) item(t *ledgerTurn, r moneyEvent) (draftItem, error) {
	item := draftItem{Source: d.source, Inferred: append([]string{}, d.inferred...)}
	r.Date = d.day
	tr, err := t.build(r, d.text, false)
	if err != nil {
		return item, err
	}
	tr.Time = d.clock
	if d.merchant != "" {
		tr.Merchant = d.merchant
	}
	if d.note != "" {
		tr.Note = d.note
	}
	tr.Tags = d.tags
	if id, _, _ := t.account(d.text); id == 0 {
		item.Inferred = append(item.Inferred, "accountId")
	}
	if !namedCategory.MatchString(d.text) {
		item.Inferred = append(item.Inferred, "categoryId")
		if t.rule(r.Kind, d.text).ID == 0 && r.Tag == "" {
			// 自定义分类名可直接作为事项。仍优先匹配个人规则。
			if id := t.category(r.Kind, r.Title); id != 0 && !exactCategory(r.Kind, r.Title) {
				tr.CategoryID = id
			} else {
				tag := categoryForEvent(r.Kind, r.Title, d.text)
				if id := t.classify(r.Kind, tag, r.Title, d.text+draftPeriod.FindString(d.source)); id != 0 {
					tr.CategoryID = id
				}
			}
		}
	}
	if !incoming.MatchString(d.text) && !outgoing.MatchString(d.text) {
		item.Inferred = append(item.Inferred, "type")
	}
	if tr.Title == "饭" && strings.Contains(d.source, "吃饭") {
		tr.Title = "吃饭"
		if _, meal, ok := strings.Cut(t.categoryLabel(tr.CategoryID), "餐饮/"); ok && (meal == "早餐" || meal == "午餐" || meal == "晚餐") {
			tr.Title = meal
		}
	}
	if rest, ok := strings.CutPrefix(tr.Title, "买"); ok && exactCategory("expense", rest) {
		tr.Title = rest
	}
	if len(tr.Title) > 500 || len(tr.Merchant) > 500 || invalidActionTitle(tr.Title) || invalidActionTitle(tr.Merchant) {
		return item, errDraft
	}
	item.Transaction = tr
	return item, nil
}
