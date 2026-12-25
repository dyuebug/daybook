package assistant

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"daybook/backend/internal/finance"
)

// 每个绑定账号独立保留短期操作上下文。只存交易引用和待确认草稿，确认时重新验证版本。
type ledgerContext struct {
	Owner                       string
	LastID, LastVersion, LastAt int64
	Pending                     []finance.Transaction
	Inferred                    [][]string
	Operation                   string
	Expires                     int64
}
type ledgerTurn struct {
	*Service
	*ledgerContext
	finance.State
	now             time.Time
	source, request string
}

func (a *Service) newLedgerTurn(s *state, now time.Time) (*ledgerTurn, error) {
	book, err := finance.StateAt(a.DB, now)
	if err != nil {
		return nil, err
	}
	if loc, err := time.LoadLocation(book.Settings.Timezone); err == nil && book.Settings.Timezone != "" {
		now = now.In(loc)
	}
	if s.Ledgers == nil {
		s.Ledgers = make(map[string]*ledgerContext)
	}
	source := s.source
	if source == "" {
		source = "web"
	}
	owner := fmt.Sprintf("%x", sha256.Sum256([]byte(source+"/"+s.scope)))
	memory := s.Ledgers[source]
	if memory == nil || memory.Owner != owner {
		memory = &ledgerContext{Owner: owner}
		s.Ledgers[source] = memory
	}
	key := s.request
	if key == "" {
		key = rand.Text()
	}
	key = fmt.Sprintf("%x", sha256.Sum256([]byte(owner+"/"+key)))
	return &ledgerTurn{a, memory, book, now, "agent-" + source, key}, nil
}

var (
	financeTerms      = regexp.MustCompile(`记账|入账|查账|账单|支出|收入|转账|还款|上一笔|刚才.{0,8}(?:金额|支付|写错|付的|改为|是用)|确认删除|取消删除|收支|余额|退款|还信用卡|借入|借出|借给|还给|收回借款|花了多少|花了几|花费多少|消费多少|消费了多少|(?:人民币|现金|微信|支付宝|信用卡|花呗|白条|银行卡|借款|还了|借了|发工资|花费|实付|付款|到账|稿费|退了|转[到给入出]?)[^0-9]*[0-9]`)
	financialAction   = regexp.MustCompile(`转账|转了|转给|转到|转入|转出|借款|还款|还了|还给|偿还|退款|退了|退回|存款|存入|取出|提现|余额`)
	namedCategory     = regexp.MustCompile(`[，, ]*(?:分类[为是：: ]*|#)([\p{Han}a-zA-Z/]+)$`)
	directInstruction = regexp.MustCompile(`^(?:(?:请)?帮我)?(?:添加待办|提醒我|记到笔记|记一下|记录笔记|创建待办|新建待办)`)
)

func (t *ledgerTurn) respond(ctx context.Context, text, model string) (string, error) {
	if answer, handled, err := t.confirm(text); handled {
		return answer, err
	}
	if draftCommand.MatchString(text) {
		return t.editDraft(ctx, text, model)
	}
	t.Pending, t.Inferred = nil, nil
	command, args, _ := strings.Cut(text, " ")
	args = strings.TrimSpace(args)
	switch command {
	case "/income", "/expense":
		reply, _, err := t.createMoney(command[1:], args, t.now)
		return reply, err
	case "/ledger":
		return t.month(args)
	}
	if strings.HasPrefix(text, "/") {
		return moneyHelp, nil
	}
	if answer, handled, err := t.correct(text); handled {
		return answer, err
	}
	if answer, handled, err := t.query(text); handled {
		return answer, err
	}
	if directInstruction.MatchString(text) {
		if t.Settings.AllowModel && model != "" {
			reply, handled, err := t.extractAction(ctx, model, text, t.now, nil)
			if handled || err != nil {
				return reply, err
			}
		}
		return "没有入账。涉及金额的待办或笔记可以使用 /task 或 /note 保存在本机。", nil
	}
	if answer, handled, err := t.complexTrade(text); handled {
		return answer, err
	}
	result, err := t.parseDrafts(ctx, text, model, false)
	if err != nil {
		if errors.Is(err, errDraft) {
			return moneyHelp, nil
		}
		return err.Error(), nil
	}
	return t.preview(result.Items), nil
}

// 明示账户优先于规则。仅当通用账户类型唯一时才使用简称。
var accountAliases = map[string][]string{
	"cash": {"现金"}, "wechat": {"微信零钱", "微信"}, "alipay": {"支付宝"}, "bank": {"银行卡", "储蓄卡"}, "credit": {"信用卡"}, "huabei": {"花呗"}, "baitiao": {"白条"},
}

func (t *ledgerTurn) account(text string) (int64, string, error) {
	var chosen int64
	rest := text
	for {
		name := ""
		var id int64
		for _, a := range t.Accounts {
			if a.Kind != "history" && len(a.Name) > len(name) && strings.Contains(rest, a.Name) {
				name = a.Name
				id = a.ID
			}
		}
		if id == 0 {
			break
		}
		if !t.usableAccount(id) || chosen != 0 && id != chosen {
			return 0, "", errors.New("没有入账，请只指定一个启用的账户。")
		}
		chosen = id
		rest = strings.ReplaceAll(rest, name, "")
	}
	for kind, aliases := range accountAliases {
		for _, alias := range aliases {
			if !strings.Contains(rest, alias) {
				continue
			}
			var id int64
			for _, a := range t.Accounts {
				if !a.Archived && a.Kind == kind {
					if id != 0 {
						return 0, "", errors.New("没有入账，存在多个" + alias + "账户，请写明完整账户名称。")
					}
					id = a.ID
				}
			}
			if id == 0 || chosen != 0 && chosen != id {
				return 0, "", errors.New("没有入账，找不到唯一的" + alias + "账户，请先在个人记账中核对账户。")
			}
			chosen = id
			rest = strings.ReplaceAll(rest, alias, "")
		}
	}
	if chosen != 0 {
		rest = strings.TrimSpace(rest)
		rest = strings.TrimPrefix(rest, "用")
		rest = strings.TrimPrefix(rest, "通过")
	}
	return chosen, rest, nil
}

func (t *ledgerTurn) usableAccount(id int64) bool {
	for _, a := range t.Accounts {
		if a.ID == id {
			return !a.Archived && a.Kind != "history"
		}
	}
	return false
}
func (t *ledgerTurn) accountLabel(id int64) string {
	for _, a := range t.Accounts {
		if a.ID == id {
			return a.Name
		}
	}
	return ""
}
func (t *ledgerTurn) categoryLabel(id int64) string {
	for _, cat := range t.Categories {
		if cat.ID != id {
			continue
		}
		if cat.ParentID == 0 {
			return cat.Name
		}
		for _, parent := range t.Categories {
			if parent.ID == cat.ParentID {
				return parent.Name + "/" + cat.Name
			}
		}
	}
	return ""
}

func (t *ledgerTurn) category(kind, name string) int64 {
	if name == "" {
		return 0
	}
	var id int64
	for _, c := range t.Categories {
		if c.Direction != kind || !c.Enabled {
			continue
		}
		if c.Name != name && (!strings.Contains(name, "/") || t.categoryLabel(c.ID) != name) {
			continue
		}
		if c.ParentID != 0 && !t.activeCategory(kind, c.ParentID) {
			continue
		}
		if id != 0 {
			return 0
		}
		id = c.ID
	}
	return id
}

func (t *ledgerTurn) activeCategory(kind string, id int64) bool {
	for _, c := range t.Categories {
		if c.Direction == kind && c.ID == id && c.Enabled {
			if c.ParentID == 0 {
				return true
			}
			for _, p := range t.Categories {
				if p.ID == c.ParentID {
					return p.Enabled
				}
			}
		}
	}
	return false
}

func (t *ledgerTurn) rule(kind, text string) finance.Rule {
	var match finance.Rule
	for _, r := range t.Rules {
		if !r.Enabled || r.Direction != kind || r.Keyword == "" || !strings.Contains(strings.ToLower(text), strings.ToLower(r.Keyword)) {
			continue
		}
		if match.ID == 0 || r.Priority > match.Priority || r.Priority == match.Priority && len(r.Keyword) > len(match.Keyword) {
			match = r
		}
	}
	return match
}

// 从启用分类中解析二级名称，允许用户停用内置分类。
var subcategories = [][]string{
	{"餐饮/外卖", "外卖", "饿了么"},
	{"餐饮/饮料", "饮料", "咖啡", "拿铁", "饮品", "奶茶", "瑞幸", "星巴克", "可乐", "牛奶", "矿泉水", "美式"},
	{"餐饮/零食", "零食", "饼干", "蛋糕", "面包"},
	{"餐饮/聚餐", "聚餐", "火锅", "聚会"},
	{"餐饮/早餐", "早饭", "早餐", "早上", "早晨", "今早", "早茶"},
	{"餐饮/午餐", "午餐", "午饭", "中午"},
	{"餐饮/晚餐", "晚餐", "晚饭", "晚上", "昨晚"},
	{"交通/打车", "打车", "滴滴", "打的", "网约车", "出租"},
	{"购物/服装", "衣服", "裤子", "鞋", "裙子", "衣裤", "皮带"},
	{"购物/数码", "耳机", "键盘", "鼠标", "电脑", "手机", "数码"},
	{"购物/日用品", "纸巾", "牙膏", "日用品", "洗发水", "清洁", "洗衣液"},
	{"通讯/宽带", "宽带", "网费"},
	{"医疗/药品", "药店", "买药", "药费", "感冒药"},
	{"娱乐/会员订阅", "订阅", "会员续费", "续费会员"},
	{"学习/书籍", "书籍", "买书", "教材"},
	{"学习/课程", "课程", "网课"},
}
var legacyNames = map[string]string{"教育": "学习", "居住": "住房", "日用": "购物/日用品", "投资": "投资收益", "报销": "其他收入"}

func (t *ledgerTurn) classify(kind, tag, title, text string) int64 {
	if kind == "income" && strings.Contains(title, "利息") {
		tag = "利息"
	}
	if mapped := legacyNames[tag]; mapped != "" {
		tag = mapped
	}
	if kind == "expense" {
		for _, group := range subcategories {
			if !strings.HasPrefix(group[0], tag+"/") {
				continue
			}
			for _, word := range group[1:] {
				if strings.Contains(text, word) {
					if id := t.category(kind, group[0]); id != 0 {
						return id
					}
				}
			}
		}
		for _, c := range t.Categories {
			if c.ParentID != 0 && c.Enabled && strings.Contains(title, c.Name) && strings.HasPrefix(t.categoryLabel(c.ID), tag+"/") && t.activeCategory(kind, c.ID) {
				return c.ID
			}
		}
	}
	if id := t.category(kind, tag); id != 0 {
		return id
	}
	if kind == "income" {
		return t.category(kind, "其他收入")
	}
	return t.category(kind, "其他")
}

func (t *ledgerTurn) localEvent(text string, withModel bool) (moneyEvent, bool, error) {
	account, clean, err := t.account(text)
	if err != nil {
		return moneyEvent{}, false, err
	}
	explicit := namedCategory.FindStringSubmatch(clean)
	clean = namedCategory.ReplaceAllString(clean, "")
	if account != 0 && purchaseBare.MatchString(clean) {
		clean += "元"
	}
	hint := ""
	for _, kind := range []string{"expense", "income"} {
		if t.rule(kind, clean).ID != 0 {
			if hint != "" {
				return moneyEvent{}, false, errors.New("同时匹配收支规则，请指明收入或支出。")
			}
			hint = kind
		}
	}
	r, ok := parseEvent(clean, t.now, hint)
	if !ok {
		return moneyEvent{}, false, nil
	}
	title := eventTitle(withoutCount(r.Title))
	if !simpleEvent.MatchString(title) || missingEvent(title) {
		return moneyEvent{}, false, nil
	}
	tag := categoryForEvent(r.Kind, title, r.Title)
	exact := exactCategory(r.Kind, title) || exactCategory(r.Kind, r.Title)
	if explicit != nil {
		r.Tag = explicit[1]
	} else if !exact && t.rule(r.Kind, text).ID == 0 {
		if withModel && account == 0 {
			return moneyEvent{}, false, nil
		}
		if !outgoing.MatchString(r.Title) && !incoming.MatchString(r.Title) && !purchase.MatchString(r.Title) && !consumption.MatchString(cleanMealPrefix(r.Title)) && tag == "" {
			return moneyEvent{}, false, nil
		}
	}
	r.Title = title
	return r, true, nil
}

func (t *ledgerTurn) build(r moneyEvent, text string, explicit bool) (finance.Transaction, error) {
	tr := finance.Transaction{Date: r.Date, Time: t.now.Format("15:04"), Title: r.Title, Note: r.Body, Type: r.Kind, Amount: finance.Money(r.Amount), IncludeInStats: true, IncludeInBudget: r.Kind == "expense", Source: t.source, RequestID: t.request}
	account, _, err := t.account(text)
	if err != nil {
		return tr, err
	}
	rule := t.rule(r.Kind, text)
	if account == 0 {
		account = rule.AccountID
		if account == 0 {
			account = t.Settings.DefaultAccountID
			if r.Kind == "income" && t.Settings.IncomeAccountID != 0 {
				account = t.Settings.IncomeAccountID
			}
		}
	}
	if !t.usableAccount(account) {
		return tr, errors.New("没有入账，请写明一个可用账户或先设置默认账户。")
	}
	tr.AccountID = account
	if explicit && r.Tag != "" || namedCategory.MatchString(text) {
		tr.CategoryID = t.category(r.Kind, r.Tag)
		if tr.CategoryID == 0 {
			return tr, errors.New("没有入账，请核对指定的分类是否已启用，重名时写成「一级/二级」。")
		}
	} else if t.activeCategory(r.Kind, rule.CategoryID) {
		tr.CategoryID = rule.CategoryID
		tr.Merchant = rule.Keyword
	} else {
		tag := r.Tag
		if t.category(r.Kind, tag) == 0 && legacyNames[tag] == "" {
			tag = categoryForEvent(r.Kind, r.Title, text)
		}
		tr.CategoryID = t.classify(r.Kind, tag, r.Title, text)
	}
	if tr.CategoryID == 0 {
		return tr, errors.New("没有入账，请指定启用的分类。")
	}
	return tr, nil
}

func (t *ledgerTurn) postEvent(r moneyEvent, text string, explicit bool) (string, bool, error) {
	tr, err := t.build(r, text, explicit)
	if err != nil {
		return err.Error(), true, nil
	}
	item := draftItem{Transaction: tr, Inferred: []string{"time"}}
	if !moneyDate.MatchString(text) {
		item.Inferred = append(item.Inferred, "date")
	}
	if id, _, _ := t.account(text); id == 0 {
		item.Inferred = append(item.Inferred, "accountId")
	}
	if !explicit || r.Tag == "" {
		item.Inferred = append(item.Inferred, "categoryId")
	}
	return t.preview([]draftItem{item}), true, nil
}

func (t *ledgerTurn) modelMoney(i agentAction, text string) (string, bool, error) {
	r, ok := moneyEvidence(text, t.now)
	title := strings.TrimSpace(i.Title)
	if !ok || r.Kind != i.Action || r.Amount != parseMoney(i.Amount.String()) || i.Date != "" && r.Date != ledgerDate(i.Date, t.now) ||
		!strings.Contains(r.Title, title) || !strings.Contains(r.Title, i.Body) || missingEvent(eventTitle(title)) {
		return moneyHelp, true, nil
	}
	r.Title, r.Tag, r.Body = title, i.Tag, i.Body
	return t.postEvent(r, text, false)
}

func (a *Service) modelMoney(i agentAction, text string, now time.Time) (string, bool, error) {
	t, err := a.newLedgerTurn(&state{}, now)
	if err != nil {
		return "", true, err
	}
	return t.modelMoney(i, text)
}
