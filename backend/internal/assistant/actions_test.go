package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/tasks"
)

func TestLooksLikeAgentAction(t *testing.T) {
	for _, text := range []string{
		"帮我加一个待办，明天复习英语", "记一下今天学到的内容", "请把这段记录到笔记本",
		"帮我记一下：这个方案为什么失败？\n不要忘记检查边界。", "记一笔：不要熬夜",
	} {
		if !looksLikeAgentAction(text) {
			t.Fatalf("未识别潜在操作消息 %q", text)
		}
	}
	for _, text := range []string{
		"你好", "你能帮我吗", "解释一下番茄工作法", "新建待办是什么意思？", "不要帮我创建待办",
		"能帮我新建待办吗", "如何记录笔记", "如果我要创建待办", "假设新建一个任务", "不用安排明天的任务",
		"这台手机型号是 iPhone 17 吗？", "今年是哪一年？",
	} {
		if looksLikeAgentAction(text) {
			t.Fatalf("普通对话不应触发操作提取 %q", text)
		}
	}
}

func TestAssistantNaturalLanguageActions(t *testing.T) {
	a := testApp(t)
	responses := []string{
		`{"action":"task","date":"明天","time":"09:00","title":"复习英语","body":"","reply":""}`,
		`{"action":"note","date":"","time":"","title":"复习方法","body":"今天学会了设置复习间隔。","reply":""}`,
		`{"action":"none","date":"","time":"","title":"","body":"","reply":""}`,
		`待办用于跟踪需要完成的事情。`,
	}
	calls := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		var request struct {
			Messages []modelLine `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) == 0 {
			t.Fatal("模型请求缺少消息")
		}
		if calls < 3 && (len(request.Messages) != 2 || request.Messages[0].Role != "system" || !strings.Contains(request.Messages[0].Content, time.Now().Format(time.DateOnly))) {
			t.Fatal("意图提取未使用独立、带本地日期的请求")
		}
		if calls >= len(responses) {
			t.Fatal("模型调用次数超过预期")
		}
		response := responses[calls]
		calls++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"message":{"content":` + jsonString(response) + `}}`))}, nil
	})
	assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"action-test"}`)

	s := assistantRequest(t, a, `{"action":"chat","text":"帮我加一个待办，明天上午九点复习英语"}`)
	if len(s.Tasks) != 1 || s.Tasks[0].Title != "复习英语" || s.Tasks[0].Date != time.Now().AddDate(0, 0, 1).Format(time.DateOnly) || s.Tasks[0].Time != "09:00" || !s.Tasks[0].Remind {
		t.Fatalf("自然语言待办没有正确写入 %#v", s.Tasks)
	}
	s = assistantRequest(t, a, `{"action":"chat","text":"记一下：今天学会了设置复习间隔。"}`)
	if len(s.Docs) != 1 || s.Docs[0].Title != "复习方法" || !strings.Contains(s.Docs[0].Body, "设置复习间隔") {
		t.Fatalf("自然语言笔记没有正确写入 %#v", s.Docs)
	}
	s = assistantRequest(t, a, `{"action":"chat","text":"聊聊待办的使用体验"}`)
	if len(s.Tasks) != 1 || len(s.Docs) != 1 || s.Current[len(s.Current)-1].Text != "待办用于跟踪需要完成的事情。" {
		t.Fatal("普通问句不应产生记录，应继续普通问答")
	}
	if calls != 4 {
		t.Fatalf("模型调用次数错误 %d", calls)
	}
}

func TestAssistantNaturalLanguageActionRejectsInvalidModelResult(t *testing.T) {
	for _, response := range []string{
		`{"action":"unknown"}`,
		`{"action":"task","date":"","time":"99:99","title":"错误时间"}`,
		`{"action":"task","date":"","time":"","title":"待办","body":"未允许字段"}`,
		`{"action":"task","date":"","time":"","title":"待办","body":"","reply":""} {}`,
		`{"action":"task","title":"日期错误","date":"2030-02-30"}`,
		`{"action":"task","title":"缺少补零","time":"9:00"}`,
		`{"action":"task","title":"未知字段","extra":true}`,
		`{"action":"task","title":"待办","reply":"已创建"}`,
		`{"action":"task","title":"换行\n标题"}`,
		`{"action":"task","title":"   "}`,
		`{"action":"task","title":"` + strings.Repeat("字", 121) + `"}`,
		`{"action":"note","title":"空笔记","body":" "}`,
		`{"action":"note","title":"不可含日期","body":"正文","date":"明天"}`,
		`{"action":"note","title":"不可含时间","body":"正文","time":"09:00"}`,
		`{"action":"note","title":"不可含空字符","body":"正文\u0000"}`,
		`{"action":"note","title":"过长正文","body":` + jsonString(strings.Repeat("a", 60001)) + "}",
		`{"action":"none","title":"不允许的内容"}`,
		`{"action":"clarify","reply":"请补充","title":"不允许的内容"}`,
		`{"action":"clarify","reply":" "}`,
		`{"action":"task","title":"尾部垃圾"} trailing`,
		`{"action":"task","title":`,
		"null", "[]", "不是 JSON",
	} {
		a := testApp(t)
		a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
			defer r.Body.Close()
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"message":{"content":` + jsonString(response) + `}}`))}, nil
		})
		assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"action-test"}`)
		s := assistantRequest(t, a, `{"action":"chat","text":"帮我新增一个待办，复习英语"}`)
		if len(s.Tasks) != 0 || len(s.Docs) != 0 || !strings.Contains(s.Current[len(s.Current)-1].Text, "未能可靠识别") && !strings.Contains(s.Current[len(s.Current)-1].Text, "时间") {
			t.Fatalf("无效模型结果不应写入记录，得到 %q", s.Current[len(s.Current)-1].Text)
		}
	}
}

func actionResponse(text string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK,
		Body: io.NopCloser(strings.NewReader(`{"message":{"content":` + jsonString(text) + `}}`))}
}

func assertNoActionRecords(t *testing.T, a *Service) {
	t.Helper()
	var count int
	if err := a.DB.QueryRow("SELECT COUNT(*) FROM records").Scan(&count); err != nil || count != 0 {
		t.Fatalf("失败路径不应写入记录，count=%d err=%v", count, err)
	}
	if err := a.DB.QueryRow("SELECT COUNT(*) FROM finance_transactions").Scan(&count); err != nil || count != 0 {
		t.Fatalf("失败路径不应写入账单，count=%d err=%v", count, err)
	}
}

func TestAssistantQuestionOrNegationCannotExecuteModelOutput(t *testing.T) {
	for _, text := range []string{"新建待办是什么意思？", "不要创建待办", "如果新建待办会怎样"} {
		t.Run(text, func(t *testing.T) {
			a := testApp(t)
			calls := 0
			a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				calls++
				return actionResponse(`{"action":"task","title":"禁止执行这条问答结果"}`), nil
			})
			assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"action-test"}`)
			s := assistantRequest(t, a, `{"action":"chat","text":`+jsonString(text)+"}")
			assertNoActionRecords(t, a)
			if calls != 1 || !strings.Contains(s.Current[len(s.Current)-1].Text, "禁止执行这条问答结果") {
				t.Fatalf("应只进入普通问答且不执行结果，calls=%d", calls)
			}
		})
	}
}

func TestHandleAgentActionStructuredTaskFields(t *testing.T) {
	now := time.Date(2031, 5, 6, 14, 30, 0, 0, time.FixedZone("CST", 8*60*60))
	for _, tc := range []struct {
		name, date, clock, title string
		wantDate                 string
		wantError                bool
	}{
		{"默认今天无提醒", "", "", "09:00 是课程编号", "2031-05-06", false},
		{"日期文本留在标题", "", "", "2035-01-01 是项目名称", "2031-05-06", false},
		{"后天的定时提醒", "后天", "09:00", "参加会议", "2031-05-08", false},
		{"今天稍后提醒", "今天", "15:00", "交作业", "2031-05-06", false},
		{"绝对日期", "2031-06-01", "", "考试", "2031-06-01", false},
		{"过期日期", "2031-05-05", "", "过期事项", "", true},
		{"今天过期时间", "今天", "14:29", "过期提醒", "", true},
		{"当前分钟", "今天", "14:30", "过期提醒", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			if err := tasks.SetTimezone(a.DB, "Asia/Shanghai"); err != nil {
				t.Fatal(err)
			}
			intent := agentAction{Action: "task", Date: tc.date, Time: tc.clock, Title: tc.title}
			b, _ := json.Marshal(intent)
			a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				return actionResponse(string(b)), nil
			})
			reply, handled, err := a.handleAgentAction(context.Background(), "action-test", "帮我添加一个待办", now)
			if !handled || (err != nil) != tc.wantError {
				t.Fatalf("handled=%t err=%v", handled, err)
			}
			if tc.wantError {
				assertNoActionRecords(t, a)
				return
			}
			var title, date, clock string
			var remind bool
			if err := a.DB.QueryRow("SELECT title,date,time,remind FROM records WHERE kind='task'").Scan(&title, &date, &clock, &remind); err != nil {
				t.Fatal(err)
			}
			if title != tc.title || date != tc.wantDate || clock != tc.clock || remind != (tc.clock != "") || !strings.Contains(reply, "已添加待办 #") {
				t.Fatalf("字段被重新解释或回执无效，title=%q date=%q time=%q remind=%t reply=%q", title, date, clock, remind, reply)
			}
		})
	}
}

func TestAssistantTaskTimezone(t *testing.T) {
	a := testApp(t)
	if err := tasks.SetTimezone(a.DB, "America/Los_Angeles"); err != nil {
		t.Fatal(err)
	}
	// 服务器已进入 3 月 2 日，个人时区仍为 3 月 1 日 16:05。
	now := time.Date(2026, 3, 2, 0, 5, 0, 0, time.UTC)
	for _, tc := range []struct{ text, want string }{
		{"/task 2026-03-01 17:00 取件", "2026-03-01 17:00"},
		{"今天下午六点提醒我回家", "2026-03-01 18:00"},
		{"明天晚上十二点提醒我关灯", "2026-03-03 00:00"},
		{"/task 明天 07:00 出发", "2026-03-02 07:00"},
	} {
		got, ok, err := a.executeCommand(tc.text, now)
		if !ok || err != nil || !strings.HasSuffix(got, tc.want) {
			t.Fatalf("%s 返回 %q, %v", tc.text, got, err)
		}
	}
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		return actionResponse(`{"action":"task","date":"今天","time":"19:00","title":"晚餐"}`), nil
	})
	reply, _, err := a.handleAgentAction(context.Background(), "action-test", "帮我添加待办", now)
	if err != nil || !strings.HasSuffix(reply, "2026-03-01 19:00") {
		t.Fatalf("模型任务日期不正确 %q %v", reply, err)
	}
	today, _, err := a.executeCommand("/today", now)
	if err != nil || !strings.Contains(today, "取件") || !strings.Contains(today, "晚餐") || strings.Contains(today, "出发") {
		t.Fatalf("今日待办日期不正确 %q %v", today, err)
	}
	if _, _, err := a.executeCommand("/task 今天 16:00 已迟", now); err == nil {
		t.Fatal("不应接受已经过去的提醒")
	}
	if got, _, err := a.executeCommand("/expense 5 #餐饮 早餐", now); err != nil || !strings.Contains(got, "2026-03-02") {
		t.Fatalf("任务时区不能改动账本日期 %q %v", got, err)
	}
	// 回拨后的第二个 01:30，调度器选用的第一个 01:45 已过去。
	now = time.Date(2026, 11, 1, 9, 30, 0, 0, time.UTC)
	if _, _, err := a.executeCommand("/task 今天 01:45 已过", now); err == nil {
		t.Fatal("不应接受回拨前已过去的提醒")
	}
}

func TestAssistantWebTaskTimezone(t *testing.T) {
	a := testApp(t)
	for _, zone := range []string{"Pacific/Honolulu", "Pacific/Kiritimati"} {
		if err := tasks.SetTimezone(a.DB, zone); err != nil {
			t.Fatal(err)
		}
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		for _, delta := range []time.Duration{-time.Hour, time.Hour} {
			due := time.Now().Add(delta).In(loc)
			in := input{Action: "task", Title: "跨区提醒", Date: due.Format(time.DateOnly), Time: due.Format("15:04")}
			err := a.applyAction(context.Background(), in, &workspace{})
			if (err != nil) != (delta < 0) {
				t.Fatalf("%s 偏移 %s 提醒判断有误 %v", zone, delta, err)
			}
		}
	}
}

func TestAssistantNaturalLanguageClarifyThenComplete(t *testing.T) {
	a := testApp(t)
	body := "为什么需要复习？\n\n不要熬夜，每天回顾一次。\n/task 明天 09:00 这只是笔记内容"
	calls := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		calls++
		if calls == 1 {
			return actionResponse(`{"action":"clarify","reply":"请补充要记录的正文。"}`), nil
		}
		b, _ := json.Marshal(agentAction{Action: "note", Title: "复习笔记", Body: body})
		return actionResponse(string(b)), nil
	})
	assistantRequest(t, a, `{"action":"configure","agent":"学习","model":"action-test"}`)
	assistantRequest(t, a, `{"action":"chat","text":"帮我记录笔记"}`)
	assertNoActionRecords(t, a)
	s := assistantRequest(t, a, `{"action":"chat","text":`+jsonString("请记一笔："+body)+"}")
	if len(s.Tasks) != 0 || len(s.Docs) != 1 {
		t.Fatalf("只应创建一篇笔记，tasks=%d docs=%d", len(s.Tasks), len(s.Docs))
	}
	doc, err := a.document(s.Docs[0].ID)
	if err != nil || doc.Body != body || doc.Tag != documentTag || !strings.Contains(s.Current[len(s.Current)-1].Text, "已记入") {
		t.Fatalf("笔记正文、标签或回执不正确，doc=%+v err=%v", doc, err)
	}
}

func TestExplicitNoteBodyPreservesInput(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"记一下：第一段\n\n问号？和否定词不要都要保留。", "第一段\n\n问号？和否定词不要都要保留。"},
		{"请帮我记录到笔记:\n  首尾空格、命令 /task 与换行\n", "\n  首尾空格、命令 /task 与换行\n"},
		{"复习方法：今天完成了练习", ""},
		{"记一下：   ", "   "},
		{"帮我记一下今天9:00的课程内容", ""},
	} {
		got, ok := explicitNoteBody(tc.text)
		if got != tc.want || ok != (strings.TrimSpace(tc.want) != "") {
			t.Fatalf("正文提取错误，input=%q got=%q ok=%t want=%q", tc.text, got, ok, tc.want)
		}
	}
	a := testApp(t)
	body := "\n  这个问题为什么失败？\n\n不要省略原文。\n"
	response, _ := json.Marshal(agentAction{Action: "note", Title: "原文笔记", Body: "模型改写后的内容"})
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		return actionResponse(string(response)), nil
	})
	_, handled, err := a.handleAgentAction(context.Background(), "action-test", "请帮我记一下："+body, time.Now())
	if err != nil || !handled {
		t.Fatalf("明确记录请求没有处理，handled=%t err=%v", handled, err)
	}
	var saved string
	if err := a.DB.QueryRow("SELECT body FROM records WHERE kind='note'").Scan(&saved); err != nil || saved != body {
		t.Fatalf("正文应保留原文，saved=%q err=%v", saved, err)
	}
}

func TestNaturalLanguageNotePreservesWhitespaceThroughSession(t *testing.T) {
	for _, source := range []string{"web", "qq", "wechat"} {
		t.Run(source, func(t *testing.T) {
			a := testApp(t)
			body := "\n  保留缩进、段落与末尾空白。\n\n为什么？不要省略。  \n"
			a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				return actionResponse(`{"action":"note","title":"原文笔记","body":"模型改写"}`), nil
			})
			assistantRequest(t, a, `{"action":"configure","agent":"学习","model":"action-test"}`)
			_, err := a.run(context.Background(), input{Action: "chat", Text: "  请帮我记一下：" + body}, source, false)
			if err != nil {
				t.Fatal(err)
			}
			var saved string
			if err := a.DB.QueryRow("SELECT body FROM records WHERE kind='note'").Scan(&saved); err != nil || saved != body {
				t.Fatalf("会话入口应保留原文，saved=%q err=%v", saved, err)
			}
		})
	}
}

func TestAssistantNaturalLanguageProviderFailureDoesNotWrite(t *testing.T) {
	for _, status := range []int{0, http.StatusUnauthorized, http.StatusInternalServerError} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			a := testApp(t)
			a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				if status == 0 {
					return nil, errors.New("mock network failure")
				}
				response := actionResponse(`{"action":"task","title":"不可写入"}`)
				response.StatusCode = status
				return response, nil
			})
			assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"action-test"}`)
			_, err := a.run(context.Background(), input{Action: "chat", Text: "帮我创建待办"}, "web", false)
			if err == nil {
				t.Fatal("模型服务失败应返回错误")
			}
			assertNoActionRecords(t, a)
		})
	}
}

func TestAssistantNaturalLanguageOpenAICompatible(t *testing.T) {
	a := testApp(t)
	if err := a.saveModelService(modelServiceConfig{Provider: "openai", BaseURL: "http://127.0.0.1:12345/v1", Model: "action-compatible", APIKey: "mock-only"}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		calls++
		var req struct {
			Model    string      `json:"model"`
			Messages []modelLine `json:"messages"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "action-compatible" || len(req.Messages) != 2 ||
			r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer mock-only" {
			t.Fatal("未使用配置的 OpenAI 兼容接口或意图请求格式错误")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
			`{"choices":[{"message":{"content":` + jsonString(`{"action":"task","title":"兼容接口待办"}`) + `}}]}`))}, nil
	})
	assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"action-compatible"}`)
	s := assistantRequest(t, a, `{"action":"chat","text":"帮我创建一个待办，阅读文档"}`)
	if calls != 1 || len(s.Tasks) != 1 || s.Tasks[0].Title != "兼容接口待办" {
		t.Fatalf("兼容接口未创建待办，calls=%d tasks=%+v", calls, s.Tasks)
	}
}

func TestQQNaturalLanguageActionDeduplicatesAfterReplyFailure(t *testing.T) {
	a := testApp(t)
	assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"action-test"}`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.qq.running = ctx
	a.qq.session = qqSession{Config: notify.Config{AppID: "123", Target: "c2c", OpenID: "owner"}}
	calls, replies := 0, 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		calls++
		return actionResponse(`{"action":"task","title":"QQ 自然语言待办"}`), nil
	})
	a.qqReply = func(_ context.Context, _ notify.Config, id, text string) error {
		replies++
		if id != "natural-language-qq" || !strings.Contains(text, "已添加待办") {
			t.Fatal("QQ 应回复保存结果")
		}
		return errors.New("mock reply failure")
	}
	msg := notify.QQMessage{ID: "natural-language-qq", Target: "c2c", OpenID: "owner", Text: "帮我添加待办，复习英语"}
	for range 2 {
		if err := a.consumeQQ(ctx, msg); err != nil {
			t.Fatal(err)
		}
	}
	tasks, err := a.tasks()
	if err != nil || len(tasks) != 1 || tasks[0].Title != "QQ 自然语言待办" || calls != 1 || replies != 1 || a.qq.problem == "" {
		t.Fatalf("QQ 重投或回复失败不应丢失或重复记录，tasks=%+v calls=%d replies=%d err=%v", tasks, calls, replies, err)
	}
	s, err := a.readState()
	if err != nil || len(s.Current) != 2 || s.Current[1].Source != "qq" {
		t.Fatalf("QQ 会话未保存，state=%+v err=%v", s, err)
	}
}

func jsonString(text string) string {
	b, _ := json.Marshal(text)
	return string(b)
}

func TestAssistantNaturalLanguageClarification(t *testing.T) {
	a := testApp(t)
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		response := `{"action":"clarify","date":"","time":"","title":"","body":"","reply":"想记下的内容是什么？"}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"message":{"content":` + jsonString(response) + `}}`))}, nil
	})
	assistantRequest(t, a, `{"action":"configure","agent":"学习","model":"action-test"}`)
	s := assistantRequest(t, a, `{"action":"chat","text":"帮我记到笔记本里"}`)
	if len(s.Docs) != 0 || !strings.Contains(s.Current[len(s.Current)-1].Text, "想记下的内容是什么？") {
		t.Fatal("缺少笔记内容时应询问补充，不应创建空笔记")
	}
}

func TestHandleAgentActionWithoutModelDoesNotCallProvider(t *testing.T) {
	a := testApp(t)
	a.modelTransport = assistantTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("未配置模型不应发出请求")
		return nil, nil
	})
	_, handled, err := a.handleAgentAction(context.Background(), "", "帮我新增待办读书", time.Now())
	if !handled || err == nil {
		t.Fatal("未配置模型时应返回配置错误")
	}
}
