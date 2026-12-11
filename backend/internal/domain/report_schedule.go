package domain

import (
	"encoding/json"
	"time"
)

// RecurPeriod names the recurrence cadence for a report schedule.
type RecurPeriod string

const (
	// RecurPeriodShift12h matches this app's operational shift definition
	// used elsewhere (see NetworkSummary.vue): day 09:00–21:00, night 21:00–09:00.
	RecurPeriodShift12h     RecurPeriod = "shift_12h"     // day/night 12-hour shifts
	RecurPeriodDaily        RecurPeriod = "daily"         // full calendar day
	RecurPeriodWeeklySunday RecurPeriod = "weekly_sunday" // Sun 00:00 – Sat 23:59
	RecurPeriodMonthly      RecurPeriod = "monthly"       // full calendar month
)

// ValidRecurPeriods is the set of accepted recur_period strings.
var ValidRecurPeriods = map[RecurPeriod]bool{
	RecurPeriodShift12h:     true,
	RecurPeriodDaily:        true,
	RecurPeriodWeeklySunday: true,
	RecurPeriodMonthly:      true,
}

// ReportSchedule is one row of the report_schedules table.
type ReportSchedule struct {
	ID                string          `json:"id"`
	Title             string          `json:"title"`
	Type              string          `json:"type"`
	Scope             json.RawMessage `json:"scope"`
	Timezone          string          `json:"timezone"`
	RecurPeriod       RecurPeriod     `json:"recur_period"`
	Partial           bool            `json:"partial"`
	IncludeComparison bool            `json:"include_comparison"`
	IncludeBaseline   bool            `json:"include_baseline"`
	IncludeRawSamples bool            `json:"include_raw_samples"`
	CriticalOnly      bool            `json:"critical_only"`
	ExcludeMuted      bool            `json:"exclude_muted"`
	Recipients        json.RawMessage `json:"recipients,omitempty"`
	Paused            bool            `json:"paused"`
	NextRunAt         *time.Time      `json:"next_run_at,omitempty"`
	LastRunAt         *time.Time      `json:"last_run_at,omitempty"`
	LastJobID         *string         `json:"last_job_id,omitempty"`
	LastErrorCode     *string         `json:"last_error_code,omitempty"`
	LastErrorMsg      *string         `json:"last_error_msg,omitempty"`
	OwnerID           int64           `json:"owner_id"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

// CreateScheduleRequest is the API request body for creating a schedule.
type CreateScheduleRequest struct {
	Title             string          `json:"title"`
	Type              string          `json:"type"`
	Scope             json.RawMessage `json:"scope"`
	Timezone          string          `json:"timezone"`
	RecurPeriod       RecurPeriod     `json:"recur_period"`
	Partial           bool            `json:"partial"`
	IncludeComparison bool            `json:"include_comparison"`
	IncludeBaseline   bool            `json:"include_baseline"`
	IncludeRawSamples bool            `json:"include_raw_samples"`
	CriticalOnly      bool            `json:"critical_only"`
	ExcludeMuted      bool            `json:"exclude_muted"`
	Recipients        json.RawMessage `json:"recipients,omitempty"`
}

// UpdateScheduleRequest carries the mutable fields from the API.
type UpdateScheduleRequest struct {
	Title             *string         `json:"title,omitempty"`
	Paused            *bool           `json:"paused,omitempty"`
	Recipients        json.RawMessage `json:"recipients,omitempty"`
	IncludeComparison *bool           `json:"include_comparison,omitempty"`
	IncludeBaseline   *bool           `json:"include_baseline,omitempty"`
	IncludeRawSamples *bool           `json:"include_raw_samples,omitempty"`
	CriticalOnly      *bool           `json:"critical_only,omitempty"`
	ExcludeMuted      *bool           `json:"exclude_muted,omitempty"`
}
