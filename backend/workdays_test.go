package backend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

type calendarRules struct {
	Weekdays []int
	RestDays []string
	WorkDays []string
}

type eventCounting struct {
	Mode     string
	Weekdays []int
}

type workdaySnapshot struct {
	WorkCalendar calendarRules
	Events       []struct {
		ID         int64
		Title      string
		Counting   *eventCounting
		Milestones *struct{ Days []int }
	}
}

func readWorkdays(t *testing.T, h http.Handler) workdaySnapshot {
	t.Helper()
	var data workdaySnapshot
	resp := testutil.Request(t, h, "/api/countdowns", "", 200)
	if err := json.Unmarshal(resp.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCountdownWorkCalendar(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	const path = "/api/countdowns/work-calendar"
	want := calendarRules{[]int{1, 2, 3, 4, 5}, []string{}, []string{}}
	if got := readWorkdays(t, h).WorkCalendar; !reflect.DeepEqual(got, want) {
		t.Fatalf("默认周历错误 %+v", got)
	}
	const body = `{"weekdays":[1,3,7],"restDays":["1900-01-01","2024-02-29"],"workDays":["9998-12-31"]}`
	testutil.Request(t, newApp(a.db, false).routes(), path, body, 401)
	testutil.Request(t, h, path, body, 200)
	want = calendarRules{[]int{1, 3, 7}, []string{"1900-01-01", "2024-02-29"}, []string{"9998-12-31"}}
	for _, invalid := range []string{
		`{}`, `{"weekdays":[]}`, `{"weekdays":[0]}`, `{"weekdays":[1,1]}`, `{"weekdays":[8]}`,
		`{"weekdays":[2],"restDays":["2026-02-29"]}`, `{"weekdays":[2],"workDays":["1899-12-31"]}`,
		`{"weekdays":[2],"restDays":["9999-01-01"]}`, `{"weekdays":[2],"workDays":["2026-01-01","2026-01-01"]}`,
		`{"weekdays":[2],"restDays":["2026-01-01"],"workDays":["2026-01-01"]}`, `{"weekdays":[2],"other":true}`,
	} {
		testutil.Request(t, h, path, invalid, 400)
	}
	dates := make([]string, 1001)
	for i := range dates {
		dates[i] = time.Date(2020, 1, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	}
	for _, field := range []string{"restDays", "workDays"} {
		raw, _ := json.Marshal(map[string]any{"weekdays": []int{1}, field: dates})
		testutil.Request(t, h, path, string(raw), 400)
	}
	if got := readWorkdays(t, h).WorkCalendar; !reflect.DeepEqual(got, want) {
		t.Fatalf("非法修改破坏了周历 %+v", got)
	}
	testutil.Request(t, h, path, `{"weekdays":[7]}`, 200)
	if got := readWorkdays(t, h).WorkCalendar; !reflect.DeepEqual(got, calendarRules{[]int{7}, []string{}, []string{}}) {
		t.Fatalf("清空例外后应返回空数组 %+v", got)
	}
}

func TestCountdownCountingOptions(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	const save = "/api/countdowns/save"
	const custom = `{"mode":"custom","weekdays":[2,3,6]}`
	testutil.Request(t, h, save, `{"title":"交付","date":"2026-05-01"}`, 200)
	first := readWorkdays(t, h).Events[0]
	if first.Counting != nil {
		t.Fatal("默认自然日应省略配置")
	}
	change := func(id int64, rules string, code int) {
		t.Helper()
		body := fmt.Sprintf(`{"id":%d,"title":"计划","date":"2026-05-01","counting":%s}`, id, rules)
		testutil.Request(t, h, save, body, code)
	}
	for _, invalid := range []string{
		`{}`, `{"mode":"unknown"}`, `{"mode":"custom"}`, `{"mode":"custom","weekdays":[]}`,
		`{"mode":"workday","weekdays":[2,2]}`, `{"mode":"natural","weekdays":[8]}`, `{"mode":"custom","weekdays":[1.5]}`,
	} {
		change(0, invalid, 400)
	}
	change(first.ID, `{"mode":"custom"}`, 400)
	if got := readWorkdays(t, h).Events; len(got) != 1 || got[0].Title != first.Title {
		t.Fatal("无效计算规则未回滚事件", got)
	}
	change(first.ID, `{"mode":"workday"}`, 200)
	if got := readWorkdays(t, h).Events[0].Counting; got == nil || got.Mode != "workday" {
		t.Fatalf("工作日模式未保存 %+v", got)
	}
	change(first.ID, `{"mode":"natural"}`, 200)
	if readWorkdays(t, h).Events[0].Counting != nil {
		t.Fatal("切回自然日未清除配置")
	}
	change(first.ID, custom, 200)
	testutil.Request(t, h, "/api/save", fmt.Sprintf(`{"id":%d,"kind":"count","title":"旧入口","date":"2026-05-02"}`, first.ID), 200)
	testutil.Request(t, h, save, fmt.Sprintf(`{"id":%d,"title":"兼容","date":"2026-05-03","milestones":{"enabled":true,"days":[100]}}`, first.ID), 200)
	change(0, custom, 200)
	events := readWorkdays(t, h).Events
	if len(events) != 2 || events[0].Milestones == nil || !reflect.DeepEqual(events[0].Milestones.Days, []int{100}) {
		t.Fatal("里程碑和计算模式未同时保留", events)
	}
	for i, path := range []string{"/api/countdowns/delete", "/api/delete"} {
		e := events[i]
		if !reflect.DeepEqual(e.Counting, &eventCounting{"custom", []int{2, 3, 6}}) {
			t.Fatalf("旧客户端编辑或复制丢失规则 %+v", e.Counting)
		}
		testutil.Request(t, h, path, fmt.Sprintf(`{"id":%d}`, e.ID), 200)
		if storage.Pref(a.db, fmt.Sprint("countdown.counting.", e.ID)) != "" {
			t.Fatalf("通过 %s 删除事件后偏好未清理", path)
		}
	}
}

func TestCountdownInvalidWorkdayPrefs(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	testutil.Request(t, h, "/api/countdowns/save", `{"title":"出发","date":"2026-05-01","counting":{"mode":"workday"}}`, 200)
	if _, err := a.db.Exec(`INSERT INTO prefs VALUES('countdown.workCalendar','broken')`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`UPDATE prefs SET value='{"mode":"custom","weekdays":[8]}' WHERE key GLOB 'countdown.counting.*'`); err != nil {
		t.Fatal(err)
	}
	got := readWorkdays(t, h)
	if !reflect.DeepEqual(got.WorkCalendar, calendarRules{[]int{1, 2, 3, 4, 5}, []string{}, []string{}}) ||
		len(got.Events) != 1 || got.Events[0].Title != "出发" || got.Events[0].Counting != nil {
		t.Fatalf("偏好损坏时未安全回退 %+v", got)
	}
}
