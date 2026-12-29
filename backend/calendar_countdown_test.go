package backend

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestCalendarCountdownProjection(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	save := func(body string) string {
		t.Helper()
		resp := testutil.Request(t, local.handler, "/api/countdowns/save", body, 200)
		var event struct{ ID int64 }
		if err := json.Unmarshal(resp.Body.Bytes(), &event); err != nil || event.ID <= 0 {
			t.Fatal(resp.Body.String(), err)
		}
		return fmt.Sprint(event.ID)
	}
	monthly := save(`{"title":"月底","date":"2024-01-31","repeatType":"monthly","body":"私密正文","remind":true,"time":"08:00","reminderDays":2}`)
	lunar := save(`{"title":"春节","date":"2024-02-10","repeatType":"lunar","remind":true,"time":"09:00","reminderDays":7}`)
	annual := save(`{"title":"纪念日","date":"2024-02-29","repeatType":"yearly",
		"milestones":{"enabled":true,"days":[360,365],"annual":true,"mode":"elapsed"}}`)

	const query = "range?from=2025-01-20&until=2025-03-01&zone=Pacific%2FHonolulu&sources=count"
	const density = "density?year=2025&sources=count&zone=Asia%2FShanghai"
	testutil.Request(t, paired.handler, "/api/calendar/"+query, "", 401)
	paired.request(query+"&instance=old", nil, 409)
	page := paired.request(query, nil, 200)
	encoded, err := json.Marshal(page)
	if err != nil || strings.Contains(string(encoded), "私密正文") {
		t.Fatal(string(encoded), err)
	}
	items := map[string]calendarJSON{}
	for _, item := range calendarRows(t, page, "items", 4) {
		items[item["key"].(string)] = item
	}
	// 1 月 29 日同时是月末的提前提醒和春节，只投影春节。2 月底有两个不同原件。
	for _, want := range []struct{ id, date, title, repeat string }{
		{lunar, "2025-01-29", "春节", "lunar"},
		{monthly, "2025-01-31", "月底", "monthly"},
		{monthly, "2025-02-28", "月底", "monthly"},
		{annual, "2025-02-28", "纪念日", "yearly"},
	} {
		key := "count:" + want.id + ":" + want.date
		row := items[key]
		if row == nil || row["clock"] != nil || row["start"] != nil || row["end"] != nil {
			t.Fatalf("%s 应是无提醒时刻的全天目标，得到 %v", key, row)
		}
		checkCalendarFields(t, row, calendarJSON{"source": "count", "sourceId": want.id, "occurrenceId": want.date,
			"startDate": want.date, "title": want.title, "allDay": true, "recurring": true, "timeKind": "target"})
		checkCalendarFields(t, row["navigation"].(calendarJSON), calendarJSON{"kind": "count", "id": want.id})
		checkCalendarFields(t, row["countdown"].(calendarJSON), calendarJSON{"repeatType": want.repeat})
		checkCalendarFields(t, row["capabilities"].(calendarJSON), calendarJSON{"view": true, "openSource": true, "move": false, "resize": false, "edit": false})
	}
	anniversary := items["count:"+annual+":2025-02-28"]
	info, ok := anniversary["countdown"].(calendarJSON)
	if !ok || info["milestone"] != "已满 365 天 · 第 1 周年" {
		t.Fatal("周年与天数里程碑未合并到原条目", anniversary)
	}
	wantDays := calendarJSON{"2025-01-29": 1.0, "2025-01-31": 1.0, "2025-02-28": 2.0, "2025-03-31": 1.0,
		"2025-04-30": 1.0, "2025-05-31": 1.0, "2025-06-30": 1.0, "2025-07-31": 1.0, "2025-08-31": 1.0,
		"2025-09-30": 1.0, "2025-10-31": 1.0, "2025-11-30": 1.0, "2025-12-31": 1.0}
	checkDays := func() {
		t.Helper()
		if got := local.request(density, nil, 200)["days"].(calendarJSON); !maps.Equal(got, wantDays) {
			t.Fatalf("年密度应只计原件发生日，得到 %v，期望 %v", got, wantDays)
		}
	}
	checkDays()
	testutil.Request(t, local.handler, "/api/countdowns/milestones", `{"enabled":false}`, 200)
	for _, row := range calendarRows(t, paired.request(query, nil, 200), "items", 4) {
		if info, ok := row["countdown"].(calendarJSON); ok && info["milestone"] != nil && info["milestone"] != "" {
			t.Fatal("关闭里程碑后仍显示提示", row)
		}
	}
	checkDays()

	save(`{"id":` + lunar + `,"title":"春节","date":"2024-02-10","repeatType":"lunar","archived":true}`)
	delete(wantDays, "2025-01-29")
	checkDays()
	testutil.Request(t, local.handler, "/api/countdowns/delete", `{"id":`+annual+`}`, 200)
	wantDays["2025-02-28"] = 1.0
	checkDays()
	for _, row := range calendarRows(t, paired.request(query, nil, 200), "items", 2) {
		checkCalendarFields(t, row, calendarJSON{"sourceId": monthly})
	}
}
