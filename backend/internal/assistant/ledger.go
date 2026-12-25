package assistant

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/records"
)

const (
	moneyDateExpr = `今天|昨晚|昨天|前天|上周[一二三四五六日天]|[0-9]{4}-[0-9]{2}-[0-9]{2}`
	moneyNumber   = `(?:[0-9]{1,3}(?:,[0-9]{3})+|[0-9]+)(?:\.[0-9]{1,2})?`
	moneyHelp     = "没有入账。请写明每笔事项和人民币金额，例如「下班打车32元」或「收到稿费500元」。也可用 /expense 或 /income 指明收支方向。"
)

var (
	moneyDate     = regexp.MustCompile(moneyDateExpr)
	moneyToken    = regexp.MustCompile(`^` + moneyNumber + `$`)
	yuan          = regexp.MustCompile(`(?:人民币|[¥￥]) *(` + moneyNumber + `) *(?:元|块钱|块)?|(` + moneyNumber + `) *(?:元|块钱|块)`)
	bareMoney     = regexp.MustCompile(`^([\p{Han} ]+) *(` + moneyNumber + `)$`)
	moneyPrefix   = regexp.MustCompile(`^(?:请)?(?:帮我)?(?:记账|记一笔)[：:，, ]*`)
	incoming      = regexp.MustCompile(`到账了?|入账了?|收入|赚了|收到了?|收款|进账|挣了|收了|赚到|领到了?|卖了|卖出`)
	outgoing      = regexp.MustCompile(`花了|花费了?|花掉了?|花销|支出|消费了?|付款了?|微信支付了?|支付宝支付了?|支付了?|付了|实付|扣款|缴了|交了`)
	purchase      = regexp.MustCompile(`购买|买了|点了|吃了|喝了|打车|乘车|坐了|订了|租了|修了|充了|看了电影|交费|缴费|续费了?|充值了?|充话费|理了发|付费|订购了?`)
	consumption   = regexp.MustCompile(`^(?:我)?(?:买|点|吃|喝|订|租|缴|充|交|坐|乘|看电影|理发|剪发|洗车|修车|修鞋|寄快递|理疗|按摩|洗头|剪头发|健身|话费|话费充值|会员续费|续费)`)
	contextPrefix = regexp.MustCompile(`^(?:我|刚刚|刚才|刚|早上|上午|中午|下午|晚上|下班后?|上班|回家路上|早晨|今早|已经|一杯|一份|一顿|一碗|一瓶|买了|点了|吃了?|喝了?|坐了?|交了|充了|看了|花了)+`)
	simpleEvent   = regexp.MustCompile(`^[\p{Han}a-zA-Z ]{1,45}$`)
	// 两条路径共用上下文限制，防止将问题、未来支出或报价直接写入账本。
	sharedMeal      = regexp.MustCompile(`^(?:我?[跟和]|我请)(?:朋友|同事|同学)(?:一起)?(?:聚餐|吃饭|吃火锅)`)
	unsafeMoney     = regexp.MustCompile(`[?？“”‘’"'《》「」『』\r\n]|不|没|别|无需|无须|吗|呢|么|如何|多少|是否|为啥|谁|问|说|你|他|她|朋友|同事|同学|未|想|能否|可以|怎样|要是|若是|假如|如果|假使|比如|例如|举例|举个|示例|例子|例句|假[设定若]|解释|转述|转发|教程|翻译|测试|假装|或许|好像|听闻|演示|猜测|看见|看到|标着|标的|原本|本来|以后|提到|写着|写道|举一个|引用|演练|参考|发来|转给|给出|据称|据传|据报道|听到|只需|只要`)
	otherRequest    = regexp.MustCompile(`待办|笔记|提醒|任务|备忘|便签|记一下|记下来|收藏|保存|查|删除|修改|取消|撤销|改[成为]|统计|顺便|再记|再次|记到|记为笔记|待支付|待付款|待确认|代付|收据|付款码|收款码|标注|待结算|写到|总结|明细|算[下一]|算算|看看|总计|汇总|报表|上限|限额|控制在|花过|多笔|两笔|合计|总共|分别|退[回款]|转账|借|还款|欠|应[收付]|待付|余额|兑换|折合`)
	uncertainMoney  = regexp.MustCompile(`打算|计划|预计|准备|预算|可能|大概|大约|左右|似乎|应该|需要|估计|预估|将|要[买花付去吃收交]|考虑|预期|快要|暂时|预留|预约|预定|待收|希望|拟于|大致|要支付|要支出|要消费|要打车|会花|会收|会付|能花|能吃|能喝|能支付|限[制定]|还要|预支|预付|再买|参考价|[售报标单原限]价|价格|值|贵|便宜|优惠|折扣|每[份杯件次天年月周]|以[内上下]|起步|够|型号|订单号|[元块]钱?[多几]`)
	otherDate       = regexp.MustCompile(`明天|后天|明早|[上下本这每][个月周年]|星期|上次|上回|去年|今年|前年|前晚|今晚要|今后|明晚|下次|届时|之前|以前|天前|周[一二三四五六日天末]|[年月]初|[年月]底|[零一二三四五六七八九十]+[年月日号]`)
	otherCurrency   = regexp.MustCompile(`[$€£₩₹]|[美日欧港韩加澳新台缅越泰]元|美金|[港台日外澳韩]币|英镑|泰铢|法郎|卢布|(?i:usd|hkd|eur|jpy|gbp|aud|cad|krw)`)
	ambiguousNumber = regexp.MustCompile(`[负万亿＋－+\-]|[零一二三四五六七八九十百千两]+[块元]|[元块][零一二三四五六七八九十]|块[砖饼石糖蛋]|[0-9] *块[^钱 ，,。！!].*|[0-9]元[起每以/]|[0-9] *[元块] *[a-zA-Z]`)
)

func ledgerMessage(text string) bool {
	command, _, _ := strings.Cut(text, " ")
	switch command {
	case "/income", "/expense", "/ledger":
		return true
	}
	return financeTerms.MatchString(text) || moneyCandidate(text) || draftCommand.MatchString(text)
}

var barePurchase = regexp.MustCompile(`(?:消费|花了|买了|支付|收款|付了|赚了|充话费|采购|发薪|发了工资|发工资|打车|借款|咖啡|午饭|晚饭|早餐|奶茶|退款|报销|转账)[^0-9]*[0-9]+(?:\.[0-9]+)?[。!！ ]*$`)

func moneyCandidate(text string) bool {
	if yuan.MatchString(text) || barePurchase.MatchString(text) {
		return true
	}
	_, _, ok := bareEvent(moneyPrefix.ReplaceAllString(strings.TrimSpace(moneyDate.ReplaceAllString(text, "")), ""))
	return ok
}

func ledgerDate(day string, now time.Time) string {
	if strings.HasPrefix(day, "上周") && moneyDate.FindString(day) == day {
		weekday := map[string]int{"一": 0, "二": 1, "三": 2, "四": 3, "五": 4, "六": 5, "日": 6, "天": 6}[strings.TrimPrefix(day, "上周")]
		return now.AddDate(0, 0, weekday-7-(int(now.Weekday())+6)%7).Format(time.DateOnly)
	}
	switch day {
	case "", "今天":
		return now.Format(time.DateOnly)
	case "昨天", "昨晚":
		return now.AddDate(0, 0, -1).Format(time.DateOnly)
	case "前天":
		return now.AddDate(0, 0, -2).Format(time.DateOnly)
	}
	if !records.ValidDate(day) || day > now.Format(time.DateOnly) {
		return ""
	}
	return day
}

// 模型金额与原文金额分别校验整数分，不经过浮点数。
type moneyEvent struct {
	Kind, Date, Title, Tag, Body string
	Amount                       int64
}

func parseMoney(raw string) int64 {
	if !moneyToken.MatchString(raw) {
		return 0
	}
	value, err := finance.ParseMoney(strings.ReplaceAll(raw, ",", ""))
	if err != nil || value > 100_000_000_000 {
		return 0
	}
	return value
}

func (t *ledgerTurn) createMoney(kind, args string, now time.Time) (string, bool, error) {
	parts := strings.Fields(args)
	r := moneyEvent{Kind: kind, Date: now.Format(time.DateOnly)}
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
	return t.postEvent(r, args, true)
}

func cleanEvent(text string) string {
	text = strings.Trim(text, " ，,：:。！!")
	title := strings.TrimSpace(contextPrefix.ReplaceAllString(text, ""))
	if rest, ok := strings.CutPrefix(title, "杯"); title != text && ok && exactCategory("expense", rest) {
		return rest
	}
	return title
}

// 省略单位时仅接受明确的收付动词或常用简写，避免型号和数量被视作金额。
func bareEvent(text string) (string, string, bool) {
	m := bareMoney.FindStringSubmatch(strings.Trim(text, " 。！!"))
	if m == nil {
		return "", "", false
	}
	title := cleanEvent(m[1])
	// 单独的商品名加数字可能是型号。无单位时只接受收费项目或明确付款。
	switch title {
	case "公司发工资", "公司发了工资", "瑞幸", "星巴克", "充话费", "发工资", "发了工资", "发奖金", "发了奖金", "理发", "剪头发", "话费", "火车票", "机票", "电影票", "早餐", "早饭", "午饭", "午餐", "晚饭", "晚餐", "火锅", "咖啡", "拿铁", "奶茶", "外卖", "夜宵", "买菜", "地铁", "打车", "公交", "加油", "停车费", "房租", "水费", "电费", "水电费", "挂号", "学费", "电影", "工资", "薪水", "月薪", "奖金", "稿费", "报销", "利息", "兼职", "水果", "零食", "超市", "网费", "打的", "快递费", "餐费", "车费", "药费", "物业费":
		return m[1], m[2], true
	}
	return m[1], m[2], outgoing.MatchString(m[1]) || incoming.MatchString(m[1]) || purchase.MatchString(m[1]) && exactCategory("expense", title) && !modelProduct.MatchString(title)
}

var modelProduct = regexp.MustCompile(`手机|电脑|耳机|平板|相机|手表|显卡|键盘|鼠标`)

var completedService = regexp.MustCompile(`(?:[洗做修换剪补配办装寄印缝拍染烫订租充]|托运|寄存|保养|体验|定制|加购|办理|维修|充电|报名|寄养|接种|接送|打包)了`)

// 仅当另有明确货币单位时才允许一处购买数量。保留原文供模型核对事项。
var itemCount = regexp.MustCompile(`[1-9][0-9]? *(?:杯|份|瓶|碗|盒|张|件|本|袋|个|斤|公斤)`)

func withoutCount(text string) string {
	span := itemCount.FindStringIndex(text)
	if span == nil {
		return text
	}
	return text[:span[0]] + text[span[1]:]
}

func splitMoney(text string) (string, string, bool) {
	pos := yuan.FindStringSubmatchIndex(text)
	if pos == nil {
		return bareEvent(text)
	}
	before, after := text[:pos[0]], text[pos[1]:]
	rest := before + " " + after
	check := rest
	if purchase.MatchString(before) || outgoing.MatchString(before) || moneyCategory("expense", before) != "" {
		check = withoutCount(before) + " " + after
	}
	if strings.ContainsAny(check, "0123456789０１２３４５６７８９.元块¥￥‰%％") || strings.Contains(rest, "人民币") {
		return "", "", false
	}
	if pos[2] >= 0 {
		return rest, text[pos[2]:pos[3]], true
	}
	return rest, text[pos[4]:pos[5]], true
}

// 一次只处理单笔。消费动作和付款可以描述同一事件。
var purchaseBare = regexp.MustCompile(`^(?:今天|昨天|前天|昨晚)?(?:买了?|购买)(?:耳机|电脑|键盘|鼠标|手机|平板) *` + moneyNumber + `$`)

func moneyEvidence(text string, now time.Time) (moneyEvent, bool) {
	return parseEvent(text, now, "")
}

func parseEvent(text string, now time.Time, hint string) (moneyEvent, bool) {
	text = strings.TrimSpace(text)
	text = strings.TrimSuffix(strings.TrimSuffix(text, "，请记账"), ",请记账")
	day := moneyDate.FindString(text)
	date := ledgerDate(day, now)
	if strings.Contains(text, "大前天") || strings.HasPrefix(text, "/") {
		return moneyEvent{}, false
	}
	raw := strings.TrimSpace(strings.Replace(text, day, " ", 1))
	if date == "" || moneyDate.MatchString(raw) || unsafeMoney.MatchString(sharedMeal.ReplaceAllString(raw, "")) || nonActionRequest.MatchString(text) ||
		otherRequest.MatchString(raw) || uncertainMoney.MatchString(raw) || otherDate.MatchString(raw) ||
		otherCurrency.MatchString(raw) || ambiguousNumber.MatchString(raw) {
		return moneyEvent{}, false
	}
	rest, amount, ok := splitMoney(moneyPrefix.ReplaceAllString(raw, ""))
	r := moneyEvent{Date: date, Amount: parseMoney(amount), Title: strings.Trim(rest, " ，,：:。！!")}
	if !ok || r.Amount == 0 || r.Title == "" || missingEvent(eventTitle(withoutCount(r.Title))) || financialAction.MatchString(r.Title) {
		return moneyEvent{}, false
	}
	in, out := incoming.MatchString(rest), outgoing.MatchString(rest)
	conflict := in && (out || purchase.MatchString(rest) && !strings.Contains(rest, "报销"))
	if conflict || len(outgoing.FindAllString(rest, 2)) > 1 {
		return moneyEvent{}, false
	}
	switch {
	case in:
		r.Kind = "income"
	case out:
		r.Kind = "expense"
	case hint != "":
		r.Kind = hint
	case cleanEvent(rest) == "红包" || cleanEvent(rest) == "礼金":
		return moneyEvent{}, false
	case exactCategory("income", cleanEvent(rest)) && cleanEvent(rest) != "投资":
		r.Kind = "income"
	case purchase.MatchString(rest) || moneyCategory("expense", rest) != "" || consumption.MatchString(cleanMealPrefix(rest)):
		r.Kind = "expense"
	case completedService.MatchString(rest):
		// 陌生服务仍需模型确认消费意图，离线分支不会仅凭这个动作写入。
		r.Kind = "expense"
	default:
		return moneyEvent{}, false
	}
	return r, true
}

func eventTitle(text string) string {
	return cleanEvent(strings.TrimSuffix(strings.TrimSpace(incoming.ReplaceAllString(outgoing.ReplaceAllString(text, " "), " ")), "一共"))
}

func missingEvent(title string) bool {
	switch title {
	case "", "支付", "收款", "给了", "钱款", "交易", "人民币金额", "买了", "点了", "一件", "一个", "给我", "一笔款", "钱", "了", "一笔", "一笔钱", "这笔", "给", "记账", "记一笔", "元", "一共", "买", "共", "在", "总计", "人民币":
		return true
	}
	return false
}

var moneyCategories = map[string][][]string{
	"income": {
		{"工资", "公司发工资", "公司发了工资", "发工资", "发了工资", "发薪水", "发了薪水", "月薪", "薪水", "薪资", "发薪"},
		{"奖金", "发奖金", "发了奖金", "年终奖", "绩效奖", "提成"},
		{"兼职", "稿酬", "稿费", "劳务费", "接单", "外快"},
		{"报销", "差旅报销"},
		{"红包礼金", "红包", "礼金"}, {"副业", "副业收入"},
		{"投资", "利息", "分红", "理财收益", "投资收益"},
	},
	"expense": {
		{"医疗", "洗牙", "补牙", "拔牙", "配眼镜", "药品", "医院", "买药", "买了药", "药费", "感冒药", "买了感冒药", "药店", "挂号", "体检", "诊所", "牙医", "看病"},
		{"教育", "买了书", "买书", "书籍", "课程", "学费", "培训", "教材", "网课", "考试"},
		{"运动", "健身", "运动装备", "运动场地", "球场", "羽毛球"},
		{"人情", "礼物", "红包", "随礼", "孝敬父母"},
		{"通讯", "话费", "宽带", "网费", "流量包", "网络服务"},
		{"日用", "美甲", "理发费", "快递费", "快递", "洗衣", "理发店", "理发", "剪发", "剪头发", "洗头", "寄快递", "话费", "纸巾", "洗发水", "牙膏", "日用品", "清洁", "洗衣液"},
		{"居住", "水电费", "网费", "房租", "电费", "水费", "燃气费", "物业费", "宽带", "供暖", "租金"},
		{"交通", "车费", "骑共享单车", "打车费", "打了个车", "打了个滴滴", "网约车费", "洗车", "修车", "打了辆车", "骑行", "共享单车", "通勤", "油费", "过路费", "地铁", "公交", "打车", "出租车", "网约车", "高铁", "火车票", "机票", "加油", "停车费", "停车", "车票", "滴滴", "打的", "骑车", "公交车", "打滴滴"},
		{"餐饮", "聚餐", "黄焖鸡", "矿泉水", "瓶装水", "豆浆", "可乐", "奶昔", "酸辣粉", "餐费", "拿铁", "美式", "奶咖", "小吃", "饺子", "米粉", "面馆", "面钱", "便饭", "炸串", "烤肉", "串串", "麻辣香锅", "酸奶", "早茶", "吃面", "面条店", "炸酱面", "牛肉面", "盒饭", "早餐店", "零食", "饮品", "馄饨", "煎饼", "面食", "便当", "螺蛳粉", "炸鸡", "奶茶店", "瑞幸", "星巴克", "肯德基", "麦当劳", "早饭", "早餐", "午饭", "午餐", "晚饭", "晚餐", "火锅", "咖啡", "奶茶", "外卖", "夜宵", "吃饭", "蛋糕", "水果", "餐厅", "饭店", "面包", "汉堡", "烧烤", "拉面", "麻辣烫", "奶粉", "牛奶", "饮料", "米饭", "饭钱", "快餐", "面条", "包子"},
		{"娱乐", "会员订阅", "音乐", "订阅", "电影票", "住宿", "电影", "游戏", "演出", "门票", "唱歌", "旅游", "酒店"},
		{"购物", "采购", "数码", "耳机", "家具", "服装", "鼠标", "键盘", "包包", "衣裤", "买了书", "裤子", "裙子", "买了菜", "蔬菜", "菜市场", "衣服", "鞋", "书籍", "买书", "手机", "电脑", "买菜", "超市", "商场", "网购", "淘宝", "京东"},
	},
}

func cleanMealPrefix(text string) string {
	return strings.TrimSpace(mealPrefix.ReplaceAllString(text, ""))
}

var mealPrefix = regexp.MustCompile(`^(?:早上|上午|中午|下午|晚上|下班|上班|我|刚刚|刚才|刚)+`)

func categoryForEvent(kind, title, description string) string {
	if kind == "expense" && title == "水" && strings.Contains(description, "瓶水") {
		return "餐饮"
	}
	if tag := moneyCategory(kind, title); tag != "" {
		return tag
	}
	if tag := moneyCategory(kind, description); tag != "" {
		return tag
	}
	if kind == "expense" {
		if strings.Contains(description, "吃了") || strings.Contains(description, "喝了") || strings.HasPrefix(cleanMealPrefix(description), "吃") {
			return "餐饮"
		}
		if strings.Contains(description, "买了") || strings.Contains(description, "购买") {
			return "购物"
		}
	}
	return ""
}

func moneyCategory(kind, title string) string {
	for _, group := range moneyCategories[kind] {
		for _, word := range group {
			if strings.Contains(title, word) {
				return group[0]
			}
		}
	}
	return ""
}

func exactCategory(kind, title string) bool {
	for _, group := range moneyCategories[kind] {
		for _, word := range group {
			if title == word {
				return true
			}
		}
	}
	return false
}
