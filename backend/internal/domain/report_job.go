package domain

import (
	"encoding/json"
	"errors"
	"time"
)

// ReportStatus is the lifecycle state of a report job.
type ReportStatus string

const (
	ReportStatusQueued    ReportStatus = "queued"
	ReportStatusRunning   ReportStatus = "running"
	ReportStatusComplete  ReportStatus = "complete"
	ReportStatusPartial   ReportStatus = "partial"
	ReportStatusFailed    ReportStatus = "failed"
	ReportStatusCancelled ReportStatus = "cancelled"
)

var (
	// ErrInvalidTransition is returned when a status transition is not permitted.
	ErrInvalidTransition = errors.New("invalid status transition")
	// ErrJobNotCancellable is returned when cancellation loses a race with a
	// worker transition or is requested for an already-terminal job.
	ErrJobNotCancellable = errors.New("report job is not cancellable")
)

// validTransitions maps each status to its allowed successors.
// Terminal states (complete, partial, failed, cancelled) have no successors.
var validTransitions = map[ReportStatus][]ReportStatus{
	ReportStatusQueued:    {ReportStatusRunning, ReportStatusCancelled},
	ReportStatusRunning:   {ReportStatusComplete, ReportStatusPartial, ReportStatusFailed, ReportStatusCancelled},
	ReportStatusComplete:  {},
	ReportStatusPartial:   {},
	ReportStatusFailed:    {},
	ReportStatusCancelled: {},
}

// IdempotentProgressStages lists the sub-stage names (stored in progress->>'stage')
// from which a stale running job can be safely reset to queued and restarted.
// Stages not in this map are considered non-idempotent (e.g. "writing_artifact").
var IdempotentProgressStages = map[string]bool{
	"":              true, // no stage set yet (claimed but not started)
	"initializing":  true,
	"fetching_data": true,
	"analyzing":     true,
}

// IsValidTransition reports whether moving from current to next is a permitted
// state transition.
func IsValidTransition(current, next ReportStatus) bool {
	for _, a := range validTransitions[current] {
		if a == next {
			return true
		}
	}
	return false
}

// IsIdempotentStatus reports whether a job stuck in status s can be safely
// reset to queued at the status level.  Only queued is idempotent at this
// level; stale running jobs require the finer-grained IdempotentProgressStages
// check on the progress.stage field.
func IsIdempotentStatus(s ReportStatus) bool {
	return s == ReportStatusQueued
}

// ReportJob is one row of the report_jobs table.
type ReportJob struct {
	ID                string          `json:"id"`
	Title             string          `json:"title"`
	Type              string          `json:"type"`
	Scope             json.RawMessage `json:"scope"`
	PeriodStart       time.Time       `json:"period_start"`
	PeriodEnd         time.Time       `json:"period_end"`
	Timezone          string          `json:"timezone"`
	Partial           bool            `json:"partial"`
	IncludeComparison bool            `json:"include_comparison"`
	IncludeBaseline   bool            `json:"include_baseline"`
	IncludeRawSamples bool            `json:"include_raw_samples"`
	CriticalOnly      bool            `json:"critical_only"`
	ExcludeMuted      bool            `json:"exclude_muted"`
	Status            ReportStatus    `json:"status"`
	Progress          json.RawMessage `json:"progress"`
	CancelRequested   bool            `json:"cancel_requested"`
	// ScheduleID is set when this job was fired by a recurring schedule
	// rather than created manually via the report builder.
	ScheduleID       *string         `json:"schedule_id,omitempty"`
	Analysis         json.RawMessage `json:"analysis,omitempty"`
	Coverage         json.RawMessage `json:"coverage,omitempty"`
	GeneratorVersion int             `json:"generator_version"`
	ErrorCode        *string         `json:"error_code,omitempty"`
	ErrorMessage     *string         `json:"error_message,omitempty"`
	RequesterID      int64           `json:"requester_id"`
	OwnerID          int64           `json:"owner_id"`
	ClaimedBy        *string         `json:"claimed_by,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	ClaimedAt        *time.Time      `json:"claimed_at,omitempty"`
	StartedAt        *time.Time      `json:"started_at,omitempty"`
	CompletedAt      *time.Time      `json:"completed_at,omitempty"`
}

// ReportArtifact is one row of the report_artifacts table.
type ReportArtifact struct {
	ID         string    `json:"id"`
	JobID      string    `json:"job_id"`
	Format     string    `json:"format"`
	StorageKey string    `json:"storage_key"`
	SizeBytes  *int64    `json:"size_bytes,omitempty"`
	Checksum   *string   `json:"checksum,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// ReportDimensionSnapshot is one row of the report_dimension_snapshots table.
type ReportDimensionSnapshot struct {
	ID            string    `json:"id"`
	JobID         string    `json:"job_id"`
	TargetID      int64     `json:"target_id"`
	DeviceID      int64     `json:"device_id"`
	DeviceName    string    `json:"device_name"`
	PanelName     *string   `json:"panel_name,omitempty"`
	DashboardName *string   `json:"dashboard_name,omitempty"`
	UserID        *int64    `json:"user_id,omitempty"`
	SnapshotAt    time.Time `json:"snapshot_at"`
}

// CreateJobRequest carries the parameters needed to enqueue a new report job.
type CreateJobRequest struct {
	Title             string          `json:"title"`
	Type              string          `json:"type"`
	Scope             json.RawMessage `json:"scope"`
	PeriodStart       time.Time       `json:"period_start"`
	PeriodEnd         time.Time       `json:"period_end"`
	Timezone          string          `json:"timezone"`
	Partial           bool            `json:"partial"`
	IncludeComparison bool            `json:"include_comparison"`
	IncludeBaseline   bool            `json:"include_baseline"`
	IncludeRawSamples bool            `json:"include_raw_samples"`
	CriticalOnly      bool            `json:"critical_only"`
	ExcludeMuted      bool            `json:"exclude_muted"`
	// ScheduleID is set by the schedule runner when it fires a job; empty
	// for manually-created jobs.
	ScheduleID *string `json:"schedule_id,omitempty"`
}
