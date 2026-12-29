package knowledge

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"daybook/backend/internal/jobs"
)

func TestBackupStatusOnlyOnAttempt(t *testing.T) {
	db, assets, _, _, _ := backupFixture(t)
	job := jobs.New("backup")
	base := backupDir(assets)
	now := time.Now()
	check := func(want string) {
		t.Helper()
		err := backupOnce(t.Context(), db, assets, now, job)
		if (err != nil) != (want == "failed") || job.Snapshot().State != want {
			t.Fatalf("%s %+v %v", want, job.Snapshot(), err)
		}
	}
	check("idle")
	if err := os.WriteFile(filepath.Join(base, "schedule.json"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	check("failed")
	if err := writePolicy(base, backupPolicy{Enabled: true, Hours: 1, Keep: 2}); err != nil {
		t.Fatal(err)
	}
	check("ok")
	now = now.Add(time.Minute)
	check("ok")
	s := job.Snapshot()
	if s.LastFailure == nil || s.LastSuccess == nil || s.LastRun.Equal(now) || s.ErrorCode != "" {
		t.Fatal(s)
	}
}
