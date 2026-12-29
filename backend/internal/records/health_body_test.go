package records_test

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestWaterBodyUpdate(t *testing.T) {
	a := newHealthAPI(t)
	a.call(200, "/api/save", `{"kind":"water","title":"历史饮水","body":"旧备注","date":"2024-02-29","time":"09:00","remind":true,"distance":1,"kcal":3,"tag":"验证","amount":310}`)
	old := a.call(200, "/api/health?metric=water&from=2024-02-29", "").Items[0]
	fields := fmt.Sprintf(`"action":"update","metric":"water","id":%d,"version":%d,"bodyOnly":true`, old.ID, old.Version)
	note := fields + `,"body":"新备注"`
	a.post(400, "mixed", note+`,"amount":100`)
	a.post(400, "bad-metric", strings.Replace(note, "water", "weight", 1))
	a.post(400, "bad-action", strings.Replace(note, "update", "delete", 1))
	a.post(400, "oversized", fields+`,"body":"`+strings.Repeat("水", 20001)+`"`)
	a.call(409, "/api/health", `{"instance":"other","requestId":"wrong",`+note+`}`)

	got := a.post(200, "note", note)
	if got.Replayed || got.ID != old.ID || got.Version != old.Version+1 || got.Item.Body != "新备注" ||
		got.Item.MeasuredAt != old.MeasuredAt || got.Item.Timezone != old.Timezone ||
		len(got.AffectedDates) != 1 || got.AffectedDates[0] != old.Date {
		t.Fatalf("备注保存结果错误 %+v", got)
	}
	again := a.post(200, "note", note)
	if !again.Replayed || again.Version != got.Version {
		t.Fatalf("重复请求再次修改了版本 %+v", again)
	}
	a.post(409, "note", fields+`,"body":"其他正文"`)
	a.post(409, "stale", note)
	clear := fmt.Sprintf(`"action":"update","metric":"water","id":%d,"version":%d,"bodyOnly":true,"body":""`, old.ID, got.Version)
	if r := a.post(200, "clear", clear); r.Item.Body != "" || r.Version != got.Version+1 {
		t.Fatalf("主动清空失败 %+v", r)
	}
	a.number(1, `SELECT COUNT(*) FROM records WHERE id=? AND date='2024-02-29' AND time='09:00' AND title='历史饮水'
		AND tag='验证' AND remind AND distance=1 AND kcal=3 AND amount=310 AND body=''`, old.ID)
}

func TestWaterLegacyUpdateFingerprint(t *testing.T) {
	a := newHealthAPI(t)
	created := a.post(200, "create", `"action":"create","metric":"water","date":"2024-02-29","time":"09:00","amount":250,"body":"原始备注"`)
	changed := a.post(200, "seed", fmt.Sprintf(`"action":"update","metric":"water","id":%d,"version":%d,"amount":250,"title":"饮水","body":"旧备注"`, created.ID, created.Version))
	// 固定为增加 bodyOnly 之前的服务端规范化内容，模拟升级时请求已入库、回执丢失。
	raw := fmt.Sprintf(`health:{"instance":%q,"requestId":"before","action":"update","id":%d,"version":%d,"habitId":0,"habitVersion":0,"definition":null,"metric":"water","amount":250,"secondary":null,"measuredAt":null,"endAt":null,"date":"","time":"","title":"饮水","body":"旧备注","tag":"","done":false,"remind":false,"distance":0,"kcal":0}`, a.instance, created.ID, created.Version)
	hash := sha256.Sum256([]byte(raw))
	if _, err := a.db.Exec(`INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES('before',?,?,?)`, hash[:], created.ID, changed.Version); err != nil {
		t.Fatal(err)
	}
	fields := fmt.Sprintf(`"action":"update","metric":"water","id":%d,"version":%d,"amount":250,"title":"饮水","body":"旧备注"`, created.ID, created.Version)
	if r := a.post(200, "before", fields); !r.Replayed || r.Version != changed.Version {
		t.Fatalf("旧版请求未按原指纹重放 %+v", r)
	}
	full := fmt.Sprintf(`"action":"update","metric":"water","id":%d,"version":%d,"amount":300,"title":"喝水"`, created.ID, changed.Version)
	if r := a.post(200, "full", full); r.Item.Body != "" || r.Item.Amount != 300 || r.Version != changed.Version+1 {
		t.Fatalf("普通更新行为改变 %+v", r)
	}
}
