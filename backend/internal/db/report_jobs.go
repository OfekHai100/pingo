package db

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/domain"
)

// reportJobColumns is the canonical public SELECT column list for report_jobs.
// It must match scanReportJob's Scan call exactly.
// analysis is intentionally returned as NULL here: report_jobs.analysis can be
// very large and job list/detail endpoints only need metadata plus coverage.
const reportJobColumns = `id, title, type, scope, period_start, period_end,
    timezone, partial, include_comparison, include_baseline, include_raw_samples,
    critical_only, exclude_muted, status, progress, cancel_requested, NULL::jsonb AS analysis, coverage,
    generator_version, error_code, error_message, requester_id, owner_id,
    claimed_by, created_at, updated_at, claimed_at, started_at, completed_at, schedule_id`

// -- Job CRUD -----------------------------------------------------------------

// CreateJob inserts a new queued report job. requesterID is the user who
// initiated the request; ownerID is the user whose data the report covers
// (often the same). Returns the fully populated job row.
func (s *Store) CreateJob(ctx context.Context, req domain.CreateJobRequest, requesterID, ownerID int64) (*domain.ReportJob, error) {
	scope := []byte(req.Scope)
	if len(scope) == 0 {
		scope = []byte("{}")
	}
	row := s.pool.QueryRow(ctx, `
INSERT INTO report_jobs (
    title, type, scope, period_start, period_end, timezone, partial,
    include_comparison, include_baseline, include_raw_samples, critical_only, exclude_muted,
    requester_id, owner_id, schedule_id
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
RETURNING `+reportJobColumns,
		req.Title, req.Type, scope,
		req.PeriodStart, req.PeriodEnd, req.Timezone, req.Partial,
		req.IncludeComparison, req.IncludeBaseline, req.IncludeRawSamples, req.CriticalOnly, req.ExcludeMuted,
		requesterID, ownerID, req.ScheduleID,
	)
	return scanReportJob(row)
}

// GetJob returns the job with the given id if the caller is allowed to see it.
// Non-admin callers may only access jobs they own. Returns pgx.ErrNoRows when
// the job does not exist or the caller is not permitted to see it (prevents
// information leakage about existence).
func (s *Store) GetJob(ctx context.Context, id string, callerID int64, isAdmin bool) (*domain.ReportJob, error) {
	job, err := s.getJobByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !isAdmin && job.OwnerID != callerID {
		return nil, pgx.ErrNoRows
	}
	return job, nil
}

// ListJobs returns all jobs visible to the caller ordered by created_at DESC.
// Non-admins see only jobs they own; admins see all jobs.
func (s *Store) ListJobs(ctx context.Context, callerID int64, isAdmin bool) ([]domain.ReportJob, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if isAdmin {
		rows, err = s.pool.Query(ctx, `
SELECT `+reportJobColumns+`
FROM report_jobs
ORDER BY created_at DESC`)
	} else {
		rows, err = s.pool.Query(ctx, `
SELECT `+reportJobColumns+`
FROM report_jobs
WHERE owner_id = $1
ORDER BY created_at DESC`, callerID)
	}
	if err != nil {
		return nil, fmt.Errorf("ListJobs query: %w", err)
	}
	defer rows.Close()

	var jobs []domain.ReportJob
	for rows.Next() {
		job, err := scanReportJob(rows)
		if err != nil {
			return nil, fmt.Errorf("ListJobs scan: %w", err)
		}
		jobs = append(jobs, *job)
	}
	return jobs, rows.Err()
}

// DeleteJob removes the job and its cascade-deleted artifacts/snapshots.
// Non-admins may only delete their own jobs.
func (s *Store) DeleteJob(ctx context.Context, id string, callerID int64, isAdmin bool) error {
	if _, err := s.GetJob(ctx, id, callerID, isAdmin); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM report_jobs WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("DeleteJob exec: %w", err)
	}
	return nil
}

// -- Workflow -----------------------------------------------------------------

// RequestCancellation atomically sets cancel_requested only while the job is
// still queued or running. The worker polls this flag and transitions to
// cancelled when it sees it. Non-admins may only cancel jobs they own.
func (s *Store) RequestCancellation(ctx context.Context, id string, callerID int64, isAdmin bool) error {
	var updatedID string
	err := s.pool.QueryRow(ctx, `
UPDATE report_jobs
SET cancel_requested = TRUE, updated_at = NOW()
WHERE id = $1
  AND ($3 OR owner_id = $2)
  AND status IN ('queued', 'running')
RETURNING id`, id, callerID, isAdmin).Scan(&updatedID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("RequestCancellation update: %w", err)
	}

	// A failed conditional update is either invisible/missing or no longer
	// cancellable. This lookup is only for the response classification; success
	// is reported exclusively when the atomic UPDATE returned a row.
	job, lookupErr := s.GetJob(ctx, id, callerID, isAdmin)
	if lookupErr != nil {
		return lookupErr
	}
	return fmt.Errorf("%w: status=%s", domain.ErrJobNotCancellable, job.Status)
}

// RerunJob enqueues a new job that copies the type, title, scope, period,
// timezone, partial flag, and analysis options from the source job. The new job gets a fresh
// UUID, status=queued, and is attributed to callerID as requester.
// The owner stays the same as the source job.
// Non-admins may only rerun jobs they own.
func (s *Store) RerunJob(ctx context.Context, id string, callerID int64, isAdmin bool) (*domain.ReportJob, error) {
	src, err := s.GetJob(ctx, id, callerID, isAdmin)
	if err != nil {
		return nil, err
	}
	req := domain.CreateJobRequest{
		Title:             src.Title,
		Type:              src.Type,
		Scope:             src.Scope,
		PeriodStart:       src.PeriodStart,
		PeriodEnd:         src.PeriodEnd,
		Timezone:          src.Timezone,
		Partial:           src.Partial,
		IncludeComparison: src.IncludeComparison,
		IncludeBaseline:   src.IncludeBaseline,
		IncludeRawSamples: src.IncludeRawSamples,
		CriticalOnly:      src.CriticalOnly,
		ExcludeMuted:      src.ExcludeMuted,
	}
	return s.CreateJob(ctx, req, callerID, src.OwnerID)
}

// -- Worker operations --------------------------------------------------------

// ClaimJob atomically selects the oldest queued job that has not been
// cancellation-requested and transitions it to running, recording the worker
// identity and timestamps.  Returns nil, nil when no claimable job exists.
// Uses FOR UPDATE SKIP LOCKED so concurrent workers never block each other.
func (s *Store) ClaimJob(ctx context.Context, workerID string) (*domain.ReportJob, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("ClaimJob begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	row := tx.QueryRow(ctx, `
SELECT `+reportJobColumns+`
FROM report_jobs
WHERE status = 'queued' AND cancel_requested = FALSE
ORDER BY created_at ASC
LIMIT 1
FOR UPDATE SKIP LOCKED`)

	job, err := scanReportJob(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("ClaimJob select: %w", err)
	}

	now := time.Now().UTC()
	_, err = tx.Exec(ctx, `
UPDATE report_jobs
SET status     = 'running',
    claimed_by = $2,
    claimed_at = $3,
    started_at = $3,
    updated_at = $3
WHERE id = $1`,
		job.ID, workerID, now)
	if err != nil {
		return nil, fmt.Errorf("ClaimJob update: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("ClaimJob commit: %w", err)
	}

	job.Status = domain.ReportStatusRunning
	job.ClaimedBy = &workerID
	job.ClaimedAt = &now
	job.StartedAt = &now
	job.UpdatedAt = now
	return job, nil
}

// IsCancelRequested re-reads cancel_requested directly from the DB. The
// worker must call this at each stage boundary rather than trusting the
// domain.ReportJob snapshot taken at claim time, since RequestCancellation
// only ever updates the row — a claimed job's in-memory struct never sees it.
func (s *Store) IsCancelRequested(ctx context.Context, id string) (bool, error) {
	var cancelRequested bool
	err := s.pool.QueryRow(ctx, `
SELECT cancel_requested FROM report_jobs WHERE id = $1`, id).Scan(&cancelRequested)
	if err != nil {
		return false, fmt.Errorf("IsCancelRequested query: %w", err)
	}
	return cancelRequested, nil
}

// TransitionStatus advances job id to status next, validating the transition
// against the allowed graph.  errorCode and errorMessage are persisted only
// for failed/cancelled terminal states.  Returns domain.ErrInvalidTransition
// (wrapped) when the move is not permitted.
func (s *Store) TransitionStatus(ctx context.Context, id string, next domain.ReportStatus, errorCode, errorMessage *string) error {
	job, err := s.getJobByID(ctx, id)
	if err != nil {
		return err
	}
	if !domain.IsValidTransition(job.Status, next) {
		return fmt.Errorf("%w: %s → %s", domain.ErrInvalidTransition, job.Status, next)
	}

	now := time.Now().UTC()
	terminal := next == domain.ReportStatusComplete ||
		next == domain.ReportStatusPartial ||
		next == domain.ReportStatusFailed ||
		next == domain.ReportStatusCancelled
	var completedAt *time.Time
	if terminal {
		completedAt = &now
	}

	_, err = s.pool.Exec(ctx, `
UPDATE report_jobs
SET status        = $2,
    error_code    = $3,
    error_message = $4,
    completed_at  = $5,
    updated_at    = $6
WHERE id = $1`,
		id, string(next), errorCode, errorMessage, completedAt, now)
	if err != nil {
		return fmt.Errorf("TransitionStatus exec: %w", err)
	}
	return nil
}

// TransitionRunningJob is TransitionStatus, but the write is guarded by
// status='running' AND claimed_by=claimedBy so it can only ever land while
// this exact claim episode is still the job's owner.
//
// Worker terminal transitions (running → complete/partial/failed/cancelled)
// use this instead of TransitionStatus. Without the guard, a worker whose
// terminal write is delayed past the stale-job-recovery cutoff (see
// reports/recovery.go) could land after recovery has already requeued the
// job and a different worker has reclaimed it — silently clobbering the new
// claim's state with the stale worker's outcome (duplicate artifacts, or a
// failure overwriting a successful re-run). A 0-rows-affected result here is
// not an error: it means exactly that race happened, and the correct
// behavior is for this stale write to become a no-op, leaving the current
// owner's state intact.
func (s *Store) TransitionRunningJob(ctx context.Context, id, claimedBy string, next domain.ReportStatus, errorCode, errorMessage *string) error {
	job, err := s.getJobByID(ctx, id)
	if err != nil {
		return err
	}
	if !domain.IsValidTransition(job.Status, next) {
		return fmt.Errorf("%w: %s → %s", domain.ErrInvalidTransition, job.Status, next)
	}

	now := time.Now().UTC()
	terminal := next == domain.ReportStatusComplete ||
		next == domain.ReportStatusPartial ||
		next == domain.ReportStatusFailed ||
		next == domain.ReportStatusCancelled
	var completedAt *time.Time
	if terminal {
		completedAt = &now
	}

	tag, err := s.pool.Exec(ctx, `
UPDATE report_jobs
SET status        = $2,
    error_code    = $3,
    error_message = $4,
    completed_at  = $5,
    updated_at    = $6
WHERE id = $1
  AND status = 'running'
  AND claimed_by = $7`,
		id, string(next), errorCode, errorMessage, completedAt, now, claimedBy)
	if err != nil {
		return fmt.Errorf("TransitionRunningJob exec: %w", err)
	}
	if tag.RowsAffected() == 0 {
		log.Printf("db: TransitionRunningJob no-op for job=%s claimed_by=%s → %s (job is no longer running under this claim — already reclaimed or transitioned elsewhere)",
			id, claimedBy, next)
	}
	return nil
}

// TouchJobHeartbeat refreshes updated_at for a running job still owned by
// claimedBy, without changing status or any other field. Called periodically
// while a worker is inside a long-running, non-idempotent call (e.g.
// RunAnalysis) that has no natural progress-stage boundary of its own to
// piggyback an UpdateProgress call on — without it, updated_at can go stale
// long enough for RecoverStaleJobs (reports/recovery.go) to mistake a slow
// but still-alive worker for a dead one, requeue the job, and waste the
// original worker's in-flight work (its eventual terminal write becomes a
// no-op under TransitionRunningJob's ownership guard).
//
// Same ownership guard as TransitionRunningJob: a 0-rows-affected result is
// not an error, just confirmation that this claim has already been
// superseded, in which case there is nothing useful left to keep alive.
func (s *Store) TouchJobHeartbeat(ctx context.Context, id, claimedBy string) error {
	_, err := s.pool.Exec(ctx, `
UPDATE report_jobs
SET updated_at = NOW()
WHERE id = $1
  AND status = 'running'
  AND claimed_by = $2`,
		id, claimedBy)
	if err != nil {
		return fmt.Errorf("TouchJobHeartbeat exec: %w", err)
	}
	return nil
}

// PersistAnalysis writes the canonical analysis JSON to report_jobs.analysis.
// Called by the worker after RunAnalysis completes so the remote-read bridge
// can expose pingo_report_* metrics without reading artifact files.
func (s *Store) PersistAnalysis(ctx context.Context, id string, analysis []byte) error {
	if len(analysis) == 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
UPDATE report_jobs SET analysis = $2, updated_at = NOW() WHERE id = $1`,
		id, analysis)
	if err != nil {
		return fmt.Errorf("PersistAnalysis exec: %w", err)
	}
	return nil
}

// PersistCoverage writes the small coverage summary to report_jobs.coverage.
// List/detail endpoints return this field, unlike the large analysis payload.
func (s *Store) PersistCoverage(ctx context.Context, id string, coverage []byte) error {
	if len(coverage) == 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
UPDATE report_jobs SET coverage = $2, updated_at = NOW() WHERE id = $1`,
		id, coverage)
	if err != nil {
		return fmt.Errorf("PersistCoverage exec: %w", err)
	}
	return nil
}

// UpdateProgress durably writes a progress JSON blob for a running job.
// progress must be valid JSON; a nil/empty slice is stored as '{}'.
func (s *Store) UpdateProgress(ctx context.Context, id string, progress []byte) error {
	if len(progress) == 0 {
		progress = []byte("{}")
	}
	_, err := s.pool.Exec(ctx, `
UPDATE report_jobs SET progress = $2, updated_at = NOW() WHERE id = $1`,
		id, progress)
	if err != nil {
		return fmt.Errorf("UpdateProgress exec: %w", err)
	}
	return nil
}

// RecoverStaleJobs resets running jobs that have not been updated since cutoff
// back to queued, but only when the job's progress.stage is in
// domain.IdempotentProgressStages — i.e. the worker had not yet reached a
// non-idempotent stage such as writing an artifact.
// Returns the number of jobs reset.
func (s *Store) RecoverStaleJobs(ctx context.Context, cutoff time.Time) (int, error) {
	// The stage names in the IN list must stay in sync with domain.IdempotentProgressStages.
	tag, err := s.pool.Exec(ctx, `
UPDATE report_jobs
SET status       = 'queued',
    claimed_by   = NULL,
    claimed_at   = NULL,
    started_at   = NULL,
    updated_at   = NOW()
WHERE status     = 'running'
  AND updated_at < $1
  AND (
        progress->>'stage' IS NULL
     OR progress->>'stage' = ''
     OR progress->>'stage' IN ('initializing', 'fetching_data', 'analyzing')
  )`,
		cutoff)
	if err != nil {
		return 0, fmt.Errorf("RecoverStaleJobs exec: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// -- Artifacts ----------------------------------------------------------------

// GetArtifacts returns all artifacts for jobID if the caller is allowed to see
// the job. Non-admins may only access artifacts for their own jobs.
func (s *Store) GetArtifacts(ctx context.Context, jobID string, callerID int64, isAdmin bool) ([]domain.ReportArtifact, error) {
	if _, err := s.GetJob(ctx, jobID, callerID, isAdmin); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
SELECT id, job_id, format, storage_key, size_bytes, checksum, created_at
FROM report_artifacts
WHERE job_id = $1
ORDER BY created_at ASC`, jobID)
	if err != nil {
		return nil, fmt.Errorf("GetArtifacts query: %w", err)
	}
	defer rows.Close()

	var arts []domain.ReportArtifact
	for rows.Next() {
		var a domain.ReportArtifact
		if err := rows.Scan(&a.ID, &a.JobID, &a.Format, &a.StorageKey, &a.SizeBytes, &a.Checksum, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("GetArtifacts scan: %w", err)
		}
		arts = append(arts, a)
	}
	return arts, rows.Err()
}

// CreateArtifact inserts an artifact record.  No ownership check is performed
// here — only workers that have already claimed a job call this function.
func (s *Store) CreateArtifact(ctx context.Context, a domain.ReportArtifact) error {
	_, err := s.pool.Exec(ctx, `
INSERT INTO report_artifacts (job_id, format, storage_key, size_bytes, checksum)
VALUES ($1,$2,$3,$4,$5)`,
		a.JobID, a.Format, a.StorageKey, a.SizeBytes, a.Checksum)
	if err != nil {
		return fmt.Errorf("CreateArtifact exec: %w", err)
	}
	return nil
}

// CreateDimensionSnapshot inserts a point-in-time device metadata snapshot for
// the given job.  No ownership check — only called by workers during job setup.
func (s *Store) CreateDimensionSnapshot(ctx context.Context, snap domain.ReportDimensionSnapshot) error {
	_, err := s.pool.Exec(ctx, `
INSERT INTO report_dimension_snapshots
    (job_id, target_id, device_id, device_name, panel_name, dashboard_name, user_id)
VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		snap.JobID, snap.TargetID, snap.DeviceID, snap.DeviceName,
		snap.PanelName, snap.DashboardName, snap.UserID)
	if err != nil {
		return fmt.Errorf("CreateDimensionSnapshot exec: %w", err)
	}
	return nil
}

// -- Internal helpers ---------------------------------------------------------

func (s *Store) getJobByID(ctx context.Context, id string) (*domain.ReportJob, error) {
	row := s.pool.QueryRow(ctx, `
SELECT `+reportJobColumns+`
FROM report_jobs WHERE id = $1`, id)
	return scanReportJob(row)
}

// rowScanner is satisfied by both *pgx.Row (from QueryRow) and pgx.Rows (from
// Query iteration), enabling scanReportJob to be called in both contexts.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanReportJob(row rowScanner) (*domain.ReportJob, error) {
	var (
		job          domain.ReportJob
		statusStr    string
		analysisData []byte
		coverageData []byte
	)
	err := row.Scan(
		&job.ID,
		&job.Title,
		&job.Type,
		&job.Scope,
		&job.PeriodStart,
		&job.PeriodEnd,
		&job.Timezone,
		&job.Partial,
		&job.IncludeComparison,
		&job.IncludeBaseline,
		&job.IncludeRawSamples,
		&job.CriticalOnly,
		&job.ExcludeMuted,
		&statusStr,
		&job.Progress,
		&job.CancelRequested,
		&analysisData,
		&coverageData,
		&job.GeneratorVersion,
		&job.ErrorCode,
		&job.ErrorMessage,
		&job.RequesterID,
		&job.OwnerID,
		&job.ClaimedBy,
		&job.CreatedAt,
		&job.UpdatedAt,
		&job.ClaimedAt,
		&job.StartedAt,
		&job.CompletedAt,
		&job.ScheduleID,
	)
	if err != nil {
		return nil, err
	}
	job.Status = domain.ReportStatus(statusStr)
	job.Analysis = analysisData
	job.Coverage = coverageData
	return &job, nil
}
