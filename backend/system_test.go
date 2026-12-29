package backend

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
	"daybook/internal/buildinfo"
)

func TestSystemDiagnostics(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	remote := newApp(a.db, false).routes()
	auth := "Bearer " + storage.Pref(a.db, "pair")
	a.jobs.Finance.Start(time.Now())
	a.jobs.Finance.Finish(time.Now(), errors.New("private-merchant"))
	for _, path := range []string{"/api/system/status", "/api/system/version", "/api/system/jobs"} {
		for _, tc := range []struct {
			shared     bool
			status     int
			key, value string
		}{
			{false, 403, "Origin", "https://other.invalid"},
			{false, 403, "Host", "other.invalid:8765"},
			{false, 403, "X-Daybook", ""},
			{true, 401, "Authorization", ""},
			{true, 403, "Authorization", auth},
		} {
			handler := h
			if tc.shared {
				handler = remote
			}
			w := testutil.Request(t, handler, path, "", tc.status, tc.key, tc.value)
			if !strings.Contains(w.Body.String(), `"code":"FORBIDDEN"`) {
				t.Fatal(path, w.Body.String())
			}
		}
		testutil.Request(t, h, path, "{}", 405)
		w := testutil.Request(t, h, path, "", 200)
		if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private-merchant") {
			t.Fatal(path)
		}
		switch path {
		case "/api/system/version":
			var info buildinfo.Info
			if json.Unmarshal(w.Body.Bytes(), &info) != nil || info.Version != buildinfo.Current().Version || info.BuildID == "" {
				t.Fatal(info)
			}
		case "/api/system/jobs":
			var v struct {
				Jobs []struct{ Name, State, ErrorCode string }
			}
			if json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Jobs) != 6 || v.Jobs[2].ErrorCode != "INTERNAL" {
				t.Fatal(v)
			}
		case "/api/system/status":
			if !strings.Contains(w.Body.String(), `"failedJobs":1`) {
				t.Fatal(w.Body.String())
			}
		}
	}
	testutil.Request(t, h, "/api/system/other", "", 404)
	w := testutil.Request(t, h, "/api/info", "", 403, "X-Daybook", "")
	if strings.Contains(w.Body.String(), "code") {
		t.Fatal("旧协议意外改变")
	}
}
