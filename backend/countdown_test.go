package backend

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

type countdownSnapshot struct {
	Events []struct {
		ID, CategoryID, Updated, Created                                  int64
		Date, Title, Body, Tag, Time, RepeatType, StartDate               string
		ReminderDays, RepeatInterval                                      int
		Pinned, Archived, ShowProgress, IncludeStartDay, Remind, HasImage bool
	}
	Categories []struct {
		ID          int64
		Name, Color string
	}
}

func readCountdowns(t *testing.T, h http.Handler) countdownSnapshot {
	t.Helper()
	var result countdownSnapshot
	resp := testutil.Request(t, h, "/api/countdowns", "", 200)
	if err := json.Unmarshal(resp.Body.Bytes(), &result); err != nil || result.Events == nil || result.Categories == nil {
		t.Fatalf("列表: %+v %v", result, err)
	}
	return result
}

func TestCountdownRoutes(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	remote := newApp(a.db, false).routes()
	const base = "/api/countdowns"
	testutil.Request(t, h, base, "", 403, "X-Daybook", "")
	testutil.Request(t, remote, base, "", 401)
	testutil.Request(t, remote, base+"/save", "{}", 401)
	testutil.Request(t, remote, base, "", 200, "Authorization", "Bearer "+storage.Pref(a.db, "pair"))
	testutil.Request(t, h, base+"/categories/save", `{"name":"家人","color":"#ac2468"}`, 200)
	initial := readCountdowns(t, h)
	if len(initial.Categories) != 8 || initial.Categories[7].Name != "家人" {
		t.Fatal(initial)
	}
	cid := initial.Categories[7].ID
	testutil.Request(t, h, base+"/categories/save", fmt.Sprintf(`{"id":%d,"name":"家事","color":"#552255"}`, cid), 200)
	testutil.Request(t, h, base+"/categories/save", `{"name":"家事"}`, 409)
	testutil.Request(t, h, base+"/categories/save", fmt.Sprintf(`{"id":%d,"name":"生活"}`, cid), 409)
	testutil.Request(t, h, base+"/categories/save", `{"id":99999,"name":"学习"}`, 404)
	testutil.Request(t, h, base+"/reorder", `{}`, 400)
	testutil.Request(t, h, base+"/categories/save", `{"name":"全部"}`, 400)
	ids := []int64{cid}
	for _, c := range initial.Categories[:7] {
		ids = append(ids, c.ID)
	}
	order, _ := json.Marshal(map[string]any{"ids": ids})
	testutil.Request(t, h, base+"/categories/reorder", string(order), 200)
	testutil.Request(t, h, base+"/save", fmt.Sprintf(`{"title":" 生日 ","date":"2024-02-29","eventType":"birthday","categoryId":%d,
		"tag":"标签","time":"08:23","remind":true,"reminderDays":7,"startDate":"2023-01-01","showProgress":true,
		"pinned":true,"includeStartDay":true,"icon":"🌿","color":"#003399","background":"landscape"}`, cid), 200)
	current := readCountdowns(t, h)
	if len(current.Events) != 1 || current.Categories[0].Name != "家事" || current.Categories[0].Color != "#552255" {
		t.Fatal(current)
	}
	first := current.Events[0]
	if first.ID < 1 || first.Title != "生日" || first.Created <= 0 || first.RepeatType != "yearly" || first.CategoryID != cid || !first.Pinned ||
		!first.ShowProgress || !first.IncludeStartDay || !first.Remind || first.ReminderDays != 7 || first.Time != "08:23" {
		t.Fatal(first)
	}
	legacy := fmt.Sprintf(`{"id":%d,"kind":"count","title":"改名","date":"2024-02-29","body":"内容"}`, first.ID)
	testutil.Request(t, h, "/api/save", strings.Replace(legacy, "2024-02-29", "2023-01-01", 1), 400)
	testutil.Request(t, h, "/api/save", legacy, 200)
	edited := readCountdowns(t, h).Events[0]
	if edited.Title != "改名" || edited.Body != "内容" || edited.Tag != "标签" || edited.RepeatType != "yearly" || edited.ReminderDays != 7 || !edited.Pinned || edited.Created != first.Created {
		t.Fatal(edited)
	}
	testutil.Request(t, h, base+"/categories/delete", fmt.Sprintf(`{"id":%d}`, cid), 200)
	if got := readCountdowns(t, h).Events[0]; got.ID != first.ID || got.CategoryID != 0 {
		t.Fatal(got)
	}
	testutil.Request(t, h, base+"/save", fmt.Sprintf(`{"id":%d,"title":"改名","date":"2024-02-29","archived":true}`, first.ID), 200)
	for _, kind := range []string{"", "all", "count"} {
		if got, err := records.List(a.db, Filter{Day: first.Date, Kind: kind}); err != nil || len(got) != 0 {
			t.Fatalf("归档后旧列表仍可见 %v %v", got, err)
		}
	}
	if got, err := records.Metrics(a.db, first.Date, first.Date); err != nil || len(got) != 0 {
		t.Fatalf("归档后日历仍可见 %v %v", got, err)
	}
	second := testutil.Save(t, a.db, Record{Kind: "count", Title: "旧入口", Date: "2025-05-28"})
	testutil.Request(t, h, base+"/reorder", fmt.Sprintf(`{"ids":[%d,%d]}`, second.ID, second.ID), 400)
	testutil.Request(t, h, base+"/reorder", `{"ids":[99999]}`, 409)
	if got := readCountdowns(t, h).Events[0]; !got.Archived || got.ID != first.ID {
		t.Fatal(got)
	}
	testutil.Request(t, h, base+"/reorder", fmt.Sprintf(`{"ids":[%d,%d]}`, second.ID, first.ID), 200)
	if got := readCountdowns(t, h).Events[0]; got.Created <= 0 || got.ID != second.ID {
		t.Fatal(got)
	}
	testutil.Request(t, h, base+"/delete", fmt.Sprintf(`{"id":%d}`, first.ID), 200)
	testutil.Request(t, h, base+"/delete", fmt.Sprintf(`{"id":%d}`, first.ID), 404)
	testutil.Request(t, h, "/api/delete", fmt.Sprintf(`{"id":%d}`, second.ID), 200)
	if got := readCountdowns(t, h); len(got.Events) != 0 {
		t.Fatal(got)
	}
}

func TestCountdownInvalidAndRollback(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	const save = "/api/countdowns/save"
	for _, extra := range []string{
		`"repeatType":"annual"`, `"repeatType":"interval","repeatInterval":0`, `"repeatInterval":36501`,
		`"reminderDays":-1`, `"reminderDays":3651`, `"remind":true`, `"time":"25:77"`, `"categoryId":99999`,
		`"showProgress":true`, `"startDate":"2025-03-01"`, `"startDate":"2025-02-29"`, `"startDate":"2026-01-01"`,
		`"eventType":"unknown"`, `"background":"image"`, `"imageFrom":1`, `"color":"#fff;url(x)"`, `"icon":"a\nb"`,
		`"kind":"task"`, `"unknown":"?"`,
	} {
		testutil.Request(t, h, save, `{"title":"无效","date":"2025-03-01",`+extra+`}`, 400)
	}
	testutil.Request(t, h, save, `{"title":"无效","date":"2025-02-29"}`, 400)
	testutil.Request(t, h, save, `{"title":"无效","date":"2000-01-01","repeatType":"lunar"}`, 400)
	task := testutil.Save(t, a.db, Record{Kind: "task", Date: "2024-02-29", Title: "保留"})
	testutil.Request(t, h, save, fmt.Sprintf(`{"title":"越界","date":"2025-03-01","id":%d}`, task.ID), 404)
	testutil.Request(t, h, "/api/countdowns/delete", fmt.Sprintf(`{"id":%d}`, task.ID), 404)
	_, err := a.db.Exec(`CREATE TRIGGER fail_countdown BEFORE UPDATE ON countdown_meta BEGIN SELECT RAISE(ABORT,'test'); END`)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, h, save, `{"title":"事务","date":"2024-02-29"}`, 500)
	got, err := records.List(a.db, Filter{Day: task.Date, Kind: "all"})
	if err != nil || len(got) != 1 || got[0].Title != "保留" {
		t.Fatalf("非法写入或未回滚 %+v %v", got, err)
	}
}

func TestCountdownDatabaseErrors(t *testing.T) {
	for _, scenario := range []string{"scan", "closedRead", "closedWrite"} {
		t.Run(scenario, func(t *testing.T) {
			a := testApp(t)
			h := a.routes()
			path, body := "/api/countdowns", ""
			if scenario == "scan" {
				testutil.Save(t, a.db, Record{Kind: "count", Date: "2026-01-01", Title: "读取异常"})
				if _, err := a.db.Exec("UPDATE countdown_meta SET pinned='bad-value'"); err != nil {
					t.Fatal(err)
				}
			} else if err := a.db.Close(); err != nil {
				t.Fatal(err)
			}
			if scenario == "closedWrite" {
				path, body = path+"/save", `{"title":"写入异常","date":"2026-01-01"}`
			}
			resp := testutil.Request(t, h, path, body, 500)
			if !strings.Contains(resp.Body.String(), "数据库操作失败") {
				t.Fatal(resp.Body.String())
			}
		})
	}
}

func TestCountdownAdvanceAcrossDST(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	prev := time.Local
	time.Local = location
	defer func() { time.Local = prev }()
	a := testApp(t)
	// 3 月 10 日跳过 02:30，但提前一天提醒的 3 月 9 日有这个时刻。
	testutil.Request(t, a.routes(), "/api/countdowns/save",
		`{"title":"提前一天","date":"2024-03-10","remind":true,"reminderDays":1,"time":"02:30"}`, 200)
	id := readCountdowns(t, a.routes()).Events[0].ID
	testutil.Request(t, a.routes(), "/api/save", fmt.Sprintf(
		`{"id":%d,"kind":"count","title":"旧版编辑","date":"2024-03-10","remind":true,"time":"02:30"}`, id), 200)
	testutil.Request(t, a.routes(), "/api/countdowns/save", fmt.Sprintf(
		`{"id":%d,"title":"停用并保留时刻","date":"2024-03-10","remind":false,"reminderDays":1,"time":"02:30"}`, id), 200)
	testutil.Request(t, a.routes(), "/api/countdowns/save",
		`{"title":"实际提醒日跳时","date":"2024-03-11","remind":true,"reminderDays":1,"time":"02:30"}`, 400)
	testutil.Request(t, a.routes(), "/api/save",
		`{"kind":"task","title":"其他模块仍校验本地时刻","date":"2024-03-10","time":"02:30"}`, 400)
}

func TestCountdownImage(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	const base = "/api/countdowns"
	upload := func(data []byte, want int) {
		t.Helper()
		var payload bytes.Buffer
		form := multipart.NewWriter(&payload)
		if err := form.WriteField("event", `{"date":"2030-01-01","title":"旅行","background":"image"}`); err != nil {
			t.Fatal(err)
		}
		file, err := form.CreateFormFile("file", "../escape.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = file.Write(data); err != nil {
			t.Fatal(err)
		}
		if err = form.Close(); err != nil {
			t.Fatal(err)
		}
		testutil.Request(t, h, base+"/save", payload.String(), want, "Content-Type", form.FormDataContentType())
	}
	upload([]byte("<svg>"), 400)
	upload(make([]byte, 5<<20+1), 413)
	for _, width := range []int{4097, 2000} {
		var img bytes.Buffer
		if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, width, 100))); err != nil {
			t.Fatal(err)
		}
		if width == 4097 {
			upload(img.Bytes(), 413)
		} else {
			upload(img.Bytes(), 200)
		}
	}
	events := readCountdowns(t, h).Events
	if len(events) != 1 || !events[0].HasImage {
		t.Fatal(events)
	}
	url := fmt.Sprintf("%s/image?id=%d", base, events[0].ID)
	testutil.Request(t, newApp(a.db, false).routes(), url, "", 401)
	for suffix, width := range map[string]int{"": 1600, "&thumb=1": 480} {
		resp := testutil.Request(t, h, url+suffix, "", 200)
		cfg, err := jpeg.DecodeConfig(resp.Body)
		if err != nil || cfg.Width != width || resp.Header().Get("Content-Type") != "image/jpeg" {
			t.Fatalf("%v %v", cfg, err)
		}
	}
	testutil.Request(t, h, base+"/save", fmt.Sprintf(`{"title":"复制","date":"2030-01-01","background":"image","imageFrom":%d}`, events[0].ID), 200)
	testutil.Request(t, h, base+"/save", fmt.Sprintf(`{"id":%d,"title":"原图","date":"2030-01-01","background":"solid"}`, events[0].ID), 200)
	testutil.Request(t, h, url, "", 404)
	copyID := readCountdowns(t, h).Events[1].ID
	copyURL := fmt.Sprintf("%s/image?id=%d", base, copyID)
	testutil.Request(t, h, copyURL, "", 200)
	testutil.Request(t, h, "/api/delete", fmt.Sprintf(`{"id":%d}`, copyID), 200)
	testutil.Request(t, h, copyURL, "", 404)
}
