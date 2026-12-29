package jobs

import (
	"context"
	"testing"
	"time"

	"daybook/internal/apierror"
)

func TestConcurrentSnapshot(t *testing.T) {
	r := NewRegistry()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 500 {
			r.Calendar.Start(time.Now())
			r.Calendar.Finish(time.Now(), context.DeadlineExceeded)
			r.Calendar.Start(time.Now())
			r.Calendar.Finish(time.Now(), nil)
		}
		r.Calendar.Stop()
	}()
	for {
		c := r.Snapshot()[1]
		if c.State == "failed" && (c.LastFailure == nil || c.ErrorCode != apierror.Timeout || c.ConsecutiveFailures != 1) {
			t.Fatal(c)
		}
		if c.State == "ok" && (c.LastSuccess == nil || c.ErrorCode != "" || c.ConsecutiveFailures != 0) {
			t.Fatal(c)
		}
		select {
		case <-done:
			if !r.Calendar.Snapshot().Stopped || r.Records.Snapshot().LastRun != nil {
				t.Fatal("状态交叉")
			}
			return
		default:
		}
	}
}
