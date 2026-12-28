package backend

import (
	"encoding/json"
	"fmt"
	"testing"

	"daybook/backend/internal/testutil"
)

type historyScore struct {
	Planned, Done, Rate, Completion int
}

type historyStreak struct {
	Current, Longest, Total int
}

type historyReport struct {
	Instance          string
	Summary           historyScore
	Items, Categories []historyScore
	Previous          struct{ Summary historyScore }
	CompletionDelta   *int
	Streak            historyStreak
	Days              []struct {
		Date, State string
		Completion  int
	}
}

func checkHistoryReports(t *testing.T, get func(string, any), id int64, day, state string, percent int, streak historyStreak, week, month historyScore) string {
	t.Helper()
	const reports = "/api/tasks/habit-report?"
	year := "view=streak&range=year&date=" + day
	for _, q := range []string{year, year + fmt.Sprintf("&id=%d", id)} {
		var r historyReport
		get(reports+q, &r)
		if len(r.Days) != 366 || r.Streak != streak || r.Days[365].Date != day || r.Days[365].State != state || r.Days[365].Completion != percent {
			t.Fatalf("年度热图或连续有误 %s, %+v", q, r.Streak)
		}
	}
	for q, want := range map[string]historyScore{
		"range=custom&from=2024-12-30&to=2025-01-01": week,
		"range=week&date=" + day:                     week,
		"range=month&date=" + day:                    month,
	} {
		var r historyReport
		get(reports+q, &r)
		if r.Summary != want || len(r.Items) != 1 || r.Items[0] != want || len(r.Categories) != 1 || r.Categories[0] != want {
			t.Fatalf("统计 %s 摘要 %+v, 单项 %+v, 分类 %+v, 预期 %+v", q, r.Summary, r.Items, r.Categories, want)
		}
		found := false
		for _, d := range r.Days {
			if d.Date == day {
				found = d.State == state && d.Completion == percent
			}
		}
		if !found {
			t.Fatalf("统计 %s 缺少 %s 日期格，预期 %s %d%%", q, day, state, percent)
		}
	}
	var jan historyReport
	get(reports+"range=month&date=2025-01-01", &jan)
	if jan.Summary != (historyScore{1, 1, 100, 100}) || jan.Previous.Summary != month || jan.CompletionDelta == nil || *jan.CompletionDelta != 100-month.Completion {
		t.Fatalf("一月月报未更新十二月对比 %+v %+v", jan.Summary, jan.Previous)
	}
	return jan.Instance
}

func checkHistoryExport(t *testing.T, get func(string, any), instance, day string, amount int, linked bool) {
	t.Helper()
	type point struct {
		Date   string
		Amount int
	}
	var preview struct {
		Export struct{ Events, Measurements []point }
	}
	get("/api/tasks/habit-export?range=custom&from="+day+"&to="+day+"&events=1&metric=water&instance="+instance, &preview)
	matching, other := preview.Export.Events, preview.Export.Measurements
	if linked {
		matching, other = other, matching
	}
	want := point{day, amount}
	if len(other) != 0 || amount == 0 && len(matching) != 0 || amount > 0 && (len(matching) != 1 || matching[0] != want) {
		t.Fatalf("导出原件数量或数值不符 %+v", preview)
	}
	if !linked {
		return
	}
	for _, view := range []string{"summary", "trends"} {
		var trend struct {
			Summary struct {
				Count  int
				Latest *int
				Points []point
			}
		}
		get(health+"?view="+view+"&metric=water&from="+day+"&to="+day, &trend)
		s := trend.Summary
		if s.Count != len(matching) || len(s.Points) != s.Count || amount == 0 && s.Latest != nil ||
			amount > 0 && (s.Latest == nil || *s.Latest != amount || s.Points[0] != want) {
			t.Fatal("饮水趋势与导出不一致", view, s, matching)
		}
	}
}

// 三个计划日横跨年界，归同一周、不同月份。以同一套期望值核对两种原件的所有读取入口。
func TestHabitHistoryRecomputeHTTP(t *testing.T) {
	t.Run("手动事件", func(t *testing.T) { checkHabitHistory(t, false) })
	t.Run("关联测量", func(t *testing.T) { checkHabitHistory(t, true) })
}

func checkHabitHistory(t *testing.T, linked bool) {
	app := testApp(t)
	mux := app.routes()
	write := linkedRequest(t, app)
	get := func(path string, out any) {
		t.Helper()
		resp := testutil.Request(t, mux, path, "", 200)
		if err := json.Unmarshal(resp.Body.Bytes(), out); err != nil {
			t.Fatal(path, err)
		}
	}
	const (
		awards = "/api/tasks/awards"
		day    = "2024-12-31"
	)
	id := write(habits, "new", `"action":"create","habit":{"name":"喝水","category":"健康","startDate":"2024-12-30","endDate":"2025-01-01","goal":{"kind":"daily","recordType":"quantity","target":500,"unit":"mL"}}`, 200).ID
	if linked {
		write(habits, "link", fmt.Sprintf(`"action":"link","id":%d,"version":1,"metric":"water","mode":"sum","validFrom":"2024-12-30"`, id), 200)
	}
	var original int64
	change := func(key, date, action string, amount, version int) {
		t.Helper()
		path := habits
		var fields string
		if linked {
			path = health
			switch action {
			case "check":
				fields = fmt.Sprintf(`"action":"create","metric":"water","date":%q,"time":"10:30"`, date)
			case "editEvent":
				fields = fmt.Sprintf(`"action":"update","id":%d,"version":%d`, original, version)
			default:
				fields = fmt.Sprintf(`"action":%q,"id":%d,"version":%d`, action, original, version)
			}
		} else {
			v := write(fmt.Sprintf("%s?view=day&id=%d&date=%s", habits, id, date), "", "", 200)
			if len(v.Items) != 1 || v.Items[0].ID != id {
				t.Fatal("读取打卡版本失败", v)
			}
			fields = fmt.Sprintf(`"action":%q,"id":%d,"date":%q,"version":%d`, action, id, date, v.Items[0].Version)
			if action != "check" {
				fields += fmt.Sprintf(`,"eventId":%d`, original)
			}
		}
		if amount > 0 {
			fields += fmt.Sprintf(`,"amount":%d`, amount)
		}
		saved := write(path, key, fields, 200)
		if replay := write(path, key, fields, 200); saved.ID == 0 || saved.ID != replay.ID || linked && !replay.Replayed {
			t.Fatal("重放回执不一致", key, saved, replay)
		}
		if linked && date == day && action == "check" {
			original = saved.ID
		}
	}
	ids := map[string]int64{}
	checkAwards := func(complete bool, unread int) string {
		t.Helper()
		var inbox struct {
			Today  string
			Unread int
			Awards []struct {
				Code, Date string
				ID         int64
				Read       bool
			}
		}
		get(awards, &inbox)
		var badge struct{ Unread int }
		get(awards+"?compact=1", &badge)
		dates := map[string]string{"first": "2024-12-30", "full_day": "2024-12-30"}
		if complete {
			dates["streak_2"], dates["streak_3"] = day, "2025-01-01"
		}
		if inbox.Unread != unread || badge.Unread != unread || len(inbox.Awards) != len(dates) {
			t.Fatalf("提醒或勋章数量不符 %+v, 角标 %d", inbox, badge.Unread)
		}
		for _, a := range inbox.Awards {
			// 已读请求重放只覆盖之前看到的勋章，重新达成的同一枚勋章保留已读。
			if a.ID <= 0 || a.Date != dates[a.Code] || a.Read != (ids[a.Code] != 0) || ids[a.Code] != 0 && ids[a.Code] != a.ID {
				t.Fatalf("勋章重复、日期或已读状态不符 %+v", a)
			}
			ids[a.Code] = a.ID
			delete(dates, a.Code)
		}
		return inbox.Today
	}
	check := func(amount int, state string, streak historyStreak, week, month historyScore) {
		t.Helper()
		var home struct {
			Home struct {
				Cards map[int64]struct {
					LastEventID int64
					Streak      int
					Days        []struct {
						Date, State        string
						Amount, Completion float64
					}
				}
			}
		}
		get(habits+"?view=home&date="+day, &home)
		card := home.Home.Cards[id]
		if len(card.Days) != 168 || card.Streak != streak.Current {
			t.Fatal("首页连续", card.Streak, len(card.Days))
		}
		cell := card.Days[162] // 最近一周的周二
		if cell.Date != day || cell.Amount != float64(amount) || cell.State != state || cell.Completion != float64(amount)/500 {
			t.Fatal("首页热图", cell)
		}
		if linked && card.LastEventID != 0 {
			t.Fatal("关联测量出现多余手动事件", card.LastEventID)
		}
		if !linked && amount > 0 {
			original = card.LastEventID
		}
		instance := checkHistoryReports(t, get, id, day, state, amount*100/500, streak, week, month)
		checkHistoryExport(t, get, instance, day, amount, linked)
	}
	change("first", "2024-12-30", "check", 500, 0)
	change("last", "2025-01-01", "check", 500, 0)
	today := checkAwards(false, 2)
	read := fmt.Sprintf(`"action":"readAll","date":%q`, today)
	write(awards, "read-before", read, 200)
	change("middle", day, "check", 500, 0)
	write(awards, "read-before", read, 200)
	checkAwards(true, 2)
	write(awards, "read-after", read, 200)
	complete := func() {
		t.Helper()
		check(500, "done", historyStreak{3, 3, 3}, historyScore{3, 3, 100, 100}, historyScore{2, 2, 100, 100})
		checkAwards(true, 0)
	}
	complete()
	change("edit", day, "editEvent", 250, 1)
	check(250, "partial", historyStreak{1, 1, 2}, historyScore{3, 2, 67, 83}, historyScore{2, 1, 50, 75})
	checkAwards(false, 0)
	change("repair", day, "editEvent", 500, 2)
	complete()
	if linked {
		change("remove", day, "delete", 0, 3)
	} else {
		change("remove", day, "revokeEvent", 0, 0)
	}
	check(0, "unrecorded", historyStreak{1, 1, 2}, historyScore{3, 2, 67, 67}, historyScore{2, 1, 50, 50})
	checkAwards(false, 0)
	if linked {
		change("recover", day, "restore", 0, 4)
	} else {
		change("backfill", day, "check", 500, 0)
	}
	complete()
}
