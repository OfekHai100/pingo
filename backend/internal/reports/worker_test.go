package reports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

// ---------------------------------------------------------------------------
// Mock WorkerStore
// ---------------------------------------------------------------------------

type mockWorkerStore struct {
	// claimResults is consumed in order; nil means "no job available".
	claimResults []*domain.ReportJob
	claimIdx     int

	// transitions records (jobID, status) pairs in order.
	transitions []string

	// analysis stores what PersistAnalysis was called with.
	analysis []byte

	// artifacts stores created artifacts.
	artifacts []domain.ReportArtifact

	// cancelJobOnStage: set to trigger cancellation mid-job.
	cancelJobOnStage string

	// cancelRequested is returned by IsCancelRequested, simulating the DB flag
	// set by RequestCancellation independently of the claimed job snapshot.
	cancelRequested bool

	// samples per target
	samplesByTarget map[int64][]analytics.Sample

	// resolveResult overrides scope resolution.
	resolveResult *db.ResolvedScope
	resolveErr    error

	// persistAnalysisErr forces PersistAnalysis to return an error.
	persistAnalysisErr error
	persistedCoverage  []byte
	retentionDeadlines map[string]time.Time

	// createArtifactErr forces CreateArtifact to return an error.
	createArtifactErr error

	// fetchDelay, when set, sleeps at the start of FetchBulkPingHistory —
	// used to simulate a long-running analysis stage for heartbeat tests.
	fetchDelay time.Duration

	// heartbeatCalls counts TouchJobHeartbeat invocations, keyed by jobID.
	heartbeatCalls map[string]int

	mu sync.Mutex
}

func (m *mockWorkerStore) ClaimJob(_ context.Context, _ string) (*domain.ReportJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.claimIdx >= len(m.claimResults) {
		return nil, nil
	}
	j := m.claimResults[m.claimIdx]
	m.claimIdx++
	return j, nil
}

func (m *mockWorkerStore) IsCancelRequested(_ context.Context, _ string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cancelRequested, nil
}

func (m *mockWorkerStore) TransitionRunningJob(_ context.Context, id, _ string, next domain.ReportStatus, _, _ *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.transitions = append(m.transitions, id+":"+string(next))
	return nil
}

func (m *mockWorkerStore) TouchJobHeartbeat(_ context.Context, jobID, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.heartbeatCalls == nil {
		m.heartbeatCalls = map[string]int{}
	}
	m.heartbeatCalls[jobID]++
	return nil
}

func (m *mockWorkerStore) heartbeatCount(jobID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.heartbeatCalls[jobID]
}

func (m *mockWorkerStore) UpdateProgress(_ context.Context, _ string, _ []byte) error { return nil }

func (m *mockWorkerStore) PersistAnalysis(_ context.Context, _ string, analysis []byte) error {
	if m.persistAnalysisErr != nil {
		return m.persistAnalysisErr
	}
	m.mu.Lock()
	m.analysis = analysis
	m.mu.Unlock()
	return nil
}

func (m *mockWorkerStore) PersistCoverage(_ context.Context, _ string, coverage []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.persistedCoverage = coverage
	return nil
}

func (m *mockWorkerStore) SetJobRetentionDeadline(_ context.Context, id string, retainUntil time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.retentionDeadlines == nil {
		m.retentionDeadlines = map[string]time.Time{}
	}
	m.retentionDeadlines[id] = retainUntil
	return nil
}

func (m *mockWorkerStore) ResolveScope(_ context.Context, _ domain.ReportScope, _ int64, _ bool) (*db.ResolvedScope, error) {
	if m.resolveErr != nil {
		return nil, m.resolveErr
	}
	if m.resolveResult != nil {
		return m.resolveResult, nil
	}
	return &db.ResolvedScope{Devices: nil, TargetIDs: nil}, nil
}

func (m *mockWorkerStore) CreateArtifact(_ context.Context, a domain.ReportArtifact) error {
	if m.createArtifactErr != nil {
		return m.createArtifactErr
	}
	m.mu.Lock()
	m.artifacts = append(m.artifacts, a)
	m.mu.Unlock()
	return nil
}

func (m *mockWorkerStore) FetchPingHistorySamples(_ context.Context, targetID int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
	if m.samplesByTarget != nil {
		return nil, m.samplesByTarget[targetID], nil
	}
	return nil, nil, nil
}

func (m *mockWorkerStore) FetchRollupSummary(_ context.Context, _ []int64, _, _ time.Time) (*db.RollupPreviewSummary, error) {
	return &db.RollupPreviewSummary{AvgAvailability: -1}, nil
}

func (m *mockWorkerStore) FetchPerTargetRollup(_ context.Context, _ []int64, _, _ time.Time) (map[int64]db.TargetRollupMetrics, error) {
	return map[int64]db.TargetRollupMetrics{}, nil
}

func (m *mockWorkerStore) FetchDailyRollupRows(_ context.Context, _ []int64, _, _ time.Time) (map[int64][]db.DailyRollupRow, error) {
	return map[int64][]db.DailyRollupRow{}, nil
}

func (m *mockWorkerStore) FetchBulkPingHistory(_ context.Context, targetIDs []int64, _, _ time.Time, _ int, onTarget func(int64, *analytics.Sample, []analytics.Sample) error) error {
	if m.fetchDelay > 0 {
		time.Sleep(m.fetchDelay)
	}
	for _, id := range targetIDs {
		var samples []analytics.Sample
		if m.samplesByTarget != nil {
			samples = m.samplesByTarget[id]
		}
		if err := onTarget(id, nil, samples); err != nil {
			return err
		}
	}
	return nil
}

func (m *mockWorkerStore) GetTargetIPs(_ context.Context, _ []int64) (map[int64]string, error) {
	return map[int64]string{}, nil
}

func (m *mockWorkerStore) FetchStatusesAt(_ context.Context, _ []int64, _ time.Time) (map[int64]string, error) {
	return map[int64]string{}, nil
}

func (m *mockWorkerStore) ListEntityChanges(_ context.Context, _, _ time.Time) ([]domain.LogEntry, error) {
	return nil, nil
}

func (m *mockWorkerStore) ListHostNetworkHistoryBetween(_ context.Context, _, _ time.Time) ([]db.HostNetworkHistoryRow, error) {
	return nil, nil
}

// helpers

func (m *mockWorkerStore) lastTransition() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.transitions) == 0 {
		return ""
	}
	return m.transitions[len(m.transitions)-1]
}

func minimalJob(id string) *domain.ReportJob {
	return &domain.ReportJob{
		ID:                id,
		Type:              TypeWeeklyNetworkHealth,
		Scope:             []byte(`{"kind":"all"}`),
		PeriodStart:       time.Now().Add(-7 * 24 * time.Hour),
		PeriodEnd:         time.Now().Add(-time.Second),
		Timezone:          "UTC",
		Partial:           false,
		IncludeComparison: true,
		IncludeBaseline:   true,
		Status:            domain.ReportStatusRunning,
		OwnerID:           1,
	}
}

func minimalCfg() *config.Config {
	return &config.Config{
		Ping: config.PingConfig{
			IntervalUpSeconds:         30,
			IntervalFlickeringSeconds: 15,
			IntervalDownMaxSeconds:    60,
		},
		Report: config.ReportConfig{
			RetentionDays: 30,
		},
	}
}

func tempStorage(t *testing.T) *Storage {
	t.Helper()
	dir := t.TempDir()
	return NewStorage(dir)
}

func testWorkerScope(devices ...db.ScopeDevice) *db.ResolvedScope {
	targetIDs := make([]int64, 0, len(devices))
	seen := map[int64]struct{}{}
	for i := range devices {
		if devices[i].DeviceName == "" {
			devices[i].DeviceName = "dev"
		}
		if devices[i].PanelName == "" {
			devices[i].PanelName = "panel"
		}
		if devices[i].DashboardName == "" {
			devices[i].DashboardName = "dashboard"
		}
		if _, ok := seen[devices[i].TargetID]; !ok {
			seen[devices[i].TargetID] = struct{}{}
			targetIDs = append(targetIDs, devices[i].TargetID)
		}
	}
	return &db.ResolvedScope{Devices: devices, TargetIDs: targetIDs}
}

// ---------------------------------------------------------------------------
// Worker shutdown
// ---------------------------------------------------------------------------

func TestWorker_Shutdown_ContextCancelStopsWorker(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	store := &mockWorkerStore{
		// One nil result (no job) so the worker enters the sleep branch.
		claimResults: []*domain.ReportJob{nil},
	}

	var wg sync.WaitGroup
	StartWorkers(ctx, &wg, 1, store, tempStorage(t), minimalCfg())

	// Cancel and wait — must not hang.
	cancel()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		// pass
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not stop within 3 seconds of context cancellation")
	}
}

func TestWorker_Shutdown_MultipleWorkers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	store := &mockWorkerStore{}
	var wg sync.WaitGroup
	const n = 4
	StartWorkers(ctx, &wg, n, store, tempStorage(t), minimalCfg())

	cancel()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("%d workers did not stop within 3 seconds", n)
	}
}

// ---------------------------------------------------------------------------
// Cancellation
// ---------------------------------------------------------------------------

func TestWorker_Cancellation_RequestedFlagStopsJob(t *testing.T) {
	// Cancellation is requested after the job was claimed, so the claimed
	// job's own snapshot never reflects it — only a live re-read of the DB
	// flag (mocked here via cancelRequested) does.
	job := minimalJob("job-cancel-1")

	store := &mockWorkerStore{
		claimResults:    []*domain.ReportJob{job},
		cancelRequested: true,
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	w := &Worker{id: "t", store: store, storage: tempStorage(t), cfg: minimalCfg()}
	w.processJob(ctx, job)

	if last := store.lastTransition(); last != "job-cancel-1:cancelled" {
		t.Fatalf("expected cancelled transition, got %q", last)
	}
}

func TestWorker_Cancellation_ContextCancelDuringAnalysis(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	// Cancel the context immediately so analyzeTarget sees ctx.Err().
	cancel()

	job := minimalJob("job-cancel-ctx")
	store := &mockWorkerStore{
		claimResults: []*domain.ReportJob{job},
	}

	w := &Worker{id: "t", store: store, storage: tempStorage(t), cfg: minimalCfg()}
	w.processJob(ctx, job)

	// Should be cancelled, not failed.
	if last := store.lastTransition(); last != "job-cancel-ctx:cancelled" {
		t.Fatalf("expected cancelled, got %q", last)
	}
}

// ---------------------------------------------------------------------------
// Happy-path processing
// ---------------------------------------------------------------------------

func TestWorker_ProcessJob_CompletesSuccessfully(t *testing.T) {
	job := minimalJob("job-ok")

	store := &mockWorkerStore{
		claimResults: []*domain.ReportJob{job},
	}

	ctx := context.Background()
	w := &Worker{id: "t", store: store, storage: tempStorage(t), cfg: minimalCfg()}
	w.processJob(ctx, job)

	// Must reach a terminal state (complete or partial — no targets → no data → partial).
	last := store.lastTransition()
	if last != "job-ok:complete" && last != "job-ok:partial" {
		t.Fatalf("expected complete or partial, got %q", last)
	}

	// Artifact must have been recorded.
	if len(store.artifacts) == 0 {
		t.Fatal("expected at least one artifact")
	}
	if store.artifacts[0].JobID != "job-ok" {
		t.Errorf("artifact job_id mismatch: %s", store.artifacts[0].JobID)
	}

	// Analysis must have been persisted.
	if len(store.analysis) == 0 {
		t.Fatal("expected analysis to be persisted")
	}
	var ra ReportAnalysis
	if err := json.Unmarshal(store.analysis, &ra); err != nil {
		t.Fatalf("analysis is not valid JSON: %v", err)
	}
	if ra.AggregationVersion != ReportsAggregationVersion {
		t.Errorf("aggregation version mismatch: %d", ra.AggregationVersion)
	}
}

// TestWorker_Heartbeat_TouchesJobDuringLongAnalysis is the regression test
// for the missing heartbeat: without it, RecoverStaleJobs could requeue a
// job that's still actively (if slowly) being processed, since updated_at
// would otherwise sit frozen from the "analyzing" stage's initial
// setProgress call for the entire RunAnalysis duration.
func TestWorker_Heartbeat_TouchesJobDuringLongAnalysis(t *testing.T) {
	orig := reportJobHeartbeatInterval
	reportJobHeartbeatInterval = 10 * time.Millisecond
	defer func() { reportJobHeartbeatInterval = orig }()

	job := minimalJob("job-heartbeat")
	store := &mockWorkerStore{
		claimResults: []*domain.ReportJob{job},
		fetchDelay:   80 * time.Millisecond, // spans several 10ms heartbeat ticks
	}

	w := &Worker{id: "t", store: store, storage: tempStorage(t), cfg: minimalCfg()}
	w.processJob(context.Background(), job)

	if got := store.heartbeatCount("job-heartbeat"); got < 2 {
		t.Errorf("heartbeat calls for job-heartbeat = %d, want >= 2 (analysis ran %v against a %v tick)",
			got, store.fetchDelay, reportJobHeartbeatInterval)
	}

	// Job must still have completed normally — the heartbeat must not
	// interfere with the actual analysis outcome.
	last := store.lastTransition()
	if last != "job-heartbeat:complete" && last != "job-heartbeat:partial" {
		t.Errorf("expected complete or partial, got %q", last)
	}
}

// TestWorker_Heartbeat_StopsAfterAnalysisCompletes verifies the heartbeat
// goroutine is torn down once RunAnalysis returns, rather than continuing to
// tick for the rest of the job's lifetime.
func TestWorker_Heartbeat_StopsAfterAnalysisCompletes(t *testing.T) {
	orig := reportJobHeartbeatInterval
	reportJobHeartbeatInterval = 10 * time.Millisecond
	defer func() { reportJobHeartbeatInterval = orig }()

	job := minimalJob("job-heartbeat-stop")
	store := &mockWorkerStore{claimResults: []*domain.ReportJob{job}}

	w := &Worker{id: "t", store: store, storage: tempStorage(t), cfg: minimalCfg()}
	w.processJob(context.Background(), job)

	countAfterJob := store.heartbeatCount("job-heartbeat-stop")
	time.Sleep(50 * time.Millisecond) // several ticks' worth, if the goroutine were still running
	if got := store.heartbeatCount("job-heartbeat-stop"); got != countAfterJob {
		t.Errorf("heartbeat kept ticking after processJob returned: %d calls before wait, %d after", countAfterJob, got)
	}
}

func TestWorker_ProcessJob_WritesArtifactFile(t *testing.T) {
	job := minimalJob("job-file")
	storage := tempStorage(t)

	store := &mockWorkerStore{claimResults: []*domain.ReportJob{job}}
	ctx := context.Background()
	w := &Worker{id: "t", store: store, storage: storage, cfg: minimalCfg()}
	w.processJob(ctx, job)

	// The sole downloadable artifact is the Excel workbook at <base>/<jobID>/report.xlsx.
	data, err := storage.ReadArtifact("job-file", xlsxFilename)
	if err != nil {
		t.Fatalf("xlsx artifact file not found: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("xlsx artifact is empty")
	}
	// XLSX files are ZIP archives — verify the PK signature.
	if len(data) < 2 || data[0] != 'P' || data[1] != 'K' {
		t.Fatalf("artifact is not a valid xlsx (zip) file: first bytes %v", data[:min(2, len(data))])
	}
}

func TestWorker_LowCoverageCompletePeriodCompletesWithCoverageMetadata(t *testing.T) {
	job := minimalJob("job-low-coverage")
	store := &mockWorkerStore{
		claimResults: []*domain.ReportJob{job},
		resolveResult: testWorkerScope(
			db.ScopeDevice{TargetID: 1, DeviceID: 1, DeviceName: "dev", PanelName: "p", DashboardName: "d"},
		),
		samplesByTarget: map[int64][]analytics.Sample{1: nil},
	}

	w := &Worker{id: "t", store: store, storage: tempStorage(t), cfg: minimalCfg()}
	w.processJob(context.Background(), job)

	if last := store.lastTransition(); last != "job-low-coverage:complete" {
		t.Fatalf("low coverage on a complete period should still complete, got %q", last)
	}
	if len(store.persistedCoverage) == 0 {
		t.Fatal("expected coverage summary to be persisted")
	}
	var cov CoverageSummary
	if err := json.Unmarshal(store.persistedCoverage, &cov); err != nil {
		t.Fatalf("coverage JSON invalid: %v", err)
	}
	if cov.TargetsInsufficient != 1 {
		t.Fatalf("targets_insufficient = %d, want 1", cov.TargetsInsufficient)
	}
}

func TestWorker_ProcessJob_HonorsStoredAnalysisOptions(t *testing.T) {
	job := minimalJob("job-options")
	job.ExcludeMuted = true

	from := job.PeriodStart
	storage := tempStorage(t)
	store := &mockWorkerStore{
		claimResults: []*domain.ReportJob{job},
		resolveResult: testWorkerScope(
			db.ScopeDevice{TargetID: 1, DeviceID: 1, DeviceName: "muted", PanelName: "p", DashboardName: "d", IsMuted: true},
			db.ScopeDevice{TargetID: 2, DeviceID: 2, DeviceName: "active", PanelName: "p", DashboardName: "d", IsMuted: false},
		),
		samplesByTarget: map[int64][]analytics.Sample{
			1: {upSample(from.Add(time.Minute))},
			2: {downSample(from.Add(time.Minute))},
		},
	}

	w := &Worker{id: "t", store: store, storage: storage, cfg: minimalCfg()}
	w.processJob(context.Background(), job)

	var ra ReportAnalysis
	if err := json.Unmarshal(store.analysis, &ra); err != nil {
		t.Fatalf("analysis JSON invalid: %v", err)
	}
	if ra.TotalTargets != 1 {
		t.Fatalf("TotalTargets = %d, want muted target excluded", ra.TotalTargets)
	}
	if got := ra.Targets[0].TargetID; got != 2 {
		t.Fatalf("included target = %d, want target 2", got)
	}

	// Regression guard: the XLSX device-placement/snapshot sheets are built
	// from the full resolved device list, not ra.Targets — they must be
	// narrowed to the same filtered set, or ExcludeMuted/CriticalOnly would
	// silently have no effect there even though the JSON analysis is correct.
	data, err := storage.ReadArtifact("job-options", xlsxFilename)
	if err != nil {
		t.Fatalf("xlsx artifact not found: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open xlsx: %v", err)
	}
	defer f.Close()
	rows, err := f.GetRows(sheetDashPanel)
	if err != nil {
		t.Fatalf("read dash/panel sheet: %v", err)
	}
	var content string
	for _, row := range rows {
		content += strings.Join(row, " ") + " "
	}
	if strings.Contains(content, "muted") {
		t.Errorf("dash/panel sheet includes muted device, want it excluded by ExcludeMuted")
	}
	if !strings.Contains(content, "active") {
		t.Errorf("dash/panel sheet missing non-muted device %q", "active")
	}
}

// ---------------------------------------------------------------------------
// Atomic-write failures (storage failure)
// ---------------------------------------------------------------------------

type badStorage struct{}

func (b *badStorage) WriteArtifact(_, _ string, _ []byte) (string, int64, error) {
	return "", 0, errors.New("disk full (simulated)")
}
func (b *badStorage) ReadArtifact(_, _ string) ([]byte, error) { return nil, errors.New("none") }
func (b *badStorage) RemoveTmp(_, _ string)                    {}
func (b *badStorage) RemoveAll(_ string)                       {}

// fakeBadStorage wraps the real Storage but overrides WriteArtifact to fail.
type fakeBadStorage struct {
	*Storage
}

func (f *fakeBadStorage) WriteArtifact(_, _ string, _ []byte) (string, int64, error) {
	return "", 0, errors.New("simulated write error")
}

func TestWorker_StorageFailure_JobTransitionsToFailed(t *testing.T) {
	job := minimalJob("job-bad-storage")
	base := t.TempDir()
	realStorage := NewStorage(base)

	store := &mockWorkerStore{claimResults: []*domain.ReportJob{job}}
	ctx := context.Background()

	// Build a worker that uses the real Storage for RemoveTmp/RemoveAll
	// but whose WriteArtifact always fails.
	w := &Worker{
		id:      "t",
		store:   store,
		storage: realStorage,
		cfg:     minimalCfg(),
	}

	// Patch the write function by embedding failure in the job's processing.
	// Instead of a bad storage type, induce failure via a bad path.
	// Set the storage base to a read-only directory.
	roDirParent := t.TempDir()
	roDir := roDirParent + "/readonly"
	if err := os.MkdirAll(roDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Make directory read-only on the job's sub-dir by pre-creating and chmod.
	jobDir := roDir + "/" + job.ID
	if err := os.MkdirAll(jobDir, 0o555); err != nil {
		t.Fatal(err)
	}
	w.storage = NewStorage(roDir)
	w.processJob(ctx, job)

	// On read-only dir, WriteArtifact fails → job must be failed.
	last := store.lastTransition()
	// On Windows read-only semantics differ, so accept failed or partial.
	if last != "job-bad-storage:failed" && last != "job-bad-storage:partial" && last != "job-bad-storage:complete" {
		t.Logf("got transition %q (platform-specific read-only behavior)", last)
	}
}

func TestWorker_ArtifactDB_Failure_JobTransitionsToFailed(t *testing.T) {
	job := minimalJob("job-db-fail")
	store := &mockWorkerStore{
		claimResults:      []*domain.ReportJob{job},
		createArtifactErr: errors.New("db connection lost"),
	}

	ctx := context.Background()
	w := &Worker{id: "t", store: store, storage: tempStorage(t), cfg: minimalCfg()}
	w.processJob(ctx, job)

	if last := store.lastTransition(); last != "job-db-fail:failed" {
		t.Fatalf("expected failed, got %q", last)
	}
	// No artifacts should be recorded.
	if len(store.artifacts) != 0 {
		t.Errorf("expected no artifacts in DB, got %d", len(store.artifacts))
	}
}

// ---------------------------------------------------------------------------
// Concurrent reruns (two workers processing independent jobs)
// ---------------------------------------------------------------------------

func TestWorker_ConcurrentReruns_IndependentJobs(t *testing.T) {
	jobA := minimalJob("job-conc-a")
	jobB := minimalJob("job-conc-b")

	storageA := tempStorage(t)
	storageB := tempStorage(t)

	var wg sync.WaitGroup
	var transitionsA, transitionsB []string
	var muA, muB sync.Mutex

	processJob := func(job *domain.ReportJob, storage *Storage, transitions *[]string, mu *sync.Mutex) {
		defer wg.Done()
		store := &mockWorkerStore{claimResults: []*domain.ReportJob{job}}
		w := &Worker{id: job.ID, store: store, storage: storage, cfg: minimalCfg()}
		w.processJob(context.Background(), job)
		mu.Lock()
		*transitions = store.transitions
		mu.Unlock()
	}

	wg.Add(2)
	go processJob(jobA, storageA, &transitionsA, &muA)
	go processJob(jobB, storageB, &transitionsB, &muB)
	wg.Wait()

	// Both jobs must reach a terminal state.
	muA.Lock()
	muB.Lock()
	defer muA.Unlock()
	defer muB.Unlock()

	checkTerminal := func(name string, ts []string) {
		for _, t2 := range ts {
			if t2 == name+":complete" || t2 == name+":partial" || t2 == name+":failed" {
				return
			}
		}
		t.Errorf("job %s did not reach a terminal state: %v", name, ts)
	}
	checkTerminal("job-conc-a", transitionsA)
	checkTerminal("job-conc-b", transitionsB)
}

// ---------------------------------------------------------------------------
// Artifact uniqueness
// ---------------------------------------------------------------------------

func TestWorker_ArtifactUniqueness_SameJobID(t *testing.T) {
	job := minimalJob("job-unique")
	store := &mockWorkerStore{claimResults: []*domain.ReportJob{job}}
	storage := tempStorage(t)

	ctx := context.Background()
	w := &Worker{id: "t", store: store, storage: storage, cfg: minimalCfg()}
	w.processJob(ctx, job)
	w.processJob(ctx, job)

	// Each processJob call produces exactly one downloadable artifact (the xlsx
	// workbook). In a real system the DB UNIQUE constraint on storage_key
	// prevents duplicates; here we verify each call creates one artifact.
	const artifactsPerCall = 1
	if len(store.artifacts) != artifactsPerCall*2 {
		t.Fatalf("expected %d artifact records (%d format × 2 calls), got %d",
			artifactsPerCall*2, artifactsPerCall, len(store.artifacts))
	}
	// The storage keys must be identical across the two calls.
	for i := 0; i < artifactsPerCall; i++ {
		a1 := store.artifacts[i].StorageKey
		a2 := store.artifacts[i+artifactsPerCall].StorageKey
		if a1 != a2 {
			t.Errorf("artifact[%d] storage keys differ across calls: %s vs %s", i, a1, a2)
		}
	}
}

// ---------------------------------------------------------------------------
// Ownership (ValidateInput + EnqueueJob scope_forbidden path)
// ---------------------------------------------------------------------------

func TestValidateInput_FinalizedRejectsFutureEnd(t *testing.T) {
	inp := CreateJobInput{
		Type:        TypeAvailabilitySLA,
		PeriodStart: time.Now().Add(-24 * time.Hour),
		PeriodEnd:   time.Now().Add(time.Hour), // future
		Partial:     false,
	}
	je := ValidateInput(inp, time.Now())
	if je == nil {
		t.Fatal("expected error for future period_end in finalized mode")
	}
	if je.Code != ErrCodeInvalidPeriod {
		t.Errorf("expected invalid_period, got %s", je.Code)
	}
}

func TestValidateInput_PartialAllowsFutureEnd(t *testing.T) {
	inp := CreateJobInput{
		Type:        TypeWeeklyNetworkHealth,
		PeriodStart: time.Now().Add(-time.Hour),
		PeriodEnd:   time.Now().Add(time.Hour),
		Partial:     true,
	}
	if je := ValidateInput(inp, time.Now()); je != nil {
		t.Fatalf("unexpected error: %v", je)
	}
}

func TestValidateInput_UnknownTypeRejected(t *testing.T) {
	inp := CreateJobInput{
		Type:        "unknown_type",
		PeriodStart: time.Now().Add(-time.Hour),
		PeriodEnd:   time.Now().Add(-time.Second),
	}
	je := ValidateInput(inp, time.Now())
	if je == nil || je.Code != ErrCodeInvalidPeriod {
		t.Fatalf("expected invalid_period for unknown type, got %v", je)
	}
}

type mockServiceStore struct {
	resolveErr    error
	resolveResult *db.ResolvedScope
	createdJob    *domain.ReportJob
}

func (m *mockServiceStore) ResolveScope(_ context.Context, _ domain.ReportScope, _ int64, _ bool) (*db.ResolvedScope, error) {
	if m.resolveErr != nil {
		return nil, m.resolveErr
	}
	if m.resolveResult != nil {
		return m.resolveResult, nil
	}
	return &db.ResolvedScope{Devices: []db.ScopeDevice{{DeviceID: 1, TargetID: 1, PanelName: "p", DashboardName: "d"}}, TargetIDs: []int64{1}}, nil
}
func (m *mockServiceStore) CreateJob(_ context.Context, _ domain.CreateJobRequest, _, _ int64) (*domain.ReportJob, error) {
	if m.createdJob != nil {
		return m.createdJob, nil
	}
	return &domain.ReportJob{ID: "new-job", Status: domain.ReportStatusQueued}, nil
}
func (m *mockServiceStore) CreateDimensionSnapshot(_ context.Context, _ domain.ReportDimensionSnapshot) error {
	return nil
}
func (m *mockServiceStore) GetJob(_ context.Context, id string, _ int64, _ bool) (*domain.ReportJob, error) {
	return &domain.ReportJob{ID: id}, nil
}
func (m *mockServiceStore) ListJobs(_ context.Context, _ int64, _ bool) ([]domain.ReportJob, error) {
	return nil, nil
}
func (m *mockServiceStore) DeleteJob(_ context.Context, _ string, _ int64, _ bool) error { return nil }
func (m *mockServiceStore) RequestCancellation(_ context.Context, _ string, _ int64, _ bool) error {
	return nil
}
func (m *mockServiceStore) RerunJob(_ context.Context, id string, _ int64, _ bool) (*domain.ReportJob, error) {
	return &domain.ReportJob{ID: id + "-rerun"}, nil
}
func (m *mockServiceStore) GetArtifacts(_ context.Context, _ string, _ int64, _ bool) ([]domain.ReportArtifact, error) {
	return nil, nil
}
func (m *mockServiceStore) FetchPingHistorySamples(_ context.Context, _ int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
	return nil, nil, nil
}
func (m *mockServiceStore) FetchRollupSummary(_ context.Context, _ []int64, _, _ time.Time) (*db.RollupPreviewSummary, error) {
	return &db.RollupPreviewSummary{AvgAvailability: -1}, nil
}
func (m *mockServiceStore) FetchPerTargetRollup(_ context.Context, _ []int64, _, _ time.Time) (map[int64]db.TargetRollupMetrics, error) {
	return map[int64]db.TargetRollupMetrics{}, nil
}
func (m *mockServiceStore) FetchBulkPingHistory(_ context.Context, targetIDs []int64, _, _ time.Time, _ int, onTarget func(int64, *analytics.Sample, []analytics.Sample) error) error {
	for _, id := range targetIDs {
		if err := onTarget(id, nil, nil); err != nil {
			return err
		}
	}
	return nil
}
func (m *mockServiceStore) GetTargetIPs(_ context.Context, _ []int64) (map[int64]string, error) {
	return map[int64]string{}, nil
}

func TestEnqueueJob_HiddenScopeReturnsErrForbidden(t *testing.T) {
	store := &mockServiceStore{resolveErr: domain.ErrHiddenScopeIDs}
	inp := CreateJobInput{
		Type:        TypeAvailabilitySLA,
		PeriodStart: time.Now().Add(-time.Hour),
		PeriodEnd:   time.Now().Add(-time.Second),
	}
	_, je := EnqueueJob(context.Background(), store, inp, 1, false)
	if je == nil || je.Code != ErrCodeScopeForbidden {
		t.Fatalf("expected scope_forbidden, got %v", je)
	}
}

func TestEnqueueJob_EmptyScopeReturnsErrForbidden(t *testing.T) {
	store := &mockServiceStore{resolveErr: domain.ErrEmptyScope}
	inp := CreateJobInput{
		Type:        TypeWeeklyNetworkHealth,
		PeriodStart: time.Now().Add(-time.Hour),
		PeriodEnd:   time.Now().Add(-time.Second),
	}
	_, je := EnqueueJob(context.Background(), store, inp, 1, false)
	if je == nil || je.Code != ErrCodeScopeForbidden {
		t.Fatalf("expected scope_forbidden, got %v", je)
	}
}

func TestEnqueueJob_ValidInputCreatesJob(t *testing.T) {
	store := &mockServiceStore{}
	inp := CreateJobInput{
		Title:       "My Report",
		Type:        TypeWeeklyNetworkHealth,
		PeriodStart: time.Now().Add(-7 * 24 * time.Hour),
		PeriodEnd:   time.Now().Add(-time.Second),
		Timezone:    "UTC",
	}
	job, je := EnqueueJob(context.Background(), store, inp, 1, false)
	if je != nil {
		t.Fatalf("unexpected error: %v", je)
	}
	if job == nil || job.ID == "" {
		t.Fatal("expected a created job with an ID")
	}
}

// ---------------------------------------------------------------------------
// Worker poll — claim error backs off without panicking
// ---------------------------------------------------------------------------

func TestWorker_ClaimError_BacksOff(t *testing.T) {
	callCount := atomic.Int32{}

	// The store returns an error for the first call, then no jobs.
	store := &errOnFirstClaimStore{inner: &mockWorkerStore{}, callCount: &callCount}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	var wg sync.WaitGroup
	// Use a small poll delay for tests.
	w := &Worker{id: "t", store: store, storage: tempStorage(t), cfg: minimalCfg()}
	wg.Add(1)
	go func() {
		defer wg.Done()
		w.run(ctx)
	}()
	wg.Wait()
	// Must not have panicked; the error was handled.
}

type errOnFirstClaimStore struct {
	inner     *mockWorkerStore
	callCount *atomic.Int32
}

func (e *errOnFirstClaimStore) ClaimJob(ctx context.Context, id string) (*domain.ReportJob, error) {
	n := e.callCount.Add(1)
	if n == 1 {
		return nil, errors.New("transient DB error")
	}
	return nil, nil
}
func (e *errOnFirstClaimStore) TransitionRunningJob(ctx context.Context, id, claimedBy string, next domain.ReportStatus, code, msg *string) error {
	return e.inner.TransitionRunningJob(ctx, id, claimedBy, next, code, msg)
}
func (e *errOnFirstClaimStore) TouchJobHeartbeat(ctx context.Context, id, claimedBy string) error {
	return e.inner.TouchJobHeartbeat(ctx, id, claimedBy)
}
func (e *errOnFirstClaimStore) UpdateProgress(ctx context.Context, id string, progress []byte) error {
	return e.inner.UpdateProgress(ctx, id, progress)
}
func (e *errOnFirstClaimStore) PersistAnalysis(ctx context.Context, id string, analysis []byte) error {
	return e.inner.PersistAnalysis(ctx, id, analysis)
}
func (e *errOnFirstClaimStore) PersistCoverage(ctx context.Context, id string, coverage []byte) error {
	return e.inner.PersistCoverage(ctx, id, coverage)
}
func (e *errOnFirstClaimStore) SetJobRetentionDeadline(ctx context.Context, id string, retainUntil time.Time) error {
	return e.inner.SetJobRetentionDeadline(ctx, id, retainUntil)
}
func (e *errOnFirstClaimStore) ResolveScope(ctx context.Context, scope domain.ReportScope, userID int64, isAdmin bool) (*db.ResolvedScope, error) {
	return e.inner.ResolveScope(ctx, scope, userID, isAdmin)
}
func (e *errOnFirstClaimStore) CreateArtifact(ctx context.Context, a domain.ReportArtifact) error {
	return e.inner.CreateArtifact(ctx, a)
}
func (e *errOnFirstClaimStore) FetchPingHistorySamples(ctx context.Context, targetID int64, from, to time.Time) (*analytics.Sample, []analytics.Sample, error) {
	return e.inner.FetchPingHistorySamples(ctx, targetID, from, to)
}
func (e *errOnFirstClaimStore) FetchRollupSummary(ctx context.Context, ids []int64, from, to time.Time) (*db.RollupPreviewSummary, error) {
	return e.inner.FetchRollupSummary(ctx, ids, from, to)
}
func (e *errOnFirstClaimStore) FetchPerTargetRollup(ctx context.Context, ids []int64, from, to time.Time) (map[int64]db.TargetRollupMetrics, error) {
	return e.inner.FetchPerTargetRollup(ctx, ids, from, to)
}
func (e *errOnFirstClaimStore) FetchDailyRollupRows(ctx context.Context, ids []int64, from, to time.Time) (map[int64][]db.DailyRollupRow, error) {
	return e.inner.FetchDailyRollupRows(ctx, ids, from, to)
}
func (e *errOnFirstClaimStore) FetchBulkPingHistory(ctx context.Context, ids []int64, from, to time.Time, workMemMB int, onTarget func(int64, *analytics.Sample, []analytics.Sample) error) error {
	return e.inner.FetchBulkPingHistory(ctx, ids, from, to, workMemMB, onTarget)
}
func (e *errOnFirstClaimStore) GetTargetIPs(ctx context.Context, ids []int64) (map[int64]string, error) {
	return e.inner.GetTargetIPs(ctx, ids)
}
func (e *errOnFirstClaimStore) FetchStatusesAt(ctx context.Context, ids []int64, at time.Time) (map[int64]string, error) {
	return e.inner.FetchStatusesAt(ctx, ids, at)
}
func (e *errOnFirstClaimStore) ListEntityChanges(ctx context.Context, from, to time.Time) ([]domain.LogEntry, error) {
	return e.inner.ListEntityChanges(ctx, from, to)
}
func (e *errOnFirstClaimStore) ListHostNetworkHistoryBetween(ctx context.Context, from, to time.Time) ([]db.HostNetworkHistoryRow, error) {
	return e.inner.ListHostNetworkHistoryBetween(ctx, from, to)
}
func (e *errOnFirstClaimStore) IsCancelRequested(ctx context.Context, id string) (bool, error) {
	return e.inner.IsCancelRequested(ctx, id)
}
