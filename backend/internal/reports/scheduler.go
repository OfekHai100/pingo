package reports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

const scheduleCheckInterval = time.Minute

// ScheduleStore is the db.Store subset needed by the schedule runner.
type ScheduleStore interface {
	// Schedule CRUD
	FindAndClaimDueSchedules(ctx context.Context, now time.Time) ([]domain.ReportSchedule, error)
	RecordScheduleResult(ctx context.Context, id string, jobID *string, errCode, errMsg *string) error
	SetScheduleNextRun(ctx context.Context, id string, nextAt time.Time) error

	// Job creation (reuse EnqueueJob via these primitives)
	ResolveScope(ctx context.Context, scope domain.ReportScope, userID int64, isAdmin bool) (*db.ResolvedScope, error)
	CreateJob(ctx context.Context, req domain.CreateJobRequest, requesterID, ownerID int64) (*domain.ReportJob, error)
	CreateDimensionSnapshot(ctx context.Context, snap domain.ReportDimensionSnapshot) error
}

// ScheduleRunner polls for due report schedules and enqueues jobs.
type ScheduleRunner struct {
	store    ScheduleStore
	cfg      *config.Config
	delivery Adapter
}

// NewScheduleRunner returns a ScheduleRunner.
// delivery may be NoopAdapter when no delivery is configured.
func NewScheduleRunner(store ScheduleStore, cfg *config.Config, delivery Adapter) *ScheduleRunner {
	if delivery == nil {
		delivery = NoopAdapter{}
	}
	return &ScheduleRunner{store: store, cfg: cfg, delivery: delivery}
}

// StartScheduleRunner starts one goroutine that adds 1 to wg and calls Done when it exits.
func StartScheduleRunner(ctx context.Context, wg *sync.WaitGroup, store ScheduleStore, cfg *config.Config, delivery Adapter) {
	r := NewScheduleRunner(store, cfg, delivery)
	wg.Add(1)
	go func() {
		defer wg.Done()
		r.run(ctx)
	}()
}

func (r *ScheduleRunner) run(ctx context.Context) {
	// Fire once at startup to catch any schedules that became due while the
	// service was down, then tick every minute.
	r.tick(ctx)
	t := time.NewTicker(scheduleCheckInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.tick(ctx)
		}
	}
}

func (r *ScheduleRunner) tick(ctx context.Context) {
	now := time.Now().UTC()
	schedules, err := r.store.FindAndClaimDueSchedules(ctx, now)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		log.Printf("schedule-runner: find due schedules: %v", err)
		return
	}

	for _, sc := range schedules {
		r.fire(ctx, sc, now)
	}
}

// fire enqueues one job for the schedule's most recently elapsed period.
// Scope is revalidated at fire time; revoked access records scope_forbidden.
// Missed runs (multiple periods behind): we fire exactly once for the most
// recent period and advance next_run_at past now.
func (r *ScheduleRunner) fire(ctx context.Context, sc domain.ReportSchedule, now time.Time) {
	loc, err := time.LoadLocation(sc.Timezone)
	if err != nil {
		loc = time.UTC
	}

	// Compute the most recently elapsed period for this schedule.
	periodStart, periodEnd, err := ComputePeriod(sc.RecurPeriod, loc, now)
	if err != nil {
		errCode, errMsg := ErrCodeInvalidPeriod, fmt.Sprintf("recur period: %v", err)
		_ = r.store.RecordScheduleResult(ctx, sc.ID, nil, &errCode, &errMsg)
		_ = r.store.SetScheduleNextRun(ctx, sc.ID, now.Add(time.Hour))
		return
	}

	// Build the CreateJobInput, reusing the existing validation/scope-resolution flow.
	var scope domain.ReportScope
	if len(sc.Scope) > 0 {
		_ = json.Unmarshal(sc.Scope, &scope)
	}
	if scope.Kind == "" {
		scope.Kind = domain.ScopeKindAll
	}

	inp := CreateJobInput{
		Title:             sc.Title,
		Type:              sc.Type,
		Scope:             scope,
		PeriodStart:       periodStart,
		PeriodEnd:         periodEnd,
		Timezone:          sc.Timezone,
		Partial:           sc.Partial,
		IncludeComparison: sc.IncludeComparison,
		IncludeBaseline:   sc.IncludeBaseline,
		IncludeRawSamples: sc.IncludeRawSamples,
		CriticalOnly:      sc.CriticalOnly,
		ExcludeMuted:      sc.ExcludeMuted,
	}

	// Validate input (period check uses now so partially-elapsed periods work
	// when Partial is true).
	if ve := ValidateInput(inp, now); ve != nil {
		errCode, errMsg := ve.Code, ve.Message
		_ = r.store.RecordScheduleResult(ctx, sc.ID, nil, &errCode, &errMsg)
		_ = r.scheduleNext(ctx, sc.ID, sc.RecurPeriod, loc, now)
		return
	}

	// Revalidate scope with current visibility — historical snapshots never
	// grant access that has since been revoked.
	resolved, err := r.store.ResolveScope(ctx, scope, sc.OwnerID, false)
	if err != nil {
		var errCode, errMsg string
		if errors.Is(err, domain.ErrHiddenScopeIDs) || errors.Is(err, domain.ErrEmptyScope) {
			errCode, errMsg = ErrCodeScopeForbidden, err.Error()
		} else {
			errCode, errMsg = "internal_error", "scope resolution: "+err.Error()
		}
		_ = r.store.RecordScheduleResult(ctx, sc.ID, nil, &errCode, &errMsg)
		_ = r.scheduleNext(ctx, sc.ID, sc.RecurPeriod, loc, now)
		return
	}

	tz := sc.Timezone
	if tz == "" {
		tz = "UTC"
	}
	scopeJSON, _ := json.Marshal(scope)
	scheduleID := sc.ID
	req := domain.CreateJobRequest{
		Title:             sc.Title,
		Type:              sc.Type,
		Scope:             json.RawMessage(scopeJSON),
		PeriodStart:       periodStart,
		PeriodEnd:         periodEnd,
		Timezone:          tz,
		Partial:           sc.Partial,
		IncludeComparison: sc.IncludeComparison,
		IncludeBaseline:   sc.IncludeBaseline,
		IncludeRawSamples: sc.IncludeRawSamples,
		CriticalOnly:      sc.CriticalOnly,
		ExcludeMuted:      sc.ExcludeMuted,
		ScheduleID:        &scheduleID,
	}

	job, err := r.store.CreateJob(ctx, req, sc.OwnerID, sc.OwnerID)
	if err != nil {
		errCode, errMsg := "internal_error", "create job: "+err.Error()
		_ = r.store.RecordScheduleResult(ctx, sc.ID, nil, &errCode, &errMsg)
		_ = r.scheduleNext(ctx, sc.ID, sc.RecurPeriod, loc, now)
		return
	}

	// Record dimension snapshots (best-effort).
	for _, d := range resolved.Devices {
		panel := d.PanelName
		dash := d.DashboardName
		uid := d.UserID
		snap := domain.ReportDimensionSnapshot{
			JobID:         job.ID,
			TargetID:      d.TargetID,
			DeviceID:      d.DeviceID,
			DeviceName:    d.DeviceName,
			PanelName:     &panel,
			DashboardName: &dash,
			UserID:        &uid,
		}
		_ = r.store.CreateDimensionSnapshot(ctx, snap)
	}

	jobID := job.ID
	_ = r.store.RecordScheduleResult(ctx, sc.ID, &jobID, nil, nil)
	_ = r.scheduleNext(ctx, sc.ID, sc.RecurPeriod, loc, now)

	log.Printf("schedule-runner: schedule=%s fired job=%s type=%s period=%s–%s",
		sc.ID, job.ID, sc.Type,
		periodStart.Format(time.RFC3339), periodEnd.Format(time.RFC3339))
}

func (r *ScheduleRunner) scheduleNext(ctx context.Context, id string, recur domain.RecurPeriod, loc *time.Location, now time.Time) error {
	next, err := NextRunTime(recur, loc, now)
	if err != nil {
		return err
	}
	return r.store.SetScheduleNextRun(ctx, id, next.UTC())
}
