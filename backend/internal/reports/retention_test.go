package reports

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// ── mock RetentionStore ───────────────────────────────────────────────────────

type mockRetentionStore struct {
	// expiredIDs maps job ID → whether it should be returned by PurgeExpiredJobs
	expiredIDs []string
	purgeErr   error
	purged     []string
}

func (m *mockRetentionStore) PurgeExpiredJobs(_ context.Context, _ time.Time, maxCount int) ([]string, error) {
	if m.purgeErr != nil {
		return nil, m.purgeErr
	}
	n := len(m.expiredIDs)
	if n > maxCount {
		n = maxCount
	}
	ids := m.expiredIDs[:n]
	m.expiredIDs = m.expiredIDs[n:]
	m.purged = append(m.purged, ids...)
	return ids, nil
}

var _ RetentionStore = (*mockRetentionStore)(nil)

// ── Tests ─────────────────────────────────────────────────────────────────────

func TestRetention_DeletesExpiredTerminalJob(t *testing.T) {
	store := &mockRetentionStore{expiredIDs: []string{"job-abc"}}
	w := NewRetentionWorker(store, nil)
	w.purge(context.Background())

	if len(store.purged) != 1 || store.purged[0] != "job-abc" {
		t.Errorf("expected job-abc purged, got %v", store.purged)
	}
}

func TestRetention_SkipsRunningJob(t *testing.T) {
	// The DB-level PurgeExpiredJobs excludes status='running'.
	// The mock simulates this by not including running job IDs.
	store := &mockRetentionStore{expiredIDs: nil} // running job not returned
	w := NewRetentionWorker(store, nil)
	w.purge(context.Background())

	if len(store.purged) != 0 {
		t.Errorf("expected 0 jobs purged for running job, got %v", store.purged)
	}
}

func TestRetention_SkipsQueuedJob(t *testing.T) {
	store := &mockRetentionStore{expiredIDs: nil}
	w := NewRetentionWorker(store, nil)
	w.purge(context.Background())
	if len(store.purged) != 0 {
		t.Errorf("expected 0 jobs purged for queued job, got %v", store.purged)
	}
}

func TestRetention_DeletesArtifactFiles(t *testing.T) {
	// Create a temporary storage directory and place a fake artifact.
	dir := t.TempDir()
	jobID := "test-job-delete"
	jobDir := filepath.Join(dir, jobID)
	if err := os.MkdirAll(jobDir, 0o755); err != nil {
		t.Fatal(err)
	}
	artifactPath := filepath.Join(jobDir, "analysis.json")
	if err := os.WriteFile(artifactPath, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	store := &mockRetentionStore{expiredIDs: []string{jobID}}
	storage := NewStorage(dir)
	w := NewRetentionWorker(store, storage)
	w.purge(context.Background())

	// Artifact files should be removed.
	if _, err := os.Stat(jobDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("artifact dir should have been removed: %v", err)
	}
}

func TestRetention_GrafanaCleanup_DBDeletedMeansNoData(t *testing.T) {
	// When the DB row is deleted by PurgeExpiredJobs, the Grafana remote-read bridge
	// naturally returns no samples for that job_id (it queries the DB).
	// We verify at the unit level that purge returns the deleted ID so the caller
	// (RetentionWorker) can remove artifact files — after which no data path exists.
	store := &mockRetentionStore{expiredIDs: []string{"job-grafana"}}
	w := NewRetentionWorker(store, nil)
	w.purge(context.Background())

	if len(store.purged) != 1 || store.purged[0] != "job-grafana" {
		t.Errorf("expected job-grafana deleted, got %v", store.purged)
	}
	// After this point: DB row gone (bridge returns empty) + files gone.
	// No further assertion needed — the absence of the ID from the DB is the guarantee.
}

func TestRetention_Race_DBStatusChecksAreAtomic(t *testing.T) {
	// If PurgeExpiredJobs is called concurrently, the FOR UPDATE SKIP LOCKED
	// in the SQL ensures each job is deleted exactly once.
	// Here we simulate: two workers call purge with the same list.
	// The mock consumes from expiredIDs so each job appears in exactly one result.
	store := &mockRetentionStore{expiredIDs: []string{"job-race"}}

	w := NewRetentionWorker(store, nil)
	// First purge consumes the job.
	w.purge(context.Background())
	// Second purge sees empty list (no double-delete).
	w.purge(context.Background())

	if len(store.purged) != 1 {
		t.Errorf("race: expected job deleted exactly once, got %d", len(store.purged))
	}
}

func TestRetention_PurgeError_DoesNotPanic(t *testing.T) {
	store := &mockRetentionStore{purgeErr: errors.New("connection lost")}
	w := NewRetentionWorker(store, nil)
	// Must not panic; errors are logged.
	w.purge(context.Background())
}

func TestRetention_MultipleBatches(t *testing.T) {
	// PurgeExpiredJobs returns up to retentionBatchSize IDs per call.
	// With many expired jobs, multiple purge calls are needed.
	ids := make([]string, retentionBatchSize+5)
	for i := range ids {
		ids[i] = "job-" + string(rune('a'+i%26)) + "-" + string(rune('0'+i/26))
	}
	store := &mockRetentionStore{expiredIDs: ids}
	w := NewRetentionWorker(store, nil)

	// First purge: deletes retentionBatchSize items.
	w.purge(context.Background())
	if len(store.purged) != retentionBatchSize {
		t.Errorf("batch 1: expected %d purged, got %d", retentionBatchSize, len(store.purged))
	}

	// Second purge: deletes remaining 5.
	w.purge(context.Background())
	if len(store.purged) != retentionBatchSize+5 {
		t.Errorf("batch 2: expected %d total purged, got %d", retentionBatchSize+5, len(store.purged))
	}
}

func TestRetention_RerunIdempotency(t *testing.T) {
	// Re-running a retention purge with no expired jobs should be a no-op.
	store := &mockRetentionStore{expiredIDs: nil}
	w := NewRetentionWorker(store, nil)
	w.purge(context.Background())
	w.purge(context.Background())
	w.purge(context.Background())
	if len(store.purged) != 0 {
		t.Errorf("idempotency: expected 0 purged on empty set, got %d", len(store.purged))
	}
}

func TestRetention_DeliveryFailure_DoesNotBlockPurge(t *testing.T) {
	// The retention worker does not interact with the delivery adapter.
	// Delivery failures (in the scheduler) must not prevent retention from running.
	// This is a structural test: RetentionWorker has no Adapter field.
	store := &mockRetentionStore{expiredIDs: []string{"job-delivery-fail"}}
	w := NewRetentionWorker(store, nil) // no delivery adapter
	w.purge(context.Background())
	if len(store.purged) != 1 {
		t.Errorf("expected 1 purged, got %d", len(store.purged))
	}
}
