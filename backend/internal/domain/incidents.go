package domain

import "time"

// Incident is one row of the incidents table: a contiguous period during which
// a target was in DOWN or FLICKERING state as determined by the analytics
// engine. EndedAt nil means the incident is still open.
//
// Computed fields (Status through SampleCount) are read-only; they are set
// by the analytics rollup engine. Technician fields (AcknowledgedAt through
// UpdatedBy) may be written via PATCH /api/analytics/incidents/:id.
type Incident struct {
	ID              int64
	TargetID        int64
	Status          string // DOWN or FLICKERING
	StartedAt       time.Time
	EndedAt         *time.Time
	DurationSeconds *float64
	SampleCount     *int

	// Technician-owned workflow fields — all nullable.
	AcknowledgedAt *time.Time
	AcknowledgedBy *int64
	Notes          *string
	Resolution     *string
	ConfirmedCause *string
	UpdatedAt      *time.Time
	UpdatedBy      *int64
}

// IncidentPatch carries the technician-editable fields for a PATCH request.
// A nil pointer means "leave this field unchanged".
type IncidentPatch struct {
	// Acknowledged: true = set ack now, false = clear ack, nil = no change.
	Acknowledged   *bool
	Notes          *string
	Resolution     *string
	ConfirmedCause *string
}
