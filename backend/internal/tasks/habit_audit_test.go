package tasks

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestHabitAuditHomeMidnightGap(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	alertCheck(t, SetTimezone(db, "America/Sao_Paulo"))
	loc, err := Location(db)
	alertCheck(t, err)
	// 2018 年 11 月 3 日的 23:59:59 之后直接到 11 月 4 日 01:00。
	now := time.Date(2018, 11, 3, 23, 30, 0, 0, loc)
	got := habitHomeGet(t, db, now, "")
	if got.Today != "2018-11-03" || got.Home.DayEnd != now.Add(30*time.Minute).Unix() {
		t.Fatalf("首页提前跨日，当前 %s，截止 %s", now, time.Unix(got.Home.DayEnd, 0).In(loc))
	}
}

func TestHabitAuditWeeklyZeroAndReplay(t *testing.T) {
	db := openAlertDB(t, filepath.Join(t.TempDir(), "weekly.db"))
	alertCheck(t, SetTimezone(db, "UTC"))
	now := habitDate("2025-01-06")
	h := newHabit(t, db, now, habitDef{Name: "周运动", StartDate: "2024-12-30", Goal: habitGoal{Kind: "weekly", RecordType: "boolean", Target: 1}})
	const date = "2024-12-31"
	const week = "view=streak&range=week&date=" + date
	zero := habitRequest{Action: "confirm", ID: h.ID, Version: h.Version, Date: date, RequestID: "week-explicit-zero"}
	first := habitCall(t, db, now, zero, nil)
	check := func(state string, recorded, unrecorded int) {
		t.Helper()
		report := checkHabitReport(t, db, now, "2024-12-30", "2025-01-05")
		if report.Settled.Planned != 1 || report.Settled.Unrecorded != unrecorded {
			t.Fatal(report.Settled)
		}
		full := testHabitReport(t, db, now, week)
		if sun := full.Days[6]; sun.State != state || sun.Recorded != recorded || sun.Done != 0 {
			t.Errorf("周日结算应为 %s，已记录 %d，实际 %+v", state, recorded, sun)
		}
		single := testHabitReport(t, db, now, fmt.Sprintf("%s&id=%d", week, h.ID))
		if single.Days[6].Recorded != 0 || single.Days[1].Recorded != recorded {
			t.Fatal("单项日格只显示当天记录", single.Days)
		}
	}
	check("failed", 1, 0)
	revoke := habitRequest{Action: "revokeEvent", ID: h.ID, Version: first.Items[0].Version, Date: date, EventID: first.Events[0].ID, RequestID: "week-revoke"}
	after := habitCall(t, db, now, revoke, nil)
	for _, req := range []habitRequest{zero, revoke} {
		if got := habitCall(t, db, now, req, nil); len(got.Events) != 0 || got.Items[0].Version != after.Items[0].Version {
			t.Fatal("撤销后重放改变了记录", got)
		}
	}
	check("unrecorded", 0, 1)
}

func TestHabitAuditDeleteReplayAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "replay.db")
	db := openAlertDB(t, path)
	alertCheck(t, SetTimezone(db, "UTC"))
	const date = "2025-12-31"
	now := habitDate("2026-01-01")
	create := habitRequest{Action: "create", RequestID: "audit-create", Habit: &habitDef{
		Name: "读书", StartDate: date, Goal: habitGoal{Kind: "daily", RecordType: "boolean", Target: 1},
	}}
	h := habitCall(t, db, now, create, nil).Items[0]
	hit := habitRequest{Action: "check", ID: h.ID, Version: h.Version, Date: date, RequestID: "audit-hit"}
	h = habitCall(t, db, now, hit, nil).Items[0]
	awards := func() awardResult { return awardFixture(t, db, now, awardRead{}, nil) }
	first := mustAward(t, awards(), "first")
	remove := habitRequest{Action: "delete", ID: h.ID, Version: h.Version, RequestID: "audit-delete"}
	habitCall(t, db, now, remove, nil)
	alertCheck(t, db.Close())
	db = openAlertDB(t, path)
	alertCheck(t, InitHabitAwards(db))
	for _, r := range []habitRequest{create, hit, remove} {
		if got := habitCall(t, db, now, r, nil); len(got.Items) != 0 || len(got.Events) != 0 {
			t.Fatal("已删除习惯被旧请求恢复", r.Action, got)
		}
	}
	if got := awards(); len(got.Awards) != 0 || got.Unread != 0 {
		t.Fatal(got)
	}
	if got := testHabitReport(t, db, now, "range=lastYear"); got.Summary.Planned != 0 {
		t.Fatal(got.Summary)
	}
	restore := habitRequest{Action: "undelete", ID: h.ID, Version: h.Version + 1, RequestID: "audit-restore"}
	for _, r := range []habitRequest{restore, remove, restore, hit} {
		got := habitCall(t, db, now, r, nil)
		if len(got.Items) != 1 || got.Items[0].Version != restore.Version+1 || len(got.History) != 1 || !got.History[0].Done {
			t.Fatal("恢复后重放破坏历史", r.Action, got)
		}
	}
	if a := mustAward(t, awards(), "first"); a.ID != first.ID || !a.Read || a.Date != date {
		t.Fatal(a)
	}
	for _, table := range []string{"habit_events", "habit_entries"} {
		var n int
		alertCheck(t, db.QueryRow("SELECT count(*) FROM "+table+" WHERE record_id=?", h.ID).Scan(&n))
		if n != 1 {
			t.Fatal(table, n)
		}
	}
}
