package apierror

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
