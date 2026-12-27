package reminders

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

func TestHabitWeeklyChannelNeedsFullGoal(t *testing.T) {
	a := testService(t)
	loc, err := tasks.Location(a.DB)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2024, 2, 29, 10, 0, 0, 0, loc)
	day := now.Format(time.DateOnly)
	if _, err := a.DB.Exec("INSERT INTO channels VALUES ('wecom','{}')"); err != nil {
		t.Fatal(err)
	}
	for _, goal := range []int{1, 3} {
		h := testutil.Save(t, a.DB, records.Record{Kind: "habit", Date: day, Time: "10:00", Remind: true, Title: "运动"})
		if err := records.Mark(a.DB, h.ID, day, true); err != nil {
			t.Fatal(err)
		}
		if _, err := a.DB.Exec("UPDATE habit_goals SET kind='weekly',target=? WHERE record_id=?", goal*1000, h.ID); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	send := func(context.Context, string, notify.Config, string) error { calls++; return nil }
	for range 2 {
		if err := a.Dispatch(now, send); err != nil {
			t.Fatal(err)
		}
	}
	notices, err := tasks.HabitNotices(a.DB)
	if err != nil || calls != 0 || len(notices) != 1 {
		t.Fatalf("周目标只应有一条站内提醒，外部 %d，站内 %v，错误 %v", calls, notices, err)
	}
}

func TestEfficiencyWithoutExternalChannel(t *testing.T) {
	a := testService(t)
	loc, err := tasks.Location(a.DB)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2024, 2, 29, 10, 0, 0, 0, loc)
	day := now.Format(time.DateOnly)
	h := testutil.Save(t, a.DB, records.Record{Kind: "habit", Date: day, Title: "午间散步"})
	if _, err := a.DB.Exec(`UPDATE habit_meta SET reminders='[{"time":"10:00"},{"time":"10:05"}]' WHERE record_id=?`, h.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(`INSERT INTO focus_sessions(mode,state,planned,started_at,resumed_at,target_at)
 VALUES('pomodoro','running',60,?1,?1,?2)`, now.Unix()-60, now.Unix()); err != nil {
		t.Fatal(err)
	}
	inbox := func(n int) {
		t.Helper()
		rec := httptest.NewRecorder()
		tasks.ServeHTTP(a.DB, rec, httptest.NewRequest("GET", "/api/tasks/alerts?unread=1", nil))
		var page struct {
			Habits []tasks.HabitNotice `json:"habits"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &page) != nil || len(page.Habits) != n ||
			n > 0 && (page.Habits[0].HabitID != h.ID || page.Habits[0].Time != "10:00") {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	for i := 0; i < 2; i++ {
		if err := a.Dispatch(now, nil); err != nil {
			t.Fatal(err)
		}
		inbox(1)
	}
	var sessions, elapsed int
	if err := a.DB.QueryRow("SELECT count(*),sum(elapsed) FROM focus_sessions").Scan(&sessions, &elapsed); err != nil || sessions != 2 || elapsed != 60 {
		t.Fatal(sessions, elapsed, err)
	}
	if err := records.Mark(a.DB, h.ID, day, true); err != nil {
		t.Fatal(err)
	}
	inbox(0)
	if err := a.Dispatch(now.Add(5*time.Minute), nil); err != nil {
		t.Fatal(err)
	}
	inbox(0)
}
