package assistant

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type profile struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// 配置表单、微信菜单和切换校验共用同一份助手目录。
var profiles = []profile{
	{"日程", "待办与提醒"},
	{"学习", "文档检索与学习问答"},
}

func knownAgent(name string) bool {
	for _, p := range profiles {
		if name == p.Name {
			return true
		}
	}
	return false
}

type commandInfo struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

var commands = []commandInfo{
	{"/help", "显示全部指令，也可发送「菜单」「功能」「帮助」"},
	{"/new", "保存当前对话，开始新对话"},
	{"/clear", "清空当前上下文，不生成存档，保留消息记录"},
	{"/agent", "查看日程、学习两个助手"},
	{"/agent <名称>", "切换助手，例如 /agent 学习"},
	{"/status", "查看当前助手、模型和微信连接状态"},
	{"/today", "查看今天未完成的待办及编号"},
	{"/task [日期] [时间] 标题", "例如 /task 明天 09:00 复习，也可说「明天下午三点提醒我读书」"},
	{"/expense [日期] 金额 [#分类] 事项", "例如 /expense 昨天 25 #餐饮 午饭，或直接发「下班打车32元」"},
	{"/income [日期] 金额 [#分类] 来源", "例如 /income 8000 #工资 十二月工资，或直接发「工资到账8000元」"},
	{"/ledger [YYYY-MM]", "查看本月或指定月份的收入、支出和结余"},
	{"一句话记账", "微信午餐25元、银行卡转100到微信、上个月餐饮花了多少。多笔用逗号分隔。单笔和多笔都要核对后回复确认记账。"},
	{"纠正账单", "上一笔改成餐饮、刚才金额写错了，是38元、删除上一笔（需二次确认）"},
	{"/done <编号>", "完成待办，例如 /done 12"},
	{"/note <标题>", "换行输入正文，保存为助手文档"},
	{"/docs [关键词]", "搜索已导入的文档，或直接发送链接收藏"},
	{"自然语言操作", "配置模型后，可说「帮我添加待办，明天复习英语」或「记一下：今天的学习心得……」"},
}

func (a *Service) reply(ctx context.Context, s *state, text string, now time.Time) (string, error) {
	original := text
	text = strings.TrimSpace(text)
	switch text {
	case "/help", "菜单", "帮助", "功能":
		var help strings.Builder
		for _, c := range commands {
			fmt.Fprintf(&help, "%s  %s\n", c.Command, c.Description)
		}
		return strings.TrimSpace(help.String()), nil
	case "/agent":
		var list strings.Builder
		for _, p := range profiles {
			fmt.Fprintf(&list, "%s · %s\n", p.Name, p.Description)
		}
		return list.String() + "发送 /agent 和助手名称进行切换，例如 /agent 学习。", nil
	case "/status":
		model := s.Model
		if model == "" {
			model = "本地指令"
		}
		wechat := "未连接"
		if a.wechatStatus().Status == "connected" {
			wechat = "已连接"
		}
		qq := "未连接"
		if a.qqStatus().Status == "connected" {
			qq = "已连接"
		}
		return fmt.Sprintf("%s助手 · %s · 微信%s · QQ%s", s.Agent, model, wechat, qq), nil
	}
	if name, ok := strings.CutPrefix(text, "/agent "); ok {
		name = strings.TrimSpace(name)
		if !knownAgent(name) {
			return "找不到该助手，发送 /agent 查看可用助手。", nil
		}
		s.Agent = name
		return "已切换到" + s.Agent + "助手。", nil
	}
	if response, ok, err := a.basicCommand(text, now); ok || err != nil {
		return response, err
	}
	if ledgerMessage(text) && !strings.HasPrefix(text, "/note ") {
		s.private = true
		t, err := a.newLedgerTurn(s, now)
		if err != nil {
			return "", err
		}
		return t.respond(ctx, text, s.Model)
	}
	if strings.HasPrefix(text, "/") {
		return "无法识别该指令，请发送 /help 查看用法。", nil
	}
	if s.Model != "" {
		// 意图识别和普通问答共用预算，避免两次模型调用超过网页写入期限。
		ctx, cancel := context.WithTimeout(ctx, 100*time.Second)
		defer cancel()
		if looksLikeAgentAction(text) {
			response, handled, err := a.handleAgentAction(ctx, s.Model, original, now)
			if handled || err != nil {
				return response, err
			}
		}
		return a.modelReply(ctx, *s, text)
	}
	if s.Agent == "学习" {
		return a.documentSummary(text)
	}
	return "当前使用本地指令。试试「今日待办」「明天上午九点提醒我读书」或「下班打车32元」。发送 /ledger 查看本月收支。自然语言创建待办、记录笔记和自由问答需先在设置中配置 Agent 助手模型服务。", nil
}

// 仅消费可识别的指令，普通提问继续交由学习检索或本机模型处理。
func (a *Service) executeCommand(text string, now time.Time) (string, bool, error) {
	text = strings.TrimSpace(text)
	if response, handled, err := a.basicCommand(text, now); handled || err != nil {
		return response, handled, err
	}
	if !ledgerMessage(text) {
		return "", false, nil
	}
	t, err := a.newLedgerTurn(&state{}, now)
	if err != nil {
		return "", true, err
	}
	response, err := t.respond(context.Background(), text, "")
	return response, true, err
}

func (a *Service) basicCommand(text string, now time.Time) (string, bool, error) {
	command, args, _ := strings.Cut(text, " ")
	args = strings.TrimSpace(args)
	switch command {
	case "/today", "今日待办", "今天的待办":
		if args == "" {
			reply, err := a.todayTasks(now)
			return reply, true, err
		}
	case "/task":
		now, err := a.taskTime(now)
		if err != nil {
			return "", true, err
		}
		return a.createTask(args, now)
	case "/done":
		id, err := strconv.ParseInt(strings.TrimPrefix(args, "#"), 10, 64)
		if err != nil || id < 1 {
			return "", true, errors.New("请发送 /done 待办编号")
		}
		title, err := a.setTaskDone(id, true)
		if err != nil {
			return "", true, errors.New("未找到该待办，请核对编号")
		}
		return "已完成「" + title + "」", true, nil
	case "/docs":
		summary, err := a.documentSummary(args)
		return summary, true, err
	case "/note":
		name, body, ok := strings.Cut(args, "\n")
		if !ok {
			return "", true, errors.New("请在 /note 后输入标题，换行输入正文")
		}
		doc, err := a.importDocument(name, body)
		if err != nil {
			return "", true, err
		}
		return "已导入「" + doc.Title + "」", true, nil
	}
	if u, err := url.Parse(text); err == nil && (u.Scheme == "https" || u.Scheme == "http") &&
		u.Hostname() != "" && u.User == nil && len(strings.Fields(text)) == 1 {
		if _, err := a.importDocument("链接 · "+u.Hostname(), text); err != nil {
			return "", true, err
		}
		return "已收藏链接，仅保存网址。", true, nil
	}
	if parts := reminderPattern.FindStringSubmatch(text); parts != nil && !strings.HasSuffix(text, "吗") {
		now, err := a.taskTime(now)
		if err != nil {
			return "", true, err
		}
		return a.createReminder(parts, now)
	}
	return "", false, nil
}
