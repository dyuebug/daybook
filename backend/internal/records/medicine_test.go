package records_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/reminders"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

func TestMedicineNoticeLifecycle(t *testing.T) {
	a := newHealthAPI(t)
	loc, err := tasks.Location(a.db)
	if err != nil {
		t.Fatal(err)
	}
	// 避免午夜跨日造成依赖实时时钟的 HTTP 断言偶发失败。
	now := time.Now().In(loc)
	if now.Hour() == 23 || now.Hour() == 0 {
		if err := tasks.SetTimezone(a.db, "UTC"); err != nil {
			t.Fatal(err)
		}
		now = now.UTC()
	}
	date := now.Format(time.DateOnly)
	m := testutil.Save(t, a.db, records.Record{Kind: "med", Title: "私密药名", Tag: "剂量", Body: "不公开", Date: date, Time: "00:00", Remind: true})
	future := testutil.Save(t, a.db, records.Record{Kind: "med", Title: "未到时", Date: date, Time: "23:59", Remind: true})
	a.post(409, "early", fmt.Sprintf(`"action":"read","id":%d,"version":1`, future.ID))
	check := func(version int64) {
		t.Helper()
		for _, path := range []string{"/api/tasks/alerts?unread=1", "/api/tasks/alerts"} {
			w := httptest.NewRecorder()
			tasks.ServeHTTP(a.db, w, httptest.NewRequest("GET", path, nil))
			var out struct {
				Medicines []struct {
					ID, Version, At int64
					Date, Time      string
				}
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || strings.Contains(w.Body.String(), "私密药名") || strings.Contains(w.Body.String(), "剂量") || strings.Contains(w.Body.String(), "不公开") {
				t.Fatalf("用药提醒响应错误或包含私密内容，状态码 %d", w.Code)
			}
			if version == 0 {
				if len(out.Medicines) != 0 {
					t.Fatalf("提醒未取消 %+v", out.Medicines)
				}
				continue
			}
			if len(out.Medicines) != 1 || out.Medicines[0].ID != m.ID || out.Medicines[0].Version != version || out.Medicines[0].At > now.Unix() || out.Medicines[0].Date != date || out.Medicines[0].Time != "00:00" {
				t.Fatalf("提醒错误 %+v", out.Medicines)
			}
		}
	}
	check(1)
	read := fmt.Sprintf(`"action":"read","id":%d,"version":1`, m.ID)
	a.post(200, "read", read)
	if !a.post(200, "read", read).Replayed {
		t.Fatal("已读重试未重放")
	}
	a.post(200, "second-device", read)
	check(0)
	a.number(1, "SELECT count(*) FROM health_details WHERE record_id=? AND version=1 AND notice_read_version=1", m.ID)
	if _, err := a.db.Exec("UPDATE health_details SET measured_at=NULL,timezone='' WHERE record_id=?", m.ID); err != nil {
		t.Fatal(err)
	}
	m.Title = "修改后的计划"
	testutil.Save(t, a.db, m)
	a.post(409, "stale", read)
	a.post(200, "read", read)
	check(2)
	if err := records.Mark(a.db, m.ID, date, true); err != nil {
		t.Fatal(err)
	}
	check(0)
	m.ID = 0
	m = testutil.Save(t, a.db, m)
	check(1)
	a.post(200, "remove", fmt.Sprintf(`"action":"delete","id":%d,"version":1`, m.ID))
	check(0)
}

func TestMedicineDueRepeatedHour(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2024, 11, 3, 6, 30, 0, 0, time.UTC)
	if _, due := tasks.MedicineDue("2024-11-03", "01:30", loc.String(), &at, at.Add(-time.Hour).In(loc)); due {
		t.Fatal("回拨小时提前提醒")
	}
	if stamp, due := tasks.MedicineDue("2024-11-03", "01:30", loc.String(), &at, at.In(loc)); !due || stamp != at.Unix() {
		t.Fatal("未按指定时刻提醒")
	}
	if _, due := tasks.MedicineDue("2024-11-02", "01:30", "", nil, at.In(loc)); due {
		t.Fatal("过期提醒")
	}
	if _, due := tasks.MedicineDue("2024-11-03", "", "", nil, at.In(loc)); due {
		t.Fatal("缺失时间误报")
	}
}

func TestMedicineOldQueueNeverSent(t *testing.T) {
	a := newHealthAPI(t)
	now := time.Date(2024, 3, 1, 13, 0, 0, 0, time.Local)
	m := testutil.Save(t, a.db, records.Record{Kind: "med", Title: "不外发", Date: "2024-03-01", Time: "13:00", Remind: true})
	if _, err := a.db.Exec(`INSERT INTO channels VALUES ('wecom','{}');
 INSERT INTO deliveries(record,date,time,channel,state,attempts) VALUES(?,'2024-03-01','13:00','wecom','queued',1)`, m.ID); err != nil {
		t.Fatal(err)
	}
	s := reminders.Service{DB: a.db}
	for _, delay := range []time.Duration{0, time.Minute, 31 * time.Minute} {
		if err := s.Dispatch(now.Add(delay), func(context.Context, string, notify.Config, string) error {
			t.Fatal("不应向外发送用药提醒")
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	a.number(1, "SELECT count(*) FROM deliveries WHERE record=? AND attempts=1 AND state='cancelled'", m.ID)
}
