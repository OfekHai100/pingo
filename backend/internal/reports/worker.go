package reports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

const (
	workerPollDelay  = 5 * time.Second
	reportJobTimeout = 30 * time.Minute
	terminalTimeout  = 10 * time.Second
)

// reportJobHeartbeatInterval is how often TouchJobHeartbeat refreshes
// updated_at during RunAnalysis — the one long-running call with no natural
// progress-stage boundary of its own. Far below both staleRecoveryInterval
// (1 minute, how often recovery.go scans) and staleRunningJobAge
// (reportJobTimeout+5m) so a live worker's heartbeat always lands well
// before the job could be mistaken for dead. A var (not const) so tests can
// lower it instead of waiting out the real interval.
var reportJobHeartbeatInterval = 30 * time.Second

// WorkerStore is the db.Store subset required by the report worker.
type WorkerStore interface {
	// Analysis samples (from Store in analysis.go).
	FetchPingHistorySamples(ctx context.Context, targetID int64, from, to time.Time) (*analytics.Sample, []analytics.Sample, error)
	FetchRollupSummary(ctx context.Context, targetIDs []int64, from, to time.Time) (*db.RollupPreviewSummary, error)
	FetchPerTargetRollup(ctx context.Context, targetIDs []int64, from, to time.Time) (map[int64]db.TargetRollupMetrics, error)
	FetchBulkPingHistory(ctx context.Context, targetIDs []int64, from, to time.Time, workMemMB int, onTarget func(int64, *analytics.Sample, []analytics.Sample) error) error
	FetchDailyRollupRows(ctx context.Context, targetIDs []int64, from, to time.Time) (map[int64][]db.DailyRollupRow, error)
	GetTargetIPs(ctx context.Context, targetIDs []int64) (map[int64]string, error)
	FetchStatusesAt(ctx context.Context, targetIDs []int64, at time.Time) (map[int64]string, error)

	// Job workflow.
	ClaimJob(ctx context.Context, workerID string) (*domain.ReportJob, error)
	IsCancelRequested(ctx context.Context, id string) (bool, error)
	TransitionRunningJob(ctx context.Context, id, claimedBy string, next domain.ReportStatus, errorCode, errorMessage *string) error
	TouchJobHeartbeat(ctx context.Context, id, claimedBy string) error
	UpdateProgress(ctx context.Context, id string, progress []byte) error
	PersistAnalysis(ctx context.Context, id string, analysis []byte) error
	PersistCoverage(ctx context.Context, id string, coverage []byte) error
	SetJobRetentionDeadline(ctx context.Context, id string, retainUntil time.Time) error

	// Scope resolution.
	ResolveScope(ctx context.Context, scope domain.ReportScope, userID int64, isAdmin bool) (*db.ResolvedScope, error)

	// Artifact persistence.
	CreateArtifact(ctx context.Context, a domain.ReportArtifact) error

	// Change history for the configuration-changes sheet.
	ListEntityChanges(ctx context.Context, from, to time.Time) ([]domain.LogEntry, error)

	// Gateway/domain-controller status transitions for the host-network-events sheet.
	ListHostNetworkHistoryBetween(ctx context.Context, from, to time.Time) ([]db.HostNetworkHistoryRow, error)
}

// Worker processes queued report jobs one at a time.
type Worker struct {
	id      string
	store   WorkerStore
	storage *Storage
	cfg     *config.Config
}

// StartWorkers starts n workers that each add 1 to wg and call wg.Done when
// they exit.  Workers stop cleanly when ctx is cancelled.
func StartWorkers(ctx context.Context, wg *sync.WaitGroup, n int, store WorkerStore, storage *Storage, cfg *config.Config) {
	for i := 0; i < n; i++ {
		w := &Worker{
			id:      fmt.Sprintf("report-worker-%d", i),
			store:   store,
			storage: storage,
			cfg:     cfg,
		}
		wg.Add(1)
		go func(w *Worker) {
			defer wg.Done()
			w.run(ctx)
		}(w)
	}
}

func (w *Worker) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		job, err := w.store.ClaimJob(ctx, w.id)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return
			}
			log.Printf("report %s: claim error: %v", w.id, err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(workerPollDelay):
			}
			continue
		}

		if job == nil {
			// No queued jobs — back off.
			select {
			case <-ctx.Done():
				return
			case <-time.After(workerPollDelay):
			}
			continue
		}

		activeJobs.Add(1)
		jobCtx, cancel := context.WithTimeout(ctx, reportJobTimeout)
		w.processJob(jobCtx, job)
		cancel()
		activeJobs.Add(-1)
	}
}

// activeJobs tracks report jobs currently being processed across all
// workers in this process. Consulted by the rollup package's nightly
// partition-compaction job (mem-reduction-plan.md Step 1): compaction
// defers while a report is running, since report temp files can appear
// after the compaction disk-space gate has already run and would be
// invisible to its arithmetic.
var activeJobs atomic.Int32

// ActiveJobCount returns the number of report jobs currently being
// processed by this process's worker pool.
func ActiveJobCount() int32 {
	return activeJobs.Load()
}

type progressMsg struct {
	Stage   string `json:"stage"`
	Message string `json:"message,omitempty"`
}

func (w *Worker) setProgress(ctx context.Context, jobID, stage, msg string) {
	b, _ := json.Marshal(progressMsg{Stage: stage, Message: msg})
	_ = w.store.UpdateProgress(ctx, jobID, b)
}

// startHeartbeat periodically touches updated_at for jobID while the
// returned stop func has not yet been called — see TouchJobHeartbeat for
// why this is needed around RunAnalysis specifically. Safe to call stop
// multiple times; it always waits for the heartbeat goroutine to exit
// before returning, so callers can rely on no further heartbeat writes
// landing after stop returns.
func (w *Worker) startHeartbeat(ctx context.Context, jobID string) (stop func()) {
	hbCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(reportJobHeartbeatInterval)
		defer t.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-t.C:
				if err := w.store.TouchJobHeartbeat(hbCtx, jobID, w.id); err != nil && hbCtx.Err() == nil {
					log.Printf("report %s: job=%s heartbeat error (non-fatal): %v", w.id, jobID, err)
				}
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
}

func (w *Worker) failJob(ctx context.Context, jobID, code, msg string) {
	c, m := code, msg
	tctx, cancel := terminalContext(ctx)
	defer cancel()
	_ = w.store.TransitionRunningJob(tctx, jobID, w.id, domain.ReportStatusFailed, &c, &m)
	w.setRetentionDeadline(tctx, jobID)
	w.storage.RemoveAll(jobID)
}

func terminalContext(parent context.Context) (context.Context, context.CancelFunc) {
	if parent != nil && parent.Err() == nil {
		return context.WithTimeout(parent, terminalTimeout)
	}
	return context.WithTimeout(context.Background(), terminalTimeout)
}

func (w *Worker) cancelJob(ctx context.Context, jobID string) {
	tctx, cancel := terminalContext(ctx)
	defer cancel()
	_ = w.store.TransitionRunningJob(tctx, jobID, w.id, domain.ReportStatusCancelled, nil, nil)
	w.setRetentionDeadline(tctx, jobID)
}

func (w *Worker) setRetentionDeadline(ctx context.Context, jobID string) {
	if w.cfg == nil || w.cfg.Report.RetentionDays <= 0 {
		return
	}
	retainUntil := time.Now().UTC().AddDate(0, 0, w.cfg.Report.RetentionDays)
	if err := w.store.SetJobRetentionDeadline(ctx, jobID, retainUntil); err != nil {
		log.Printf("report %s: job=%s retention deadline (non-fatal): %v", w.id, jobID, err)
	}
}

// checkCancelled re-reads cancel_requested from the DB and, if set, transitions
// the job to cancelled and returns true. job.CancelRequested itself is only a
// claim-time snapshot and never reflects a cancellation requested afterward.
func (w *Worker) checkCancelled(ctx context.Context, jobID string) bool {
	cancelled, err := w.store.IsCancelRequested(ctx, jobID)
	if err != nil {
		log.Printf("report %s: job=%s cancel check error (non-fatal): %v", w.id, jobID, err)
		return false
	}
	if cancelled {
		w.cancelJob(ctx, jobID)
	}
	return cancelled
}

func (w *Worker) finishContextErr(ctx context.Context, jobID string) bool {
	err := ctx.Err()
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		w.failJob(ctx, jobID, "analysis_timeout", fmt.Sprintf("report analysis exceeded %s", reportJobTimeout))
		return true
	}
	w.cancelJob(ctx, jobID)
	return true
}

func (w *Worker) processJob(ctx context.Context, job *domain.ReportJob) {
	log.Printf("report %s: job=%s type=%s", w.id, job.ID, job.Type)

	// ── Stage: initializing ───────────────────────────────────────────────
	w.setProgress(ctx, job.ID, "initializing", "")

	if w.checkCancelled(ctx, job.ID) {
		return
	}

	var scope domain.ReportScope
	if err := json.Unmarshal(job.Scope, &scope); err != nil {
		w.failJob(ctx, job.ID, ErrCodeInvalidPeriod, "invalid scope JSON: "+err.Error())
		return
	}

	tz := job.Timezone
	if tz == "" {
		tz = "UTC"
	}
	loc, _ := time.LoadLocation(tz)
	if loc == nil {
		loc = time.UTC
	}

	caps := analytics.CapsFromConfig(
		w.cfg.Ping.IntervalUpSeconds,
		w.cfg.Ping.IntervalFlickeringSeconds,
		w.cfg.Ping.IntervalDownMaxSeconds,
	)

	// ── Stage: fetching_data ──────────────────────────────────────────────
	w.setProgress(ctx, job.ID, "fetching_data", "")

	if w.checkCancelled(ctx, job.ID) {
		return
	}

	if w.finishContextErr(ctx, job.ID) {
		return
	}

	// Resolve scope as admin (visibility was enforced at job-creation time).
	resolved, err := w.store.ResolveScope(ctx, scope, job.OwnerID, true)
	if err != nil {
		w.failJob(ctx, job.ID, ErrCodeScopeForbidden, "scope resolution: "+err.Error())
		return
	}

	// ── Stage: analyzing ─────────────────────────────────────────────────
	w.setProgress(ctx, job.ID, "analyzing", "")

	if w.checkCancelled(ctx, job.ID) {
		return
	}

	if w.finishContextErr(ctx, job.ID) {
		return
	}

	acfg := AnalysisConfig{
		ReportType:            job.Type,
		PeriodStart:           job.PeriodStart,
		PeriodEnd:             job.PeriodEnd,
		Location:              loc,
		Timezone:              tz,
		RollupLocation:        w.cfg.Rollup.Location,
		Partial:               job.Partial,
		Caps:                  caps,
		AvailabilityTargetPct: w.cfg.Report.AvailabilityTargetPct,
		WorkMemMB:             w.cfg.Report.WorkMemMB,
		IncludeComparison:     job.IncludeComparison,
		IncludeBaseline:       job.IncludeBaseline,
		IncludeRawSamples:     false, // raw-sample export was removed
		CriticalOnly:          job.CriticalOnly,
		ExcludeMuted:          job.ExcludeMuted,
		// Cross-target incident correlation is implemented (analytics/correlation.go,
		// consumed at analysis.go's IncludeCorrelations check) but not yet exposed as
		// a request/job field — domain.CreateJobRequest/ReportJob have no
		// corresponding column, so there is currently no way to request it.
		// Always false until that plumbing is added.
		IncludeCorrelations: false,
	}

	stopHeartbeat := w.startHeartbeat(ctx, job.ID)
	ra, runErr := RunAnalysis(ctx, w.store, resolved, acfg)
	stopHeartbeat()
	if runErr != nil {
		if w.finishContextErr(ctx, job.ID) {
			return
		}
		w.failJob(ctx, job.ID, "analysis_failed", runErr.Error())
		return
	}

	// Persist canonical analysis to DB for the remote-read bridge (Grafana).
	// This JSON is server-side only; the sole downloadable artifact is the
	// Excel workbook below.
	raJSON, err := json.Marshal(ra)
	if err != nil {
		w.failJob(ctx, job.ID, "serialize_failed", "cannot marshal analysis: "+err.Error())
		return
	}
	_ = w.store.PersistAnalysis(ctx, job.ID, raJSON) // non-fatal; bridge degrades gracefully
	if coverageJSON, covErr := json.Marshal(ra.CoverageSummary); covErr == nil {
		_ = w.store.PersistCoverage(ctx, job.ID, coverageJSON)
	}

	// ── Stage: writing_artifact ───────────────────────────────────────────
	w.setProgress(ctx, job.ID, "writing_artifact", "")

	// The Excel workbook is the only downloadable artifact.
	xlsxOpts := XLSXOptions{
		ScopeKind:         string(scope.Kind),
		CriticalOnly:      job.CriticalOnly,
		ExcludeMuted:      job.ExcludeMuted,
		IncludeComparison: job.IncludeComparison,
		IncludeBaseline:   job.IncludeBaseline,
	}
	if changes, chErr := w.store.ListEntityChanges(ctx, job.PeriodStart, job.PeriodEnd); chErr == nil {
		xlsxOpts.ChangeLog = changes
	}
	if hnEvents, hnErr := w.store.ListHostNetworkHistoryBetween(ctx, job.PeriodStart, job.PeriodEnd); hnErr == nil {
		xlsxOpts.HostNetworkEvents = hnEvents
	}
	// ra.Targets already reflects CriticalOnly/ExcludeMuted (applied in
	// RunAnalysis via filterTargetIDs). resolved.Devices does not — it's the
	// full, unfiltered scope — so the snapshot and dashboard/panel sheets
	// (which render one row per device rather than per ra.Targets entry) must
	// be narrowed to the same target set here, or those two checkboxes would
	// silently have no effect on those sheets.
	keptTargets := make(map[int64]bool, len(ra.Targets))
	for _, ta := range ra.Targets {
		keptTargets[ta.TargetID] = true
	}
	renderDevices := make([]db.ScopeDevice, 0, len(resolved.Devices))
	for _, d := range resolved.Devices {
		if keptTargets[d.TargetID] {
			renderDevices = append(renderDevices, d)
		}
	}
	xlsxBytes, xlsxErr := RenderXLSX(ra, job.ID, renderDevices, xlsxOpts)
	if xlsxErr != nil {
		w.failJob(ctx, job.ID, "render_failed", "xlsx render: "+xlsxErr.Error())
		return
	}
	checksum, size, writeErr := w.storage.WriteArtifact(job.ID, xlsxFilename, xlsxBytes)
	if writeErr != nil {
		w.failJob(ctx, job.ID, "storage_failed", "artifact write: "+writeErr.Error())
		return
	}
	sumStr := checksum
	artifact := domain.ReportArtifact{
		JobID:      job.ID,
		Format:     "xlsx",
		StorageKey: job.ID + "/" + xlsxFilename,
		SizeBytes:  &size,
		Checksum:   &sumStr,
	}
	if err := w.store.CreateArtifact(ctx, artifact); err != nil {
		// The file was written; remove it so there is no orphan on disk.
		w.storage.RemoveAll(job.ID)
		w.failJob(ctx, job.ID, "db_failed", "artifact record: "+err.Error())
		return
	}

	nextStatus := domain.ReportStatusComplete
	if ra.IsPartial {
		nextStatus = domain.ReportStatusPartial
	}
	tctx, cancel := terminalContext(ctx)
	defer cancel()
	_ = w.store.TransitionRunningJob(tctx, job.ID, w.id, nextStatus, nil, nil)
	w.setRetentionDeadline(tctx, job.ID)
	log.Printf("report %s: job=%s → %s (%d targets)", w.id, job.ID, nextStatus, ra.TotalTargets)
}
