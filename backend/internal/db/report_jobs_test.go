package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pinger/backend/internal/domain"
)

// openTestStoreForReports creates a *Store connected to TEST_DATABASE_URL and
// runs migrations.  The test is skipped when TEST_DATABASE_URL is not set.
func openTestStoreForReports(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping DB integration test")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	if err := pool.Ping(context.Background()); err != nil {
		pool.Close()
		t.Fatalf("pool.Ping: %v", err)
	}
	s := &Store{pool: pool}
	s.RunMigrations(context.Background())
	t.Cleanup(pool.Close)
	return s
}

// truncateReportJobs removes all rows from report_jobs (and CASCADE-deletes
// artifacts and dimension snapshots) to isolate tests.
func truncateReportJobs(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(), `DELETE FROM report_jobs`); err != nil {
		t.Fatalf("truncateReportJobs: %v", err)
	}
}

func makeTestJobReq(typ string) domain.CreateJobRequest {
	return domain.CreateJobRequest{
		Title:             "Test " + typ,
		Type:              typ,
		Scope:             []byte(`{"target_ids":[1,2,3]}`),
		PeriodStart:       time.Now().UTC().Add(-7 * 24 * time.Hour),
		PeriodEnd:         time.Now().UTC(),
		Timezone:          "Asia/Jerusalem",
		Partial:           false,
		IncludeComparison: true,
		IncludeBaseline:   false,
		IncludeRawSamples: true,
		CriticalOnly:      true,
		ExcludeMuted:      true,
	}
}

func TestRequestCancellationUsesConditionalUpdateReturning(t *testing.T) {
	t.Parallel()

	source, err := os.ReadFile("report_jobs.go")
	if err != nil {
		t.Fatalf("read report_jobs.go: %v", err)
	}
	text := string(source)
	start := strings.Index(text, "func (s *Store) RequestCancellation")
	if start < 0 {
		t.Fatal("could not find RequestCancellation implementation")
	}
	end := strings.Index(text[start:], "func (s *Store) RerunJob")
	if end < 0 {
		t.Fatal("could not isolate RequestCancellation implementation")
	}
	body := text[start : start+end]

	for _, token := range []string{
		"status IN ('queued', 'running')",
		"RETURNING id",
		"QueryRow",
	} {
		if !strings.Contains(body, token) {
			t.Errorf("RequestCancellation must contain %q", token)
		}
	}
}

func TestCreateAndGetJob(t *testing.T) {
	s := openTestStoreForReports(t)
	truncateReportJobs(t, s)
	defer truncateReportJobs(t, s)

	ctx := context.Background()
	job, err := s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 1, 1)
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if job.ID == "" {
		t.Fatal("expected non-empty UUID")
	}
	if job.Status != domain.ReportStatusQueued {
		t.Errorf("new job status: got %s, want queued", job.Status)
	}
	if job.GeneratorVersion != 1 {
		t.Errorf("generator_version: got %d, want 1", job.GeneratorVersion)
	}

	got, err := s.GetJob(ctx, job.ID, 1, false)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.ID != job.ID {
		t.Errorf("job ID mismatch: got %s, want %s", got.ID, job.ID)
	}
	if !got.IncludeComparison || got.IncludeBaseline || !got.IncludeRawSamples || !got.CriticalOnly || !got.ExcludeMuted {
		t.Errorf("analysis options were not persisted: %+v", got)
	}
	if len(got.Analysis) != 0 {
		t.Errorf("GetJob should not return large analysis payload, got %d bytes", len(got.Analysis))
	}
}

// TestTwoUserIsolation verifies that a non-admin user cannot access another
// user's job via GetJob, ListJobs, DeleteJob, RequestCancellation, or RerunJob.
func TestTwoUserIsolation(t *testing.T) {
	s := openTestStoreForReports(t)
	truncateReportJobs(t, s)
	defer truncateReportJobs(t, s)

	ctx := context.Background()
	job, _ := s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 1, 1) // owner=1

	// user 2 cannot read, delete, cancel, or rerun user 1's job
	if _, err := s.GetJob(ctx, job.ID, 2, false); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("GetJob cross-user: want ErrNoRows, got %v", err)
	}
	if err := s.DeleteJob(ctx, job.ID, 2, false); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("DeleteJob cross-user: want ErrNoRows, got %v", err)
	}
	if err := s.RequestCancellation(ctx, job.ID, 2, false); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("RequestCancellation cross-user: want ErrNoRows, got %v", err)
	}
	if _, err := s.RerunJob(ctx, job.ID, 2, false); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("RerunJob cross-user: want ErrNoRows, got %v", err)
	}
}

// TestAdminAccess verifies that an admin can access any user's jobs.
func TestAdminAccess(t *testing.T) {
	s := openTestStoreForReports(t)
	truncateReportJobs(t, s)
	defer truncateReportJobs(t, s)

	ctx := context.Background()
	s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 1, 1) // owner=1
	s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 2, 2) // owner=2

	// admin (callerID=99, isAdmin=true) lists all jobs
	all, err := s.ListJobs(ctx, 99, true)
	if err != nil {
		t.Fatalf("ListJobs admin: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("admin should see 2 jobs, got %d", len(all))
	}

	// non-admin user 1 sees only their own
	mine, _ := s.ListJobs(ctx, 1, false)
	if len(mine) != 1 {
		t.Errorf("user 1 should see 1 job, got %d", len(mine))
	}
}

// TestCancellation verifies that RequestCancellation sets the flag but does not
// change the status, and that ClaimJob skips cancel-requested jobs.
func TestCancellation(t *testing.T) {
	s := openTestStoreForReports(t)
	truncateReportJobs(t, s)
	defer truncateReportJobs(t, s)

	ctx := context.Background()
	job, _ := s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 1, 1)

	if err := s.RequestCancellation(ctx, job.ID, 1, false); err != nil {
		t.Fatalf("RequestCancellation: %v", err)
	}

	got, _ := s.GetJob(ctx, job.ID, 1, false)
	if !got.CancelRequested {
		t.Error("cancel_requested should be true after RequestCancellation")
	}
	if got.Status != domain.ReportStatusQueued {
		t.Errorf("status should still be queued, got %s", got.Status)
	}

	// ClaimJob must skip a cancel-requested queued job
	claimed, err := s.ClaimJob(ctx, "worker-1")
	if err != nil {
		t.Fatalf("ClaimJob: %v", err)
	}
	if claimed != nil {
		t.Error("ClaimJob should return nil when only job is cancel-requested")
	}
}

func TestCancellationRejectsTerminalJob(t *testing.T) {
	s := openTestStoreForReports(t)
	truncateReportJobs(t, s)
	defer truncateReportJobs(t, s)

	ctx := context.Background()
	job, _ := s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 1, 1)
	if err := s.TransitionStatus(ctx, job.ID, domain.ReportStatusRunning, nil, nil); err != nil {
		t.Fatalf("transition queued to running: %v", err)
	}
	if err := s.TransitionStatus(ctx, job.ID, domain.ReportStatusComplete, nil, nil); err != nil {
		t.Fatalf("transition running to complete: %v", err)
	}

	err := s.RequestCancellation(ctx, job.ID, 1, false)
	if !errors.Is(err, domain.ErrJobNotCancellable) {
		t.Fatalf("RequestCancellation error = %v, want ErrJobNotCancellable", err)
	}

	got, err := s.GetJob(ctx, job.ID, 1, false)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.CancelRequested {
		t.Fatal("terminal job must not be marked cancel_requested")
	}
}

// TestRerunJobDistinctID verifies that RerunJob creates a new job with a
// different UUID and preserves the source job's settings.
func TestRerunJobDistinctID(t *testing.T) {
	s := openTestStoreForReports(t)
	truncateReportJobs(t, s)
	defer truncateReportJobs(t, s)

	ctx := context.Background()
	src, _ := s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 1, 1)

	rerun, err := s.RerunJob(ctx, src.ID, 1, false)
	if err != nil {
		t.Fatalf("RerunJob: %v", err)
	}
	if rerun.ID == src.ID {
		t.Error("rerun job must have a distinct UUID")
	}
	if rerun.Status != domain.ReportStatusQueued {
		t.Errorf("rerun status should be queued, got %s", rerun.Status)
	}
	if rerun.Type != src.Type {
		t.Errorf("rerun type mismatch: got %s, want %s", rerun.Type, src.Type)
	}
	if rerun.Timezone != src.Timezone {
		t.Errorf("rerun timezone mismatch")
	}
	if rerun.IncludeComparison != src.IncludeComparison ||
		rerun.IncludeBaseline != src.IncludeBaseline ||
		rerun.IncludeRawSamples != src.IncludeRawSamples ||
		rerun.CriticalOnly != src.CriticalOnly ||
		rerun.ExcludeMuted != src.ExcludeMuted {
		t.Errorf("rerun options mismatch: got %+v want %+v", rerun, src)
	}
}

// TestInvalidTransitions verifies that TransitionStatus returns ErrInvalidTransition
// for moves that skip intermediate states or reverse direction.
func TestInvalidTransitions(t *testing.T) {
	s := openTestStoreForReports(t)
	truncateReportJobs(t, s)
	defer truncateReportJobs(t, s)

	ctx := context.Background()
	job, _ := s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 1, 1)

	// queued → complete is forbidden (must pass through running)
	err := s.TransitionStatus(ctx, job.ID, domain.ReportStatusComplete, nil, nil)
	if err == nil {
		t.Fatal("expected ErrInvalidTransition, got nil")
	}
	if !errors.Is(err, domain.ErrInvalidTransition) {
		t.Errorf("want ErrInvalidTransition, got %v", err)
	}

	// queued → partial is also forbidden
	err = s.TransitionStatus(ctx, job.ID, domain.ReportStatusPartial, nil, nil)
	if !errors.Is(err, domain.ErrInvalidTransition) {
		t.Errorf("want ErrInvalidTransition for queued→partial, got %v", err)
	}

	// Valid transition: queued → running
	if err := s.TransitionStatus(ctx, job.ID, domain.ReportStatusRunning, nil, nil); err != nil {
		t.Fatalf("queued→running should succeed: %v", err)
	}

	// running → queued is also forbidden
	err = s.TransitionStatus(ctx, job.ID, domain.ReportStatusQueued, nil, nil)
	if !errors.Is(err, domain.ErrInvalidTransition) {
		t.Errorf("want ErrInvalidTransition for running→queued, got %v", err)
	}
}

// TestTransitionRunningJob_SucceedsForCurrentOwner verifies the normal path:
// a worker transitioning a job it still owns (status=running, claimed_by
// matches) succeeds exactly like the old unconditional TransitionStatus did.
func TestTransitionRunningJob_SucceedsForCurrentOwner(t *testing.T) {
	s := openTestStoreForReports(t)
	truncateReportJobs(t, s)
	defer truncateReportJobs(t, s)

	ctx := context.Background()
	job, _ := s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 1, 1)

	claimed, err := s.ClaimJob(ctx, "worker-A")
	if err != nil || claimed == nil {
		t.Fatalf("ClaimJob: claimed=%v err=%v", claimed, err)
	}

	if err := s.TransitionRunningJob(ctx, job.ID, "worker-A", domain.ReportStatusComplete, nil, nil); err != nil {
		t.Fatalf("TransitionRunningJob: %v", err)
	}

	got, err := s.GetJob(ctx, job.ID, 1, false)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.Status != domain.ReportStatusComplete {
		t.Errorf("status = %s, want complete", got.Status)
	}
}

// TestTransitionRunningJob_NoOpWhenReclaimedByAnotherWorker is the regression
// test for the stale-job-recovery race: if a job has been requeued and
// reclaimed by a different worker (different claimed_by) since this worker
// started processing it, a delayed terminal write from the original worker
// must NOT clobber the new owner's state. Simulates the race directly at the
// DB layer: claim as worker-A, then simulate recovery+reclaim by worker-B,
// then attempt worker-A's now-stale terminal transition.
func TestTransitionRunningJob_NoOpWhenReclaimedByAnotherWorker(t *testing.T) {
	s := openTestStoreForReports(t)
	truncateReportJobs(t, s)
	defer truncateReportJobs(t, s)

	ctx := context.Background()
	job, _ := s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 1, 1)

	claimedA, err := s.ClaimJob(ctx, "worker-A")
	if err != nil || claimedA == nil {
		t.Fatalf("ClaimJob(worker-A): claimed=%v err=%v", claimedA, err)
	}

	// Simulate stale-job recovery requeuing the job (worker-A "went silent"
	// from the DB's perspective) and worker-B reclaiming it — exactly what
	// reports/recovery.go + the next ClaimJob would do.
	if _, err := s.pool.Exec(ctx, `UPDATE report_jobs SET status='queued', claimed_by=NULL WHERE id=$1`, job.ID); err != nil {
		t.Fatalf("simulate recovery requeue: %v", err)
	}
	claimedB, err := s.ClaimJob(ctx, "worker-B")
	if err != nil || claimedB == nil {
		t.Fatalf("ClaimJob(worker-B): claimed=%v err=%v", claimedB, err)
	}

	// Worker-A's delayed terminal write finally arrives. Before the
	// claimed_by guard this would have unconditionally overwritten worker-B's
	// in-progress job with worker-A's (stale) outcome.
	if err := s.TransitionRunningJob(ctx, job.ID, "worker-A", domain.ReportStatusComplete, nil, nil); err != nil {
		t.Fatalf("TransitionRunningJob (stale worker-A): %v", err)
	}

	got, err := s.GetJob(ctx, job.ID, 1, false)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.Status != domain.ReportStatusRunning {
		t.Fatalf("status = %s, want still running (worker-A's stale write must be a no-op)", got.Status)
	}
	if got.ClaimedBy == nil || *got.ClaimedBy != "worker-B" {
		t.Fatalf("claimed_by = %v, want worker-B (must not be clobbered)", got.ClaimedBy)
	}

	// Worker-B's own (legitimate) terminal write must still succeed.
	if err := s.TransitionRunningJob(ctx, job.ID, "worker-B", domain.ReportStatusComplete, nil, nil); err != nil {
		t.Fatalf("TransitionRunningJob (worker-B): %v", err)
	}
	got, err = s.GetJob(ctx, job.ID, 1, false)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.Status != domain.ReportStatusComplete {
		t.Errorf("status = %s, want complete after worker-B's legitimate transition", got.Status)
	}
}

// TestClaimJobRace creates one queued job and races two goroutines to claim it.
// Exactly one worker should succeed; the other should get nil.
func TestClaimJobRace(t *testing.T) {
	s := openTestStoreForReports(t)
	truncateReportJobs(t, s)
	defer truncateReportJobs(t, s)

	ctx := context.Background()
	s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 1, 1)

	var (
		wg      sync.WaitGroup
		claimed int
		mu      sync.Mutex
	)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		workerID := fmt.Sprintf("worker-%d", i)
		go func(wid string) {
			defer wg.Done()
			job, err := s.ClaimJob(ctx, wid)
			if err != nil {
				t.Logf("ClaimJob error: %v", err)
				return
			}
			if job != nil {
				mu.Lock()
				claimed++
				mu.Unlock()
			}
		}(workerID)
	}
	wg.Wait()

	if claimed != 1 {
		t.Errorf("exactly one worker should claim the job; got %d claims", claimed)
	}
}

// TestRecoverStaleJobs verifies that RecoverStaleJobs resets a stale running
// job with an idempotent progress stage back to queued, but leaves a job in a
// non-idempotent stage alone.
func TestRecoverStaleJobs(t *testing.T) {
	s := openTestStoreForReports(t)
	truncateReportJobs(t, s)
	defer truncateReportJobs(t, s)

	ctx := context.Background()
	past := time.Now().UTC().Add(-2 * time.Hour)
	cutoff := time.Now().UTC().Add(-1 * time.Hour)

	// Job A: stale running with idempotent stage — should be recovered.
	jobA, _ := s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 1, 1)
	s.ClaimJob(ctx, "worker-1") // transitions A to running
	s.pool.Exec(ctx, `UPDATE report_jobs SET updated_at=$1 WHERE id=$2`, past, jobA.ID)

	// Job B: stale running but in non-idempotent stage — must NOT be recovered.
	jobB, _ := s.CreateJob(ctx, makeTestJobReq("weekly_summary"), 1, 1)
	s.ClaimJob(ctx, "worker-2") // transitions B to running
	s.UpdateProgress(ctx, jobB.ID, []byte(`{"stage":"writing_artifact","pct":80}`))
	s.pool.Exec(ctx, `UPDATE report_jobs SET updated_at=$1 WHERE id=$2`, past, jobB.ID)

	n, err := s.RecoverStaleJobs(ctx, cutoff)
	if err != nil {
		t.Fatalf("RecoverStaleJobs: %v", err)
	}
	if n != 1 {
		t.Errorf("expected 1 recovered job, got %d", n)
	}

	gotA, _ := s.GetJob(ctx, jobA.ID, 1, true)
	if gotA.Status != domain.ReportStatusQueued {
		t.Errorf("job A should be queued after recovery, got %s", gotA.Status)
	}
	if gotA.ClaimedBy != nil {
		t.Error("job A claimed_by should be cleared after recovery")
	}

	gotB, _ := s.GetJob(ctx, jobB.ID, 1, true)
	if gotB.Status != domain.ReportStatusRunning {
		t.Errorf("job B in non-idempotent stage should remain running, got %s", gotB.Status)
	}
}
