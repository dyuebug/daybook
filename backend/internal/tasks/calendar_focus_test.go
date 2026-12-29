package tasks

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestCalendarFocusMatchesInsights(t *testing.T) {
	db := openAlertDB(t, filepath.Join(t.TempDir(), "focus.db"))
	loc, err := time.LoadLocation("America/New_York")
	alertCheck(t, err)
	// 回拨日的两个 01:30 分别对应不同的真实时刻。
	start := time.Date(2024, 11, 3, 5, 30, 0, 0, time.UTC).In(loc)
	day := habitISO(start)
	at := func(n int) time.Time { return start.Add(time.Duration(n) * time.Minute) }
	f := focusRead(t, db, start, "")
	write := func(n int, c focusCommand) { t.Helper(); f = focusWrite(t, db, at(n), f, c) }
	verify := func(n int, seconds int64, count int) {
		t.Helper()
		report := checkInsightFocus(t, db, at(n), day, day)
		tx, err := db.Begin()
		alertCheck(t, err)
		defer tx.Rollback()
		rows, err := CalendarFocusSpans(context.Background(), tx, start.Unix(), at(240).Unix(), at(n).Unix(), false)
		alertCheck(t, err)
		var total int64
		for _, r := range rows {
			total += r.End - r.Start
		}
		if total != seconds || total != report.Seconds || len(rows) != count {
			t.Fatalf("calendar %+v, insights %d, want %d s / %d parts", rows, report.Seconds, seconds, count)
		}
	}
	write(0, focusCommand{Action: "start", Mode: "countup"})
	verify(5, 300, 1)
	write(10, focusCommand{Action: "pause"})
	verify(25, 600, 1)
	write(30, focusCommand{Action: "resume"})
	verify(60, 2400, 2)
	write(60, focusCommand{Action: "finish"})
	verify(60, 2400, 2)
	write(61, focusCommand{Action: "start", Mode: "countup"})
	write(64, focusCommand{Action: "discard"})
	write(65, focusCommand{Action: "start", Mode: "short"})
	write(66, focusCommand{Action: "skip"})
	verify(67, 2400, 2)
	write(68, focusCommand{Action: "start", Mode: "pomodoro", Minutes: 1})
	verify(100, 2460, 3)
	// 只读投影不能推进已到期的番茄，也不能创建下一轮休息。
	var version int64
	alertCheck(t, db.QueryRow("SELECT version FROM focus_settings WHERE id=1").Scan(&version))
	if version != f.Version {
		t.Fatalf("focus version changed %d -> %d", f.Version, version)
	}
}
