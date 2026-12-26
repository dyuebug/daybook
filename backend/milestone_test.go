package backend

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func TestCountdownMilestoneSettings(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	const path = "/api/countdowns/milestones"
	type event struct {
		ID          int64
		Date, Title string
		Remind      bool
		Time        string
		Milestones  *records.MilestoneOptions
	}
	snapshot := func(enabled bool, size int) []event {
		t.Helper()
		var data struct {
			MilestonesEnabled *bool
			Events            []event
		}
		resp := testutil.Request(t, h, "/api/countdowns", "", 200)
		if err := json.Unmarshal(resp.Body.Bytes(), &data); err != nil || data.MilestonesEnabled == nil ||
			*data.MilestonesEnabled != enabled || len(data.Events) != size {
			t.Fatalf("里程碑开关或事件数错误 %s %v", resp.Body, err)
		}
		return data.Events
	}
	snapshot(true, 0)
	testutil.Request(t, newApp(a.db, false).routes(), path, `{"enabled":false}`, 401)
	testutil.Request(t, h, path, `{}`, 400)
	testutil.Request(t, h, path, `{"enabled":null}`, 400)
	testutil.Request(t, h, path, `{"enabled":1}`, 400)

	const original = `{"enabled":true,"days":[100,111,520],"annual":true,"mode":"ordinal","remind":true,"time":"13:14"}`
	testutil.Request(t, h, "/api/countdowns/save", `{"title":"相遇","date":"2020-02-29","milestones":`+original+`}`, 200)
	first := snapshot(true, 1)[0]
	want := &records.MilestoneOptions{Enabled: true, Days: []int{100, 111, 520}, Annual: true, Mode: "ordinal", Remind: true, Time: "13:14"}
	if !reflect.DeepEqual(first.Milestones, want) || first.Remind || first.Time != "" {
		t.Fatalf("未正确保存独立提醒 %+v", first)
	}
	id := first.ID
	testutil.Request(t, h, path, `{"enabled":false}`, 200)
	testutil.Request(t, h, "/api/save", fmt.Sprintf(`{"id":%d,"kind":"count","title":"旧客户端编辑","date":"2021-01-01"}`, id), 200)
	testutil.Request(t, h, "/api/countdowns/save", fmt.Sprintf(`{"id":%d,"title":"改期","date":"2022-01-01","remind":true,"time":"12:00"}`, id), 200)
	if !reflect.DeepEqual(snapshot(false, 1)[0].Milestones, want) {
		t.Fatal("全局关闭或旧客户端编辑时丢失配置")
	}
	testutil.Request(t, h, path, `{"enabled":true}`, 200)
	if !reflect.DeepEqual(snapshot(true, 1)[0].Milestones, want) {
		t.Fatal("重新开启后未恢复")
	}
	testutil.Request(t, h, path+"/save", fmt.Sprintf(`{"id":%d,"milestones":{"enabled":true,"days":[1314],"mode":"elapsed"}}`, id), 200)
	got := snapshot(true, 1)[0]
	if got.Date != "2022-01-01" || got.Title != "改期" || !got.Remind || got.Time != "12:00" ||
		!reflect.DeepEqual(got.Milestones, &records.MilestoneOptions{Enabled: true, Days: []int{1314}, Mode: "elapsed"}) {
		t.Fatalf("偏好更新影响了原事件 %+v", got)
	}
	testutil.Request(t, h, "/api/countdowns/save", `{"title":"其他","date":"2025-01-01"}`, 200)
	second := snapshot(true, 2)[1]
	if second.Milestones != nil {
		t.Fatal("普通事件不应写入默认配置")
	}
	testutil.Request(t, h, path+"/save", fmt.Sprintf(`{"id":%d,"milestones":`+original+`}`, second.ID), 200)
	for route, recordID := range map[string]int64{"/api/countdowns/delete": id, "/api/delete": second.ID} {
		testutil.Request(t, h, route, fmt.Sprintf(`{"id":%d}`, recordID), 200)
		testutil.Request(t, h, path+"/save", fmt.Sprintf(`{"id":%d,"milestones":`+original+`}`, recordID), 404)
		if storage.Pref(a.db, fmt.Sprint(records.MilestonePrefix, recordID)) != "" {
			t.Fatalf("通过 %s 删除后偏好未清理", route)
		}
	}
	snapshot(true, 0)
}

func TestCountdownMilestoneValidation(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	const path = "/api/countdowns/milestones/save"
	tooMany := make([]int, 129)
	for i := range tooMany {
		tooMany[i] = i + 1
	}
	days, _ := json.Marshal(tooMany)
	for _, body := range []string{
		`"enabled":true`, `"mode":"other"`, `"days":[1,1]`, `"days":[0]`, `"days":[-1]`, `"days":[1.5]`,
		`"days":[3000001]`, `"days":` + string(days), `"remind":true`, `"time":"24:00"`, `"time":"9:01"`, `"unknown":1`,
	} {
		testutil.Request(t, h, "/api/countdowns/save", `{"title":"无效","date":"2026-01-01","milestones":{`+body+`}}`, 400)
	}
	if len(readCountdowns(t, h).Events) != 0 {
		t.Fatal("里程碑设置无效时原事件未回滚")
	}
	task := testutil.Save(t, a.db, Record{Kind: "task", Title: "任务", Date: "2026-01-01"})
	testutil.Request(t, h, path, fmt.Sprintf(`{"id":%d,"milestones":{"enabled":true,"annual":true}}`, task.ID), 404)
	testutil.Request(t, h, path, `{"id":1}`, 400)
	testutil.Request(t, h, path, `{"id":0,"milestones":{"enabled":true,"annual":true}}`, 400)
}
