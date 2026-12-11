package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/domain"
)

const scheduleColumns = `id, title, type, scope, timezone, recur_period,
    partial, include_comparison, include_baseline, include_raw_samples,
    critical_only, exclude_muted, recipients, paused,
    next_run_at, last_run_at, last_job_id, last_error_code, last_error_msg,
    owner_id, created_at, updated_at`

// -- Schedule CRUD ------------------------------------------------------------

func (s *Store) CreateSchedule(ctx context.Context, req domain.CreateScheduleRequest, ownerID int64, nextRunAt time.Time) (*domain.ReportSchedule, error) {
	scope := []byte(req.Scope)
	if len(scope) == 0 {
		scope = []byte(`{"kind":"all"}`)
	}
	tz := req.Timezone
	if tz == "" {
		tz = "UTC"
	}
	row := s.pool.QueryRow(ctx, `
INSERT INTO report_schedules (
    title, type, scope, timezone, recur_period,
    partial, include_comparison, include_baseline, include_raw_samples,
    critical_only, exclude_muted, recipients, next_run_at, owner_id
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
RETURNING `+scheduleColumns,
		req.Title, req.Type, scope, tz, string(req.RecurPeriod),
		req.Partial, req.IncludeComparison, req.IncludeBaseline, req.IncludeRawSamples,
		req.CriticalOnly, req.ExcludeMuted, nullJSON(req.Recipients),
		nextRunAt, ownerID,
	)
	return scanSchedule(row)
}

func (s *Store) GetSchedule(ctx context.Context, id string, callerID int64, isAdmin bool) (*domain.ReportSchedule, error) {
	sc, err := s.getScheduleByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !isAdmin && sc.OwnerID != callerID {
		return nil, pgx.ErrNoRows
	}
	return sc, nil
}

func (s *Store) ListSchedules(ctx context.Context, callerID int64, isAdmin bool) ([]domain.ReportSchedule, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if isAdmin {
		rows, err = s.pool.Query(ctx, `
SELECT `+scheduleColumns+`
FROM report_schedules ORDER BY created_at DESC`)
	} else {
		rows, err = s.pool.Query(ctx, `
SELECT `+scheduleColumns+`
FROM report_schedules
WHERE owner_id = $1 ORDER BY created_at DESC`, callerID)
	}
	if err != nil {
		return nil, fmt.Errorf("ListSchedules: %w", err)
	}
	defer rows.Close()
	var list []domain.ReportSchedule
	for rows.Next() {
		sc, err := scanSchedule(rows)
		if err != nil {
			return nil, fmt.Errorf("ListSchedules scan: %w", err)
		}
		list = append(list, *sc)
	}
	return list, rows.Err()
}

func (s *Store) UpdateSchedule(ctx context.Context, id string, req domain.UpdateScheduleRequest, callerID int64, isAdmin bool) (*domain.ReportSchedule, error) {
	sc, err := s.GetSchedule(ctx, id, callerID, isAdmin)
	if err != nil {
		return nil, err
	}

	if req.Title != nil {
		sc.Title = *req.Title
	}
	if req.Paused != nil {
		sc.Paused = *req.Paused
	}
	if req.IncludeComparison != nil {
		sc.IncludeComparison = *req.IncludeComparison
	}
	if req.IncludeBaseline != nil {
		sc.IncludeBaseline = *req.IncludeBaseline
	}
	if req.IncludeRawSamples != nil {
		sc.IncludeRawSamples = *req.IncludeRawSamples
	}
	if req.CriticalOnly != nil {
		sc.CriticalOnly = *req.CriticalOnly
	}
	if req.ExcludeMuted != nil {
		sc.ExcludeMuted = *req.ExcludeMuted
	}
	if len(req.Recipients) > 0 {
		sc.Recipients = req.Recipients
	}

	row := s.pool.QueryRow(ctx, `
UPDATE report_schedules
SET title               = $2,
    paused              = $3,
    include_comparison  = $4,
    include_baseline    = $5,
    include_raw_samples = $6,
    critical_only       = $7,
    exclude_muted       = $8,
    recipients          = $9,
    updated_at          = NOW()
WHERE id = $1
RETURNING `+scheduleColumns,
		id,
		sc.Title, sc.Paused, sc.IncludeComparison, sc.IncludeBaseline,
		sc.IncludeRawSamples, sc.CriticalOnly, sc.ExcludeMuted, nullJSON(sc.Recipients),
	)
	return scanSchedule(row)
}

func (s *Store) DeleteSchedule(ctx context.Context, id string, callerID int64, isAdmin bool) error {
	if _, err := s.GetSchedule(ctx, id, callerID, isAdmin); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM report_schedules WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("DeleteSchedule: %w", err)
	}
	return nil
}

// -- Scheduler operations -----------------------------------------------------

// FindAndClaimDueSchedules selects all non-paused schedules whose next_run_at
// is at or before now, atomically sets their next_run_at = NULL (preventing
// re-claim by concurrent schedulers), and returns them.
// Returns empty slice when nothing is due.
func (s *Store) FindAndClaimDueSchedules(ctx context.Context, now time.Time) ([]domain.ReportSchedule, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("FindAndClaimDueSchedules begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	rows, err := tx.Query(ctx, `
SELECT `+scheduleColumns+`
FROM report_schedules
WHERE next_run_at <= $1 AND NOT paused
FOR UPDATE SKIP LOCKED`, now)
	if err != nil {
		return nil, fmt.Errorf("FindAndClaimDueSchedules select: %w", err)
	}

	var schedules []domain.ReportSchedule
	for rows.Next() {
		sc, err := scanSchedule(rows)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("FindAndClaimDueSchedules scan: %w", err)
		}
		schedules = append(schedules, *sc)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(schedules) == 0 {
		return nil, nil
	}

	// Atomically clear next_run_at so no other process re-claims these schedules.
	ids := make([]string, len(schedules))
	for i, sc := range schedules {
		ids[i] = sc.ID
	}
	_, err = tx.Exec(ctx, `
UPDATE report_schedules
SET next_run_at = NULL, updated_at = NOW()
WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("FindAndClaimDueSchedules clear: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("FindAndClaimDueSchedules commit: %w", err)
	}
	return schedules, nil
}

// RecordScheduleResult updates the schedule after a run attempt.
// jobID is nil when the run failed before a job was created.
// errCode and errMsg are nil on success.
func (s *Store) RecordScheduleResult(ctx context.Context, id string, jobID *string, errCode, errMsg *string) error {
	_, err := s.pool.Exec(ctx, `
UPDATE report_schedules
SET last_run_at     = NOW(),
    last_job_id     = $2,
    last_error_code = $3,
    last_error_msg  = $4,
    updated_at      = NOW()
WHERE id = $1`, id, jobID, errCode, errMsg)
	if err != nil {
		return fmt.Errorf("RecordScheduleResult: %w", err)
	}
	return nil
}

// SetScheduleNextRun advances the schedule's next_run_at to nextAt.
func (s *Store) SetScheduleNextRun(ctx context.Context, id string, nextAt time.Time) error {
	_, err := s.pool.Exec(ctx, `
UPDATE report_schedules
SET next_run_at = $2, updated_at = NOW()
WHERE id = $1`, id, nextAt)
	if err != nil {
		return fmt.Errorf("SetScheduleNextRun: %w", err)
	}
	return nil
}

// -- Retention ----------------------------------------------------------------

// PurgeExpiredJobs selects up to maxCount terminal jobs where retain_until < now,
// deletes them from the DB (with a status guard to never touch queued/running),
// and returns the IDs of deleted jobs so the caller can remove artifact files.
func (s *Store) PurgeExpiredJobs(ctx context.Context, now time.Time, maxCount int) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
DELETE FROM report_jobs
WHERE id IN (
    SELECT id FROM report_jobs
    WHERE retain_until IS NOT NULL
      AND retain_until < $1
      AND status NOT IN ('queued', 'running')
    ORDER BY retain_until ASC
    LIMIT $2
    FOR UPDATE SKIP LOCKED
)
RETURNING id`, now, maxCount)
	if err != nil {
		return nil, fmt.Errorf("PurgeExpiredJobs: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("PurgeExpiredJobs scan: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// SetJobRetentionDeadline sets the retain_until for a job.
// Called by the worker after a job transitions to a terminal state.
func (s *Store) SetJobRetentionDeadline(ctx context.Context, id string, retainUntil time.Time) error {
	_, err := s.pool.Exec(ctx, `
UPDATE report_jobs SET retain_until = $2, updated_at = NOW() WHERE id = $1`, id, retainUntil)
	if err != nil {
		return fmt.Errorf("SetJobRetentionDeadline: %w", err)
	}
	return nil
}

// -- Internal helpers ---------------------------------------------------------

func (s *Store) getScheduleByID(ctx context.Context, id string) (*domain.ReportSchedule, error) {
	row := s.pool.QueryRow(ctx, `
SELECT `+scheduleColumns+`
FROM report_schedules WHERE id = $1`, id)
	sc, err := scanSchedule(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, pgx.ErrNoRows
		}
		return nil, err
	}
	return sc, nil
}

func scanSchedule(row rowScanner) (*domain.ReportSchedule, error) {
	var (
		sc         domain.ReportSchedule
		recurStr   string
		recipients []byte
		scope      []byte
	)
	err := row.Scan(
		&sc.ID, &sc.Title, &sc.Type, &scope, &sc.Timezone, &recurStr,
		&sc.Partial, &sc.IncludeComparison, &sc.IncludeBaseline, &sc.IncludeRawSamples,
		&sc.CriticalOnly, &sc.ExcludeMuted, &recipients, &sc.Paused,
		&sc.NextRunAt, &sc.LastRunAt, &sc.LastJobID, &sc.LastErrorCode, &sc.LastErrorMsg,
		&sc.OwnerID, &sc.CreatedAt, &sc.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	sc.RecurPeriod = domain.RecurPeriod(recurStr)
	sc.Scope = scope
	if len(recipients) > 0 {
		sc.Recipients = recipients
	}
	return &sc, nil
}

// nullJSON returns nil when b is empty or a no-op JSON value, preserving the
// nil semantics for optional JSONB columns.
func nullJSON(b []byte) any {
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	return b
}
