package tasks

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTaskAIReview(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "Asia/Shanghai"))
	now := time.Date(2024, 12, 31, 16, 5, 0, 0, time.UTC)
	review := func(period string, expected ...string) {
		t.Helper()
		facts, err := transaction(db, func(tx *sql.Tx) (reviewText, error) {
			return aiReview(tx, now, period)
		})
		text := facts.local
		if strings.Contains(facts.external, "习惯") || strings.Contains(facts.external, "私密") || !strings.Contains(facts.external, "专注") {
			t.Fatal("模型复盘必须只含任务及专注数据")
		}
		alertCheck(t, err)
		if strings.Contains(text, "私密") {
			t.Fatal("复盘包含个人明细")
		}
		for _, fragment := range expected {
			if !strings.Contains(text, fragment) {
				t.Fatalf("未找到 %q\n%s", fragment, text)
			}
		}
	}
	review("today", "2025-01-01 至 2025-01-01", "本期任务活动数据不足", "无有效专注记录", "没有可统计的习惯目标")
	if _, err := aiReview(nil, now, "seven"); !errors.Is(err, ErrInvalid) {
		t.Fatal("不应接受未经允许的周期")
	}

	start := now.Add(-6 * time.Minute)
	task, err := Create(db, Task{Title: "私密任务", Body: "私密内容", Priority: 3})
	alertCheck(t, err)
	f := focusRead(t, db, start, "")
	f = focusWrite(t, db, start, f, focusCommand{Action: "start", Mode: "countup", TaskID: task.ID})
	focusWrite(t, db, now, f, focusCommand{Action: "finish", Note: "私密备注"})
	loc, err := Location(db)
	alertCheck(t, err)
	h := newHabit(t, db, now.In(loc), habitDef{Icon: "book", Name: "私密习惯", StartDate: "2025-01-01", Goal: habitGoal{Kind: "daily", Target: 1}})
	h = habitHit(t, db, now.In(loc), h, "2025-01-01", 1)
	_, err = db.Exec("UPDATE task_meta SET created_at=?,completed_at=?,status='done',archived_at=? WHERE record_id=?", start.Unix(), now.Unix(), now.Unix(), task.ID)
	alertCheck(t, err)
	_, err = Create(db, Task{Title: "私密积压", Priority: 3, Schedule: Schedule{DueDate: "2024-12-02", AllDay: true}})
	alertCheck(t, err)
	_, err = Create(db, Task{Title: "私密临界", Schedule: Schedule{DueDate: "2024-12-03", AllDay: true}})
	alertCheck(t, err)
	unknown, err := Create(db, Task{Title: "私密旧任务"})
	alertCheck(t, err)
	_, err = db.Exec("UPDATE task_meta SET created_at=NULL,completed_at=NULL,status='done' WHERE record_id=?", unknown.ID)
	alertCheck(t, err)
	_, err = db.Exec("UPDATE task_meta SET created_at=? WHERE status='todo'", start.Unix())
	alertCheck(t, err)
	changes := func() int {
		var n int
		alertCheck(t, db.QueryRow("SELECT total_changes()").Scan(&n))
		return n
	}
	before := changes()
	review("today", "新增 0 项，完成 1 项，其中高优先级完成 1 项", "创建时间不明", "完成时间不明", "当前未完成 2 项，其中高优先级 1 项", "当前逾期 2 项，其中截止日期距今至少 30 天的有 1 项", "共 5 分 0 秒", "目标达成 1/1")
	review("yesterday", "2024-12-31 至 2024-12-31", "新增 3 项，完成 0 项", "共 1 分 0 秒")
	review("week", "2024-12-30 至 2025-01-01", "新增 3 项，完成 1 项", "共 6 分 0 秒")
	review("month", "2025-01-01 至 2025-01-01", "新增 0 项，完成 1 项")
	if changes() != before {
		t.Fatal("复盘产生了数据库写入")
	}
	habitCall(t, db, now.In(loc), habitRequest{Action: "archive", ID: h.ID, Version: h.Version, RequestID: "review-archive"}, nil)
	review("today", "今日没有可统计的习惯目标")
	review("month", "本期习惯目标达成 1/1")
}

func TestTaskAIReviewWeeklyHabitAcrossYear(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "UTC"))
	now := habitDate("2025-01-01")
	h := newHabit(t, db, now, habitDef{Icon: "run", Name: "私密运动", StartDate: "2024-12-30", Goal: habitGoal{Kind: "weekly", Target: 3}})
	h = habitHit(t, db, now, h, "2024-12-31", 2)
	check := func(period, want string) {
		t.Helper()
		facts, err := transaction(db, func(tx *sql.Tx) (reviewText, error) {
			return aiReview(tx, now, period)
		})
		text := facts.local
		if strings.Contains(facts.external, "习惯") || strings.Contains(facts.external, "私密") || !strings.Contains(facts.external, "专注") {
			t.Fatal("模型复盘必须只含任务及专注数据")
		}
		alertCheck(t, err)
		if !strings.Contains(text, want) || strings.Contains(text, "私密") {
			t.Fatalf("%s 期望 %q，得到 %s", period, want, text)
		}
	}
	check("today", "今日活跃习惯目标达成 0/1")
	habitHit(t, db, now, h, "2025-01-01", 1)
	check("today", "今日活跃习惯目标达成 1/1")
	check("week", "本期习惯目标达成 1/1")
	check("month", "没有可统计的习惯目标")
}
