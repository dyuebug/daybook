package backend

import (
	"daybook/backend/internal/testutil"
	"fmt"
	"testing"
)

// 记录旧接口契约。引入幂等键及版本保护时应改为验证冲突响应。
func TestCountdownReplayAndStaleWriteBaseline(t *testing.T) {
	h := testApp(t).routes()
	const save = "/api/countdowns/save"
	const create = `{"title":"合成样本","date":"2026-01-01"}`
	testutil.Request(t, h, save, `{"requestId":"retry-1","title":"合成样本","date":"2026-01-01"}`, 400)
	for range 2 {
		testutil.Request(t, h, save, create, 200)
	}
	events := readCountdowns(t, h).Events
	if len(events) != 2 || events[0].ID == events[1].ID {
		t.Fatal("创建重放行为改变")
	}
	id := events[0].ID
	for _, title := range []string{"首次编辑", "旧页编辑"} {
		body := fmt.Sprintf(`{"id":%d,"title":"%s","date":"2026-01-01"}`, id, title)
		testutil.Request(t, h, save, body, 200)
	}
	for _, e := range readCountdowns(t, h).Events {
		if e.ID == id && e.Title == "旧页编辑" {
			return
		}
	}
	t.Fatal("旧版最后一次写入覆盖行为已改变")
}
