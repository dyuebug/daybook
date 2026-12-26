package webapi

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	// 助手图片和待办批量操作有独立上限。
	large := `{"text":"` + strings.Repeat("x", 128<<10) + `"}`
	for _, tc := range []struct {
		path, body string
		ok         bool
	}{
		{"/api/save", large, false},
		{"/api/tasks", large, false},
		{"/api/tasks/batch", large, true},
		{"/api/tasks/batch", strings.Repeat(" ", 1<<20) + "{}", false},
		{"/api/assistant", large, true},
		{"/api/assistant", strings.Repeat(" ", 3<<20) + "{}", false},
		{"/api/save", "{} {}", false},
		{"/api/save", `{"extra":1}`, false},
		{"/api/save", "{}\n", true},
	} {
		req := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
		var target struct{ Text string }
		if err := Decode(httptest.NewRecorder(), req, &target); (err == nil) != tc.ok {
			t.Errorf("%s body length %d: %v", tc.path, len(tc.body), err)
		}
	}
}
