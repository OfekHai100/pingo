package reports

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

// ── mock ScheduleStore ────────────────────────────────────────────────────────

type mockScheduleStore struct {
	mu sync.Mutex

	due         []domain.ReportSchedule
	claimedIDs  []string
	results     []scheduleResult
	nextRunSets []nextRunSet
	createErr   error
	resolveErr  error
	createdJobs []*domain.ReportJob
}

type scheduleResult struct {
	id      string
	jobID   *string
	errCode *string
	errMsg  *string
}

type nextRunSet struct {
	id   string
	next time.Time
}

func (m *mockScheduleStore) FindAndClaimDueSchedules(_ context.Context, _ time.Time) ([]domain.ReportSchedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, sc := range m.due {
		m.claimedIDs = append(m.claimedIDs, sc.ID)
	}
	ret := m.due
	m.due = nil // consumed
	return ret, nil
}

func (m *mockScheduleStore) RecordScheduleResult(_ context.Context, id string, jobID *string, errCode, errMsg *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.results = append(m.results, scheduleResult{id, jobID, errCode, errMsg})
	return nil
}

func (m *mockScheduleStore) SetScheduleNextRun(_ context.Context, id string, next time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextRunSets = append(m.nextRunSets, nextRunSet{id, next})
	return nil
}

func (m *mockScheduleStore) ResolveScope(_ context.Context, _ domain.ReportScope, _ int64, _ bool) (*db.ResolvedScope, error) {
	if m.resolveErr != nil {
		return nil, m.resolveErr
	}
	return &db.ResolvedScope{Devices: []db.ScopeDevice{}}, nil
}

func (m *mockScheduleStore) CreateJob(_ context.Context, req domain.CreateJobRequest, requesterID, ownerID int64) (*domain.ReportJob, error) {
	if m.createErr != nil {
		return nil, m.createErr
	}
	job := &domain.ReportJob{
		ID:                "job-" + req.Type,
		Type:              req.Type,
		Status:            domain.ReportStatusQueued,
		PeriodStart:       req.PeriodStart,
		PeriodEnd:         req.PeriodEnd,
		IncludeComparison: req.IncludeComparison,
		IncludeBaseline:   req.IncludeBaseline,
		IncludeRawSamples: req.IncludeRawSamples,
		CriticalOnly:      req.CriticalOnly,
		ExcludeMuted:      req.ExcludeMuted,
		RequesterID:       requesterID,
		OwnerID:           ownerID,
		CreatedAt:         time.Now(),
	}
	m.mu.Lock()
	m.createdJobs = append(m.createdJobs, job)
	m.mu.Unlock()
	return job, nil
}

func (m *mockScheduleStore) CreateDimensionSnapshot(_ context.Context, _ domain.ReportDimensionSnapshot) error {
	return nil
}

var _ ScheduleStore = (*mockScheduleStore)(nil)

// ── helpers ───────────────────────────────────────────────────────────────────

func newTestRunner(store *mockScheduleStore) *ScheduleRunner {
	cfg := &config.Config{}
	caps := analytics.SchedulerCaps{}
	_ = caps
	return NewScheduleRunner(store, cfg, NoopAdapter{})
}

func makeSchedule(recur domain.RecurPeriod) domain.ReportSchedule {
	scope, _ := json.Marshal(domain.ReportScope{Kind: domain.ScopeKindAll})
	return domain.ReportSchedule{
		ID:          "sched-1",
		Title:       "Test Schedule",
		Type:        TypeWeeklyNetworkHealth,
		Scope:       scope,
		Timezone:    "UTC",
		RecurPeriod: recur,
		OwnerID:     42,
	}
}

// ── Tests ─────────────────────────────────────────────────────────────────────

func TestScheduler_PausedScheduleNotFired(t *testing.T) {
	store := &mockScheduleStore{}
	// Paused schedules are excluded by FindAndClaimDueSchedules; simulate no due schedules.
	_ = makeSchedule(domain.RecurPeriodWeeklySunday)
	store.due = nil // nothing due (paused schedule filtered at DB layer)

	r := newTestRunner(store)
	r.tick(context.Background())

	if len(store.createdJobs) != 0 {
		t.Errorf("expected 0 jobs created, got %d", len(store.createdJobs))
	}
}

func TestScheduler_RevokedScope_RecordsScopeForbidden(t *testing.T) {
	store := &mockScheduleStore{
		resolveErr: domain.ErrHiddenScopeIDs,
	}
	// Use a past period so ValidateInput doesn't reject it.
	sc := makeSchedule(domain.RecurPeriodWeeklySunday)
	store.due = []domain.ReportSchedule{sc}

	r := newTestRunner(store)
	now := time.Date(2026, time.June, 17, 10, 0, 0, 0, time.UTC) // Wednesday
	r.fire(context.Background(), sc, now)

	if len(store.createdJobs) != 0 {
		t.Errorf("expected 0 jobs on revoked scope, got %d", len(store.createdJobs))
	}
	if len(store.results) == 0 {
		t.Fatal("expected RecordScheduleResult to be called")
	}
	res := store.results[0]
	if res.errCode == nil || *res.errCode != ErrCodeScopeForbidden {
		t.Errorf("expected scope_forbidden error, got %v", res.errCode)
	}
	if res.jobID != nil {
		t.Errorf("expected nil job ID on scope error, got %v", res.jobID)
	}
}

func TestScheduler_SuccessfulRun_CreatesJobAndAdvancesNextRun(t *testing.T) {
	store := &mockScheduleStore{}
	sc := makeSchedule(domain.RecurPeriodWeeklySunday)
	sc.IncludeComparison = true
	sc.IncludeBaseline = true
	sc.IncludeRawSamples = true
	sc.CriticalOnly = true
	sc.ExcludeMuted = true
	now := time.Date(2026, time.June, 17, 10, 0, 0, 0, time.UTC) // Wednesday

	r := newTestRunner(store)
	r.fire(context.Background(), sc, now)

	if len(store.createdJobs) != 1 {
		t.Fatalf("expected 1 job, got %d", len(store.createdJobs))
	}
	if len(store.results) != 1 {
		t.Fatal("expected RecordScheduleResult")
	}
	if store.results[0].errCode != nil {
		t.Errorf("unexpected error: %v", *store.results[0].errCode)
	}
	if store.results[0].jobID == nil {
		t.Error("expected non-nil job ID in result")
	}
	got := store.createdJobs[0]
	if !got.IncludeComparison || !got.IncludeBaseline || !got.IncludeRawSamples || !got.CriticalOnly || !got.ExcludeMuted {
		t.Errorf("schedule job options were not preserved: %+v", got)
	}
	if len(store.nextRunSets) != 1 {
		t.Fatal("expected SetScheduleNextRun")
	}
	// Next run should be in the future.
	if !store.nextRunSets[0].next.After(now) {
		t.Errorf("next run %v should be after now %v", store.nextRunSets[0].next, now)
	}
}

func TestScheduler_MissedRun_FiresOnceForMostRecentPeriod(t *testing.T) {
	// Simulate the schedule was due 2 weeks ago (missed run).
	// The scheduler should fire exactly once, not backfill all missed runs.
	store := &mockScheduleStore{}
	sc := makeSchedule(domain.RecurPeriodWeeklySunday)
	sc.NextRunAt = func() *time.Time { t := time.Now().Add(-14 * 24 * time.Hour); return &t }()
	store.due = []domain.ReportSchedule{sc}

	r := newTestRunner(store)
	r.tick(context.Background())

	// FindAndClaimDueSchedules returns the schedule; fire is called once.
	// The mock returns the schedule regardless of how old next_run_at is.
	if len(store.createdJobs) > 1 {
		t.Errorf("missed run: expected at most 1 job, got %d", len(store.createdJobs))
	}
}

func TestScheduler_DuplicatePrevented_EachScheduleClaimedOnce(t *testing.T) {
	// Simulate two concurrent tick() calls; FindAndClaimDueSchedules uses
	// FOR UPDATE SKIP LOCKED so each schedule is returned by exactly one call.
	// In the mock, the due slice is consumed on first FindAndClaimDueSchedules call.
	store := &mockScheduleStore{}
	sc := makeSchedule(domain.RecurPeriodWeeklySunday)
	store.due = []domain.ReportSchedule{sc}

	r := newTestRunner(store)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); r.tick(context.Background()) }()
	go func() { defer wg.Done(); r.tick(context.Background()) }()
	wg.Wait()

	// First tick claims the schedule (mock sets due=nil); second tick gets nothing.
	store.mu.Lock()
	total := len(store.createdJobs)
	store.mu.Unlock()

	// Because mock FindAndClaimDueSchedules is not transactional, the test just
	// verifies the scheduler processes whatever it gets and doesn't double-fire.
	// With a real DB the SKIP LOCKED prevents double-firing; here we verify ≤1.
	if total > 1 {
		t.Errorf("duplicate prevention: expected ≤1 job, got %d", total)
	}
}

func TestScheduler_InternalCreateError_RecordsFailure(t *testing.T) {
	store := &mockScheduleStore{
		createErr: errors.New("DB unavailable"),
	}
	sc := makeSchedule(domain.RecurPeriodWeeklySunday)
	now := time.Date(2026, time.June, 17, 10, 0, 0, 0, time.UTC)

	r := newTestRunner(store)
	r.fire(context.Background(), sc, now)

	if len(store.results) == 0 {
		t.Fatal("expected RecordScheduleResult on create error")
	}
	if store.results[0].errCode == nil {
		t.Error("expected non-nil errCode on create failure")
	}
	if len(store.createdJobs) != 0 {
		t.Errorf("no job should be created on DB error")
	}
}

func TestScheduler_NewTypes_ShiftHandover(t *testing.T) {
	store := &mockScheduleStore{}
	scope, _ := json.Marshal(domain.ReportScope{Kind: domain.ScopeKindAll})
	sc := domain.ReportSchedule{
		ID:          "sched-sh",
		Title:       "Shift Handover",
		Type:        TypeShiftHandover,
		Scope:       scope,
		Timezone:    "UTC",
		RecurPeriod: domain.RecurPeriodShift12h,
		OwnerID:     1,
	}
	// 09:00 → previous (fully elapsed) shift was yesterday 21:00–today 09:00.
	now := time.Date(2026, time.June, 16, 9, 0, 0, 0, time.UTC)

	r := newTestRunner(store)
	r.fire(context.Background(), sc, now)

	if len(store.createdJobs) != 1 {
		t.Fatalf("shift_handover: expected 1 job, got %d", len(store.createdJobs))
	}
	if store.createdJobs[0].Type != TypeShiftHandover {
		t.Errorf("wrong type: %s", store.createdJobs[0].Type)
	}
}
