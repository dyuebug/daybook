package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Tool struct {
	ID           string   `json:"id"`
	Parameters   []string `json:"parameters"`
	Identity     string   `json:"identity"`
	Risk         string   `json:"risk"`
	Permission   string   `json:"permission"`
	Preview      bool     `json:"preview"`
	Confirmation bool     `json:"confirmation"`
	Idempotent   bool     `json:"idempotent"`
	Undo         bool     `json:"undo"`
	Limit        int      `json:"limit"`
}

func tool(id, fields, risk string) Tool {
	return Tool{id, strings.Fields(fields), "local", risk, "local." + id, true, risk != "read", true, id == "task.complete", 2000}
}

var registry = []Tool{
	tool("task.list", "title listId date", "read"),
	tool("task.create", "title body date listId", "write"),
	tool("task.update", "id title body date version", "write"),
	tool("task.complete", "id version", "write"),
	tool("task.undo", "id version", "write"),
	tool("calendar.query", "date from to", "read"),
	tool("health.drink", "ml unit date", "write"),
	tool("habit.check", "id title date version", "write"),
	tool("note.create", "title body date", "write"),
	tool("finance.preview", "kind title amount date unit accountId category categoryId", "sensitive"),
	tool("finance.confirm", "kind title amount date unit accountId category categoryId", "sensitive"),
}

func lookup(id string) (Tool, bool) {
	for _, t := range registry {
		if t.ID == id {
			return t, true
		}
	}
	return Tool{}, false
}

var money = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})(\.[0-9]{1,2})?$`)

func validate(s PlanStep) error {
	t, ok := lookup(s.Tool)
	if !ok || s.Tool == "finance.confirm" {
		return ErrInput
	}
	a := s.Args
	data, _ := json.Marshal(a)
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return ErrInput
	}
	for k := range fields {
		if !slices.Contains(t.Parameters, k) {
			return ErrInput
		}
	}
	for _, v := range []int64{a.ID, a.ListID, a.AccountID, a.CategoryID, a.Version} {
		if v < 0 || v > 9007199254740991 {
			return ErrInput
		}
	}
	for _, v := range []string{a.Date, a.From, a.To} {
		if v != "" {
			if _, err := time.Parse(time.DateOnly, v); err != nil || v < "0001-01-01" {
				return ErrInput
			}
		}
	}
	if a.From != "" || a.To != "" {
		from, _ := time.Parse(time.DateOnly, a.From)
		if a.Date != "" || a.From == "" || a.To < a.From || a.To > from.AddDate(0, 0, 41).Format(time.DateOnly) {
			return ErrInput
		}
	}
	title := strings.TrimSpace(a.Title) != ""
	if utf8.RuneCountInString(a.Title) > 500 || utf8.RuneCountInString(a.Body) > 2000 || utf8.RuneCountInString(a.Category) > 100 {
		return ErrInput
	}
	switch s.Tool {
	case "task.create", "note.create":
		ok = title
	case "task.update":
		ok = a.ID > 0 && (title || a.Date != "" || a.Body != "")
	case "task.complete", "task.undo":
		ok = a.ID > 0
	case "health.drink":
		ok = a.ML >= 1 && a.ML <= 10000 && (a.Unit == "" || a.Unit == "ml")
	case "habit.check":
		ok = (a.ID > 0) != title
	case "finance.preview":
		ok = title && (a.Kind == "expense" || a.Kind == "income") && money.MatchString(a.Amount) && strings.Trim(a.Amount, "0.") != "" && (a.Unit == "" || a.Unit == "元" || a.Unit == "CNY") && (a.CategoryID == 0 || a.Category == "")
	}
	if !ok {
		return ErrInput
	}
	return nil
}

type Intent struct{ Steps []PlanStep }

var errNoSteps = errors.New("未能确定操作")

// 严格逐层读取对象，避免默认解码的大小写别名、重复字段和 null 覆盖。
func object(raw json.RawMessage, allowed ...string) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(strings.NewReader(string(raw)))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return nil, ErrInput
	}
	m := map[string]json.RawMessage{}
	for d.More() {
		k, err := d.Token()
		key, ok := k.(string)
		if err != nil || !ok || m[key] != nil || !slices.Contains(allowed, key) {
			return nil, ErrInput
		}
		var v json.RawMessage
		if d.Decode(&v) != nil || string(v) == "null" {
			return nil, ErrInput
		}
		m[key] = v
	}
	if _, err := d.Token(); err != nil || d.Decode(new(any)) != io.EOF {
		return nil, ErrInput
	}
	return m, nil
}
func decodeIntent(raw string) (Intent, error) {
	var out Intent
	if len(raw) > 32768 || !utf8.ValidString(raw) {
		return out, ErrInput
	}
	root, err := object([]byte(raw), "steps")
	var steps []json.RawMessage
	if err != nil || json.Unmarshal(root["steps"], &steps) != nil || len(steps) > 5 {
		return out, ErrInput
	}
	if len(steps) == 0 {
		return out, errNoSteps
	}
	for _, v := range steps {
		m, err := object(v, "tool", "args")
		var s PlanStep
		if err != nil || json.Unmarshal(m["tool"], &s.Tool) != nil {
			return Intent{}, ErrInput
		}
		t, ok := lookup(s.Tool)
		if !ok {
			return Intent{}, ErrInput
		}
		args, err := object(m["args"], t.Parameters...)
		if err != nil || json.Unmarshal(m["args"], &s.Args) != nil || validate(s) != nil {
			return Intent{}, ErrInput
		}
		for key, b := range args {
			if string(b) == "0" || string(b) == "-0" || string(b) == `""` {
				return Intent{}, ErrInput
			}
			if key == "body" && strings.TrimSpace(s.Args.Body) == "" {
				return Intent{}, ErrInput
			}
		}
		out.Steps = append(out.Steps, s)
	}
	return out, nil
}

func control(text string) bool { return text == "确认" || text == "取消" || text == "撤销" }
func command(line string) (PlanStep, bool) {
	cmd, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
	rest = strings.TrimSpace(rest)
	s := PlanStep{}
	a := &s.Args
	switch cmd {
	case "查看任务", "查询任务", "待办列表":
		s.Tool = "task.list"
		a.Title = rest
	case "查询日历", "日历", "查看日历":
		s.Tool = "calendar.query"
		a.Date = rest
	case "新建任务", "添加任务", "创建任务", "待办", "/task":
		s.Tool = "task.create"
		a.Title = rest
	case "备忘录", "新建备忘录", "记录备忘录":
		s.Tool = "note.create"
		a.Title, a.Body, _ = strings.Cut(rest, "\n")
	case "完成任务", "撤销任务", "修改任务":
		s.Tool = map[string]string{"完成任务": "task.complete", "撤销任务": "task.undo", "修改任务": "task.update"}[cmd]
		id, tail, _ := strings.Cut(rest, " ")
		a.ID, _ = strconv.ParseInt(id, 10, 64)
		a.Title = strings.TrimSpace(tail)
	case "饮水", "喝水":
		s.Tool = "health.drink"
		a.Unit = "ml"
		v, ok := strings.CutSuffix(rest, "ml")
		if !ok {
			v = strings.TrimSuffix(rest, "毫升")
		}
		a.ML, _ = strconv.Atoi(strings.TrimSpace(v))
	case "习惯打卡", "打卡":
		s.Tool = "habit.check"
		if id, err := strconv.ParseInt(rest, 10, 64); err == nil {
			a.ID = id
		} else {
			a.Title = rest
		}
	case "支出", "收入":
		s.Tool = "finance.preview"
		a.Kind = map[string]string{"支出": "expense", "收入": "income"}[cmd]
		a.Amount, a.Title, _ = strings.Cut(rest, " ")
	default:
		return s, false
	}
	return s, true
}
func commands(text string) []string {
	return strings.Split(strings.ReplaceAll(text, ";", "；"), "；")
}

func rules(text string) (Intent, bool, error) {
	var out Intent
	parts := commands(text)
	if len(parts) > 5 {
		return out, true, ErrInput
	}
	for _, part := range parts {
		s, ok := command(part)
		if !ok {
			return Intent{}, len(parts) > 1, ErrInput
		}
		if err := validate(s); err != nil {
			return Intent{}, true, err
		}
		out.Steps = append(out.Steps, s)
	}
	return out, true, nil
}

func LocalSteps(text string) ([]PlanStep, bool) {
	intent, known, _ := rules(text)
	return intent.Steps, known
}

var errModel = errors.New("模型不可用或输出不合规，未执行业务。可改用本地指令")

// 已识别的缺参指令始终由本机规则继续解析，避免把中间补充的金额等单独发给模型。
func localFollowUp(previous, text string) (string, error) {
	if _, known := command(commands(text)[0]); known {
		return text, nil
	}
	parts := commands(previous)
	if _, known := command(parts[len(parts)-1]); !known {
		return text, nil
	}
	combined := previous + " " + text
	if utf8.RuneCountInString(combined) > 2000 {
		return "", ErrInput
	}
	return combined, nil
}

func (e Engine) interpret(ctx context.Context, m Message) (Intent, error) {
	if intent, known, err := rules(m.Text); known {
		return intent, err
	}
	if m.ModelID == "local" || e.Model == nil {
		return Intent{}, ErrInput
	}
	if !e.Model.AllowAgentInput(m.Text) {
		return Intent{}, ErrForbidden
	}
	var prompt strings.Builder
	prompt.WriteString(`仅按用户明确意图提取 JSON {"steps":[{"tool":"task.create","args":{"title":"示例"}}]}。不确定返回 {"steps":[]}。禁止执行、授权、确认或猜测编号。最多5步。日期 YYYY-MM-DD，编号和 ml 为正整数，金额为十进制字符串，kind 仅 expense/income。允许的工具与参数：`)
	for _, t := range registry {
		if t.ID != "finance.confirm" {
			prompt.WriteString("\n" + t.ID + " " + strings.Join(t.Parameters, " "))
		}
	}
	text, _ := json.Marshal(m.Text)
	prompt.WriteString("\n用户输入：" + string(text))
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	raw, err := e.Model.PlanAgent(bounded, m.ModelID, prompt.String(), m.ModelRevision)
	if err != nil || bounded.Err() != nil {
		return Intent{}, errModel
	}
	intent, err := decodeIntent(raw)
	if errors.Is(err, errNoSteps) {
		return Intent{}, ErrInput
	}
	if err != nil {
		return Intent{}, errModel
	}
	// 财务金额和对象编号必须在用户本轮原文中有独立的数字依据。
	numbers := numericEvidence.FindAllString(m.Text, -1)
	for _, step := range intent.Steps {
		a := step.Args
		for _, id := range []int64{a.ID, a.AccountID, a.ListID, a.CategoryID, int64(a.ML)} {
			if id > 0 && !slices.Contains(numbers, strconv.FormatInt(id, 10)) {
				return Intent{}, ErrInput
			}
		}
		if a.Amount != "" && !slices.ContainsFunc(numbers, func(n string) bool { return money.MatchString(n) && cents(n) == cents(a.Amount) }) {
			return Intent{}, ErrInput
		}
	}
	return intent, nil
}

// 先完整取出带符号、分隔符、日期或时间的数字，禁止从中截取一段当金额或编号。
var numericEvidence = regexp.MustCompile(`(?:[负－−＋+\-]\s*)?[.．]?[0-9]+(?:(?:[./,年月日:：．+\-]|[eE][+-]?)[0-9]+)*[年月日时分秒万亿%％]?`)

func cents(s string) string {
	whole, frac, _ := strings.Cut(s, ".")
	return whole + (frac + "00")[:2]
}
