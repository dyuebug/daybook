package assistant

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/records"
	"daybook/backend/internal/testutil"
)

func TestAssistantTaskCommands(t *testing.T) {
	a := testApp(t)
	now := time.Date(2026, 12, 31, 8, 0, 1, 0, time.Local)
	for _, command := range []string{
		"/task 复习", "/task 今天 09:00 上课", "明天上午9点提醒我开会",
		"明天下午三点半提醒我写作", "/task 2027-01-02 20:30 阅读",
	} {
		if _, ok, err := a.executeCommand(command, now); !ok || err != nil {
			t.Fatalf("%q 创建失败 %v", command, err)
		}
	}
	for _, command := range []string{
		"/task", "/task 2026-12-30 15:00 昨天", "/task 2027-02-29 无效日期", "/task 08:00 早会",
		"/task 25:00 无效时间", "今天7点提醒我上课", "明天下午13点提醒我阅读", "/done 0", "/done foo",
	} {
		if _, ok, err := a.executeCommand(command, now); !ok || err == nil {
			t.Fatalf("应拒绝 %q", command)
		}
	}
	for _, text := range []string{"我该怎么用提醒功能", "你能明天上午9点提醒我开会吗？", "明天上午9点提醒我开会？", "/doneX 2", "上午9点的课都有哪些"} {
		if _, ok, _ := a.executeCommand(text, now); ok {
			t.Fatalf("普通提问不应该执行指令 %q", text)
		}
	}
	items, err := a.tasks()
	if err != nil || len(items) != 5 || items[1].Remind || items[2].Date != "2027-01-01" ||
		!items[2].Remind || items[2].Time != "09:00" || items[3].Time != "15:30" {
		t.Fatalf("待办排序或提醒不正确 %#v %v", items, err)
	}
	if text, _, err := a.executeCommand("/today", now); err != nil || !strings.Contains(text, "09:00 上课") ||
		!strings.Contains(text, "复习") || strings.Contains(text, "开会") {
		t.Fatalf("今日待办错误 %q %v", text, err)
	}
	if _, _, err := a.executeCommand(fmt.Sprintf("/done #%d", items[0].ID), now); err != nil {
		t.Fatal(err)
	}
	if text, _, err := a.executeCommand("今日待办", now); err != nil || strings.Contains(text, "上课") {
		t.Fatalf("已完成待办仍在列表 %q %v", text, err)
	}
	med := testutil.Save(t, a.DB, records.Record{Kind: "med", Date: "2026-12-31", Title: "用药"})
	if _, _, err := a.executeCommand(fmt.Sprintf("/done %d", med.ID), now); err == nil {
		t.Fatal("不能完成用药记录")
	}
}

func TestAssistantReminderHours(t *testing.T) {
	for input, hour := range map[string]int{"零": 0, "两": 2, "三": 3, "十": 10, "十二": 12, "二十": 20, "二十三": 23, "09": 9} {
		if got := parseHour(input); got != hour {
			t.Fatalf("%s 点解析成了 %d 点", input, got)
		}
	}
}

func TestAssistantReminderNoonAndMidnight(t *testing.T) {
	a := testApp(t)
	now := time.Date(2026, 12, 31, 8, 0, 0, 0, time.Local)
	for input, want := range map[string]string{
		"今天中午十一点半提醒我做饭": "2026-12-31 11:30",
		"上午十二点提醒我下课":    "2026-12-31 12:00",
		"中午一点提醒我午休":     "2026-12-31 13:00",
		"晚上十二点提醒我跨年":    "2027-01-01 00:00",
		"明天晚上十二点半提醒我休息": "2027-01-02 00:30",
	} {
		got, ok, err := a.executeCommand(input, now)
		if err != nil || !ok || !strings.HasSuffix(got, want) {
			t.Fatalf("%s 应安排在 %s，得到 %q %v", input, want, got, err)
		}
	}
}

func TestAssistantTaskLimits(t *testing.T) {
	a := testApp(t)
	now := time.Now()
	day := now.Format(time.DateOnly)
	testutil.Save(t, a.DB, records.Record{Kind: "task", Date: day, Title: "已完成", Done: true})
	for i := 1; i <= 51; i++ {
		testutil.Save(t, a.DB, records.Record{Kind: "task", Date: day, Title: fmt.Sprintf("练习%02d", i)})
	}
	items, err := a.tasks()
	if err != nil || len(items) != 50 || items[0].Title != "练习01" || items[49].Title != "练习50" {
		t.Fatalf("待办条数或顺序异常 %d %v", len(items), err)
	}
	text, _, err := a.executeCommand("/today", now)
	if err != nil || strings.Count(text, "练习") != 12 || !strings.Contains(text, "还有更多") {
		t.Fatalf("聊天摘要异常 %q %v", text, err)
	}
}

func TestAssistantDocumentCommands(t *testing.T) {
	a := testApp(t)
	now := time.Now()
	other := testutil.Save(t, a.DB, records.Record{Kind: "note", Title: "私人日记", Date: now.Format(time.DateOnly), Body: "单词"})
	if _, err := a.document(other.ID); err == nil {
		t.Fatal("普通笔记不属于助手文档")
	}
	for _, body := range []string{"", "  ", "\x00", "\xff", strings.Repeat("文", 20001)} {
		if _, err := a.importDocument("资料", body); err == nil {
			t.Fatal("应拒绝空白、二进制或超长文档")
		}
	}
	body := strings.Repeat("例", 501) + "单词" + strings.Repeat("译", 210)
	for _, command := range []string{"/note 词汇表\r\n" + body, "https://example.invalid/资料?item=1"} {
		if _, ok, err := a.executeCommand(command, now); !ok || err != nil {
			t.Fatalf("导入失败 %v", err)
		}
	}
	docs, err := a.searchDocuments("", 50, 200)
	if err != nil || len(docs) != 2 || docs[1].Title != "词汇表" || utf8.RuneCountInString(docs[1].Body) != 200 {
		t.Fatalf("文档摘要不正确 %#v %v", docs, err)
	}
	full, err := a.document(docs[1].ID)
	if err != nil || full.Body != body {
		t.Fatalf("文档正文错误 %v", err)
	}
	if reply, _, err := a.executeCommand("/docs 单词", now); err != nil || !strings.Contains(reply, "单词") ||
		strings.Contains(reply, "私人日记") || strings.Contains(reply, "example.invalid") {
		t.Fatalf("检索片段与文档范围异常 %q %v", reply, err)
	}
	if _, ok, _ := a.executeCommand("https://example.invalid/ 讲解一下", now); ok {
		t.Fatal("带提问的链接不自动收藏")
	}
}
