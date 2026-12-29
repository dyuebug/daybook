package apierror

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
)

func TestClassify(t *testing.T) {
	for err, want := range map[error]Code{nil: "", fmt.Errorf("wrapped: %w", context.DeadlineExceeded): Timeout, sql.ErrNoRows: NotFound, os.ErrPermission: Forbidden, sql.ErrConnDone: Unavailable, errors.New("VERSION_CONFLICT"): Internal} {
		if got := Classify(err); got != want {
			t.Fatalf("%v: %s", err, got)
		}
	}
}

func TestPublicErrorCodes(t *testing.T) {
	for _, tc := range []struct {
		code   Code
		want   string
		status int
	}{
		{Invalid, "INVALID", 400}, {NotFound, "NOT_FOUND", 404}, {Forbidden, "FORBIDDEN", 403},
		{InstanceConflict, "INSTANCE_CONFLICT", 409}, {VersionConflict, "VERSION_CONFLICT", 409}, {RequestConflict, "REQUEST_CONFLICT", 409},
		{Timeout, "TIMEOUT", 504}, {Internal, "INTERNAL", 500}, {Unavailable, "UNAVAILABLE", 502},
	} {
		w := httptest.NewRecorder()
		Reply(w, tc.status, tc.code, "测试")
		var got map[string]string
		if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got) != 2 || got["code"] != tc.want || got["error"] != "测试" {
			t.Error(tc.want)
		}
	}
}
