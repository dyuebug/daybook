package tasks

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTaskAILocalExamples(t *testing.T) {
	now := time.Date(2026, 12, 27, 23, 15, 0, 0, time.FixedZone("CST", 8*3600))
	out := aiLocal("明天下午3点和客户开会，提前半小时提醒我。\r\n每周一上午9点整理工作周报。；下周五之前完成个人网站开发，优先级高。\n今天晚上跑步30分钟。\n帮我把本周需要做的事情整理成待办清单。", now, nil, nil)
	if len(out) != 5 {
		t.Fatalf("count %d", len(out))
	}
	if a := out[0]; a.Title != "和客户开会" || a.DueDate != "2026-12-28" || a.DueTime != "15:00" || a.Reminder == nil || *a.Reminder != 30 || a.EstimateMinutes != 0 {
		t.Errorf("meeting %+v", a)
	}
	if a := out[1]; a.Title != "整理工作周报" || a.Repeat != "weekly" || a.DueDate != "2026-12-28" || a.DueTime != "09:00" {
		t.Errorf("weekly %+v", a)
	}
	if a := out[2]; a.Title != "完成个人网站开发" || a.DueDate != "2027-01-01" || !a.AllDay || a.Priority != 3 {
		t.Errorf("due %+v", a)
	}
	if a := out[3]; a.DueDate != "2026-12-27" || a.EstimateMinutes != 30 || a.DueTime != "" || a.Warning == "" {
		t.Errorf("ambiguous %+v", a)
	}
	if a := out[4]; a.DueDate != "" || a.Warning == "" {
		t.Errorf("no date %+v", a)
	}
}

func TestTaskAILocalTimeIntent(t *testing.T) {
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	if a := aiLocal("明天 09:00 开始 整理", now, nil, nil)[0]; a.StartDate != "2026-12-31" || a.StartTime != "09:00" || a.DueDate != "" || a.Title != "整理" {
		t.Errorf("start %+v", a)
	}
	if a := aiLocal("大后天 10:00 开会", now, nil, nil)[0]; a.DueDate != "2027-01-02" || a.DueTime != "10:00" || a.Title != "开会" {
		t.Errorf("date %+v", a)
	}
	for _, input := range []string{
		"每周一、三、五跑步", "每周一到五读书", "上周二整理资料", "下下周二开会",
		"明天下午三点十五分开会", "明天下午3点30分钟开会", "明天下午3点一刻开会",
		"明天下午3点开会，提前10分钟提醒，提前30分钟提醒", "明天运动1小时30分钟",
		"30分钟后提醒我开会", "明天下午三点左右接人", "大约明天 09:00 出发",
	} {
		a := aiLocal(input, now, nil, nil)[0]
		if a.Warning == "" || a.Title != input || a.Repeat != "" || a.Schedule != (Schedule{}) || a.Reminder != nil || a.EstimateMinutes != 0 {
			t.Errorf("%s => %+v", input, a)
		}
	}
}

func TestTaskAILocalLabelsAndTime(t *testing.T) {
	now := time.Date(2024, 2, 28, 7, 0, 0, 0, time.UTC)
	archived := int64(1)
	lists := []TaskList{{ID: 2, Name: "家庭"}, {ID: 3, Name: "旧", ArchivedAt: &archived}, {ID: 4, Name: "重复"}, {ID: 5, Name: "重复"}}
	tags := []Tag{{ID: 7, Name: "事项"}}
	out := aiLocal("明天下午三点半到四点 买花 @家庭 #事项 #事项 备注：下周五不要重复 #不解析\n2024-2-29 09:00-10:15 阅读；每个工作日上午八点提醒我出门", now, lists, tags)
	if len(out) != 3 {
		t.Fatalf("count %d", len(out))
	}
	if a := out[0]; a.StartDate != "2024-02-29" || a.StartTime != "15:30" || a.DueTime != "16:00" || a.ListID != 2 || !slices.Equal(a.TagIDs, []int64{7}) || a.Body != "下周五不要重复 #不解析" || a.Title != "买花" {
		t.Errorf("labels %+v", a)
	}
	if a := out[1]; a.StartDate != "2024-02-29" || a.StartTime != "09:00" || a.DueTime != "10:15" || a.Title != "阅读" {
		t.Errorf("range %+v", a)
	}
	if a := out[2]; a.Repeat != "weekdays" || a.DueTime != "08:00" || a.Reminder == nil || *a.Reminder != 0 {
		t.Errorf("repeat %+v", a)
	}
	for _, input := range []string{"散步 @旧", "散步 #新标签", "散步 @重复"} {
		a := aiLocal(input, now, lists, tags)[0]
		if a.ListID != InboxID || len(a.TagIDs) != 0 || a.Warning == "" || a.Title != input {
			t.Errorf("unknown %+v", a)
		}
	}
}

func TestTaskAILocalAmbiguousDates(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 7, 23, 0, 0, 0, loc)
	for _, input := range []string{"09:30 开会", "明天02:30 外出", "明天25:61 提醒我起床", "明天3点采访", "2025年2月29日演讲", "明天或后天开会", "今天 16:00-14:00 看书", "提前5分钟提醒我买菜", "明天晚上提醒我开会"} {
		a := aiLocal(input, now, nil, nil)[0]
		if a.Warning == "" || a.DueTime != "" || a.Reminder != nil || a.Schedule.Normalize(loc) != nil {
			t.Errorf("%s => %+v", input, a)
		}
	}
	if a := aiLocal("明天下午3点开始整理", now, nil, nil)[0]; a.StartDate != "2026-03-08" || a.StartTime != "15:00" || a.DueDate != "" || a.Title != "整理" {
		t.Errorf("start %+v", a)
	}
	if a := aiLocal("明天看书，提前一天提醒", now, nil, nil)[0]; a.Reminder == nil || *a.Reminder != 1440 || a.Warning == "" {
		t.Errorf("day reminder %+v", a)
	}
	long := strings.Repeat("测", 121)
	if a := aiLocal(long, now, nil, nil)[0]; !validText(a.Title, 120) || a.Body != long || a.Warning == "" {
		t.Errorf("long %+v", a)
	}
}
