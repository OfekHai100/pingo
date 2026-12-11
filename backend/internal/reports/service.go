package reports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

// Recognised report type strings. The report "type" is really its time
// granularity — all granularities use the same canonical RunAnalysis pipeline;
// the value drives labelling and the per-bucket breakdown (hourly for a day,
// daily for a week/month).
const (
	TypeDaily   = "daily"   // single day, broken down by hour
	TypeWeekly  = "weekly"  // Sunday→Saturday week, broken down by day
	TypeMonthly = "monthly" // calendar month, broken down by day
	TypeCustom  = "custom"  // arbitrary range, broken down by day

	// Legacy type strings kept so existing report_jobs rows still validate and
	// render. The UI no longer creates these.
	TypeWeeklyNetworkHealth = "weekly_network_health"
	TypeAvailabilitySLA     = "availability_sla"
	TypeShiftHandover       = "shift_handover"
	TypeIncidentSummary     = "incident_summary"
	TypeDeviceEvidence      = "device_evidence"
)

// ValidReportTypes is the complete set of accepted report "type" strings.
// Shared by one-off job creation (ValidateInput) and recurring schedule
// creation (validateScheduleRequest) so the two checks can never drift out of
// sync the way they previously did.
var ValidReportTypes = map[string]bool{
	TypeDaily:   true,
	TypeWeekly:  true,
	TypeMonthly: true,
	TypeCustom:  true,

	TypeWeeklyNetworkHealth: true,
	TypeAvailabilitySLA:     true,
	TypeShiftHandover:       true,
	TypeIncidentSummary:     true,
	TypeDeviceEvidence:      true,
}

// Stable API error codes.
const (
	ErrCodeInvalidPeriod     = "invalid_period"
	ErrCodeScopeForbidden    = "scope_forbidden"
	ErrCodeInsufficientCov   = "insufficient_coverage"
	ErrCodeJobNotCancellable = "job_not_cancellable"
	ErrCodeArtifactNotFound  = "artifact_not_found"
	ErrCodeReportsDisabled   = "reports_disabled"
)

// JobError carries a stable error code and a human-readable message.
// API handlers turn this into {error_code, message} JSON.
type JobError struct {
	Code    string
	Message string
}

func (e *JobError) Error() string { return fmt.Sprintf("[%s] %s", e.Code, e.Message) }

// CreateJobInput is the request body for POST /api/report-jobs.
type CreateJobInput struct {
	Title             string             `json:"title"`
	Type              string             `json:"type"`
	Scope             domain.ReportScope `json:"scope"`
	PeriodStart       time.Time          `json:"period_start"`
	PeriodEnd         time.Time          `json:"period_end"`
	Timezone          string             `json:"timezone"`
	Partial           bool               `json:"partial"`
	IncludeRawSamples bool               `json:"include_raw_samples"`
	CriticalOnly      bool               `json:"critical_only"`
	ExcludeMuted      bool               `json:"exclude_muted"`
	IncludeComparison bool               `json:"include_comparison"`
	IncludeBaseline   bool               `json:"include_baseline"`
}

// ServiceStore is the subset of db.Store the service layer requires.
type ServiceStore interface {
	ResolveScope(ctx context.Context, scope domain.ReportScope, userID int64, isAdmin bool) (*db.ResolvedScope, error)
	CreateJob(ctx context.Context, req domain.CreateJobRequest, requesterID, ownerID int64) (*domain.ReportJob, error)
	CreateDimensionSnapshot(ctx context.Context, snap domain.ReportDimensionSnapshot) error
	GetJob(ctx context.Context, id string, callerID int64, isAdmin bool) (*domain.ReportJob, error)
	ListJobs(ctx context.Context, callerID int64, isAdmin bool) ([]domain.ReportJob, error)
	DeleteJob(ctx context.Context, id string, callerID int64, isAdmin bool) error
	RequestCancellation(ctx context.Context, id string, callerID int64, isAdmin bool) error
	RerunJob(ctx context.Context, id string, callerID int64, isAdmin bool) (*domain.ReportJob, error)
	GetArtifacts(ctx context.Context, jobID string, callerID int64, isAdmin bool) ([]domain.ReportArtifact, error)
}

// ValidateInput checks period constraints and known type. Returns a *JobError on
// failure. now is injectable for testing.
func ValidateInput(inp CreateJobInput, now time.Time) *JobError {
	if inp.PeriodStart.IsZero() || inp.PeriodEnd.IsZero() {
		return &JobError{Code: ErrCodeInvalidPeriod, Message: "period_start and period_end are required"}
	}
	if !inp.PeriodEnd.After(inp.PeriodStart) {
		return &JobError{Code: ErrCodeInvalidPeriod, Message: "period_end must be after period_start"}
	}
	if !inp.Partial && now.Before(inp.PeriodEnd) {
		return &JobError{Code: ErrCodeInvalidPeriod, Message: "period has not yet elapsed; set partial=true for in-progress periods"}
	}
	if !ValidReportTypes[inp.Type] {
		return &JobError{Code: ErrCodeInvalidPeriod, Message: fmt.Sprintf("unknown report type %q", inp.Type)}
	}
	if inp.Timezone != "" {
		if _, err := time.LoadLocation(inp.Timezone); err != nil {
			return &JobError{Code: ErrCodeInvalidPeriod, Message: fmt.Sprintf("invalid timezone %q: %v", inp.Timezone, err)}
		}
	}
	return nil
}

// EnqueueJob validates, resolves scope, records dimension snapshots, and
// inserts a queued report_job row.  Returns the new job and a nil *JobError on
// success; returns (nil, *JobError) on validation or permission failure.
func EnqueueJob(
	ctx context.Context,
	store ServiceStore,
	inp CreateJobInput,
	userID int64,
	isAdmin bool,
) (*domain.ReportJob, *JobError) {
	if ve := ValidateInput(inp, time.Now()); ve != nil {
		return nil, ve
	}

	resolved, err := store.ResolveScope(ctx, inp.Scope, userID, isAdmin)
	if err != nil {
		if errors.Is(err, domain.ErrHiddenScopeIDs) || errors.Is(err, domain.ErrEmptyScope) {
			return nil, &JobError{Code: ErrCodeScopeForbidden, Message: err.Error()}
		}
		return nil, &JobError{Code: "internal_error", Message: "scope resolution failed"}
	}

	tz := inp.Timezone
	if tz == "" {
		tz = "UTC"
	}

	scopeJSON, _ := json.Marshal(inp.Scope)
	req := domain.CreateJobRequest{
		Title:             inp.Title,
		Type:              inp.Type,
		Scope:             json.RawMessage(scopeJSON),
		PeriodStart:       inp.PeriodStart,
		PeriodEnd:         inp.PeriodEnd,
		Timezone:          tz,
		Partial:           inp.Partial,
		IncludeComparison: inp.IncludeComparison,
		IncludeBaseline:   inp.IncludeBaseline,
		IncludeRawSamples: inp.IncludeRawSamples,
		CriticalOnly:      inp.CriticalOnly,
		ExcludeMuted:      inp.ExcludeMuted,
	}

	job, err := store.CreateJob(ctx, req, userID, userID)
	if err != nil {
		return nil, &JobError{Code: "internal_error", Message: "failed to create job"}
	}

	// Record one dimension-snapshot row per visible device alias.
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
		_ = store.CreateDimensionSnapshot(ctx, snap) // best-effort; non-fatal
	}

	return job, nil
}

// PreviewStore combines ServiceStore and Store so Preview/QuickPreview can use both.
type PreviewStore interface {
	ServiceStore
	Store
}

// Preview resolves scope, runs analysis immediately, and returns the canonical
// result without persisting a job row. Useful for the /preview endpoint.
func Preview(
	ctx context.Context,
	store PreviewStore,
	inp CreateJobInput,
	userID int64,
	isAdmin bool,
	cfg *config.Config,
) (*ReportAnalysis, *JobError) {
	if ve := ValidateInput(inp, time.Now()); ve != nil {
		return nil, ve
	}

	resolved, err := store.ResolveScope(ctx, inp.Scope, userID, isAdmin)
	if err != nil {
		if errors.Is(err, domain.ErrHiddenScopeIDs) || errors.Is(err, domain.ErrEmptyScope) {
			return nil, &JobError{Code: ErrCodeScopeForbidden, Message: err.Error()}
		}
		return nil, &JobError{Code: "internal_error", Message: "scope resolution failed"}
	}

	loc, _ := time.LoadLocation(inp.Timezone)
	if loc == nil {
		loc = time.UTC
	}

	acfg := AnalysisConfig{
		ReportType:            inp.Type,
		PeriodStart:           inp.PeriodStart,
		PeriodEnd:             inp.PeriodEnd,
		Location:              loc,
		Timezone:              inp.Timezone,
		RollupLocation:        cfg.Rollup.Location,
		Partial:               inp.Partial,
		Caps:                  analytics.CapsFromConfig(cfg.Ping.IntervalUpSeconds, cfg.Ping.IntervalFlickeringSeconds, cfg.Ping.IntervalDownMaxSeconds),
		AvailabilityTargetPct: cfg.Report.AvailabilityTargetPct,
		WorkMemMB:             cfg.Report.WorkMemMB,
		IncludeComparison:     inp.IncludeComparison,
		IncludeBaseline:       inp.IncludeBaseline,
		// raw-sample export was removed (see worker.go's identical override for
		// real jobs); inp.IncludeRawSamples is still accepted and persisted on
		// the job row (no request/schema field was removed), but neither code
		// path that actually runs analysis honors it anymore. A synchronous
		// preview is if anything a worse place to allow it than a background
		// job — it must return within a normal HTTP timeout.
		IncludeRawSamples: false,
		CriticalOnly:      inp.CriticalOnly,
		ExcludeMuted:      inp.ExcludeMuted,
		// Cross-target incident correlation is implemented (analytics/correlation.go,
		// consumed at analysis.go's IncludeCorrelations check) but not yet exposed as
		// a request field — always false until that plumbing is added.
		IncludeCorrelations: false,
	}

	ra, runErr := RunAnalysis(ctx, store, resolved, acfg)
	if runErr != nil {
		if errors.Is(runErr, ErrPeriodNotElapsed) {
			return nil, &JobError{Code: ErrCodeInvalidPeriod, Message: runErr.Error()}
		}
		return nil, &JobError{Code: "internal_error", Message: runErr.Error()}
	}
	return ra, nil
}

// QuickPreview validates scope and returns a lightweight summary using the
// pre-aggregated hourly rollup table instead of raw ping_history rows.
// This completes in under a second even for thousands of targets.
// Per-target detail (incidents, baselines, day breakdowns) is omitted.
func QuickPreview(
	ctx context.Context,
	store PreviewStore,
	inp CreateJobInput,
	userID int64,
	isAdmin bool,
) (*ReportAnalysis, *JobError) {
	if ve := ValidateInput(inp, time.Now()); ve != nil {
		return nil, ve
	}

	resolved, err := store.ResolveScope(ctx, inp.Scope, userID, isAdmin)
	if err != nil {
		if errors.Is(err, domain.ErrHiddenScopeIDs) || errors.Is(err, domain.ErrEmptyScope) {
			return nil, &JobError{Code: ErrCodeScopeForbidden, Message: err.Error()}
		}
		return nil, &JobError{Code: "internal_error", Message: "scope resolution failed"}
	}

	tz := inp.Timezone
	if tz == "" {
		tz = "UTC"
	}

	targetMetaMap := buildTargetMeta(resolved.Devices)
	filteredIDs := filterTargetIDs(resolved.TargetIDs, targetMetaMap, AnalysisConfig{
		CriticalOnly: inp.CriticalOnly,
		ExcludeMuted: inp.ExcludeMuted,
	})

	summary, err := store.FetchRollupSummary(ctx, filteredIDs, inp.PeriodStart, inp.PeriodEnd)
	if err != nil {
		return nil, &JobError{Code: "internal_error", Message: "rollup query failed: " + err.Error()}
	}

	var netAgg *NetworkAggregate
	if len(filteredIDs) > 0 {
		netAgg = &NetworkAggregate{
			TotalTargets:     len(filteredIDs),
			AvgAvailability:  summary.AvgAvailability,
			MinAvailability:  -1,
			MaxAvailability:  -1,
			TotalDownSeconds: summary.TotalDownSeconds,
			TotalBreachCount: summary.TotalBreachCount,
		}
	}

	periodClass := ClassifyPeriod(inp.PeriodStart, inp.PeriodEnd, time.Now())
	isPartial := inp.Partial && periodClass != BucketClassComplete
	missingTargets := len(filteredIDs) - summary.TotalTargets
	if missingTargets < 0 {
		missingTargets = 0
	}
	insufficient := summary.TargetsInsufficient + missingTargets
	targetsWithData := len(filteredIDs) - insufficient
	if targetsWithData < 0 {
		targetsWithData = 0
	}

	return &ReportAnalysis{
		ReportType:            inp.Type,
		PeriodStart:           inp.PeriodStart,
		PeriodEnd:             inp.PeriodEnd,
		Timezone:              tz,
		IsPartial:             isPartial,
		GeneratedAt:           time.Now(),
		AvailabilityTargetPct: DefaultAvailabilityTargetPct,
		TotalTargets:          len(filteredIDs),
		PeriodClass:           periodClass,
		NetworkAggregate:      netAgg,
		Targets:               []TargetAnalysis{},
		CoverageSummary: CoverageSummary{
			TargetsWithData:     targetsWithData,
			TargetsInsufficient: insufficient,
			AvgCoverageRatio:    summary.AvgCoverageRatio,
			MinCoverageRatio:    -1,
		},
	}, nil
}
