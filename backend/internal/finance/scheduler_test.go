package finance

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/jobs"
	"daybook/internal/apierror"
)

func TestSchedulerRollbackRecoveryAndReplay(t *testing.T) {
	db := testDB(t)
	s := Schedule{Name: "测试", Unit: "month", Interval: 1, Start: "2024-01-31", End: "2024-02-29", Time: "08:00", Mode: "auto", Transaction: Transaction{Type: "income", Amount: "15", AccountID: 1, CategoryID: cat(t, db, "工资"), IncludeInStats: true}}
	must(t, write(db, func(tx *sql.Tx) error { return saveSchedule(tx, s) }))
	// postOccurrence 已执行，随后写入到期记录失败，整个到期日必须一起回滚。
	_, err := db.Exec("CREATE TEMP TRIGGER fail_run BEFORE INSERT ON finance_schedule_runs BEGIN SELECT RAISE(ABORT,'private-merchant-12345'); END")
	must(t, err)
	check := func(want int) {
		t.Helper()
		for _, table := range []string{"finance_transactions", "finance_schedule_runs"} {
			var count int
			must(t, db.QueryRow("SELECT count(*) FROM "+table).Scan(&count))
			if count != want {
				t.Fatalf("%s = %d, want %d", table, count, want)
			}
		}
	}
	job := jobs.New("finance")
	now := time.Date(2024, 1, 31, 16, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	for i := 1; i <= 2; i++ {
		scheduleOnce(t.Context(), db, job, clock)
		st := job.Snapshot()
		if st.State != "failed" || st.ErrorCode != apierror.Internal || st.ConsecutiveFailures != i || st.LastSuccess != nil || !now.Equal(*st.LastFailure) || !now.Equal(*st.LastRun) {
			t.Fatal(st)
		}
		raw, err := json.Marshal(st)
		must(t, err)
		if strings.Contains(string(raw), "private-merchant") {
			t.Fatal("泄露错误原文")
		}
		check(0)
		now = now.Add(20 * time.Second)
	}
	_, err = db.Exec("DROP TRIGGER fail_run")
	must(t, err)
	for range 2 {
		scheduleOnce(t.Context(), db, job, clock)
		st := job.Snapshot()
		if st.State != "ok" || st.ErrorCode != "" || st.ConsecutiveFailures != 0 || !now.Equal(*st.LastSuccess) || !st.LastFailure.Before(now) {
			t.Fatal(st)
		}
		check(1)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	Scheduler(ctx, db, job)
	if st := job.Snapshot(); !st.Stopped || st.State != "stopped" || !st.LastRun.Equal(now) {
		t.Fatal(st)
	}
}

func TestSchedulerReadinessFailure(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	must(t, err)
	job := jobs.New("finance")
	scheduleOnce(t.Context(), db, job, time.Now)
	if job.Snapshot().State != "idle" {
		t.Fatal("未迁移时误报执行")
	}
	must(t, db.Close())
	scheduleOnce(t.Context(), db, job, time.Now)
	if job.Snapshot().State != "failed" {
		t.Fatal("就绪查询失败被忽略")
	}
}

func TestSchedulerConcurrentReplayAfterReopen(t *testing.T) {
	db := testDB(t)
	plan := Schedule{Name: "并发测试", Unit: "day", Interval: 1, Start: "2024-02-29", End: "2024-02-29", Time: "08:00", Mode: "auto",
		Transaction: Transaction{Type: "income", Amount: "1.23", AccountID: 1, CategoryID: cat(t, db, "工资"), IncludeInStats: true}}
	must(t, write(db, func(tx *sql.Tx) error { return saveSchedule(tx, plan) }))
	now := time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC)
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- RunDue(db, now) }()
	}
	for range 2 {
		must(t, <-results)
	}
	check := func(db *sql.DB) {
		t.Helper()
		var runs, transactions, entries, matched int
		must(t, db.QueryRow(`SELECT (SELECT count(*) FROM finance_schedule_runs),
			(SELECT count(*) FROM finance_transactions), (SELECT count(*) FROM finance_entries), count(*)
			FROM finance_schedule_runs r JOIN finance_transactions t ON t.id=r.tx JOIN finance_entries e ON e.tx=t.id
			WHERE r.day=? AND t.day=r.day AND t.source='schedule' AND t.request=r.schedule||'/'||r.day
			AND t.amount=123 AND e.delta=t.amount AND e.account=t.account`, plan.Start).Scan(&runs, &transactions, &entries, &matched))
		if runs != 1 || transactions != 1 || entries != 1 || matched != 1 {
			t.Fatal("到期记录、流水与分录不一致", runs, transactions, entries, matched)
		}
	}
	check(db)
	var seq int
	var name, path string
	must(t, db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path))
	must(t, db.Close())
	reopened, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)")
	must(t, err)
	defer reopened.Close()
	reopened.SetMaxOpenConns(1)
	must(t, Init(reopened))
	must(t, RunDue(reopened, now))
	check(reopened)
}

func TestSchedulerCancelWhileWaiting(t *testing.T) {
	db := testDB(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	job := jobs.New("finance")
	done := make(chan struct{})
	go func() { defer close(done); Scheduler(ctx, db, job) }()
	deadline := time.After(5 * time.Second)
	for job.Snapshot().LastSuccess == nil {
		select {
		case <-deadline:
			t.Fatal("未立即调度")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("取消后未及时退出")
	}
	if !job.Snapshot().Stopped {
		t.Fatal("未登记停止状态")
	}
}

func TestSchedulerCancelBlockedReadiness(t *testing.T) {
	db := testDB(t)
	conn, err := db.Conn(t.Context())
	must(t, err)
	defer conn.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	job := jobs.New("finance")
	done := make(chan struct{})
	before := db.Stats().WaitCount
	go func() { defer close(done); Scheduler(ctx, db, job) }()
	deadline := time.After(3 * time.Second)
	for db.Stats().WaitCount == before {
		select {
		case <-deadline:
			t.Fatal("调度器没有进入连接等待")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		conn.Close()
		<-done
		t.Fatal("取消后仍等待唯一连接")
	}
	if st := job.Snapshot(); !st.Stopped || st.LastRun != nil || st.ConsecutiveFailures != 0 {
		t.Fatal(st)
	}
}
