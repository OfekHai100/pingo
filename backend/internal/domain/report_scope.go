package domain

import "errors"

// ScopeKind identifies which entity type constrains the report scope.
type ScopeKind string

const (
	// ScopeKindAll includes all entities visible to the requester.
	ScopeKindAll ScopeKind = "all"
	// ScopeKindDashboard restricts to the specified dashboard IDs.
	ScopeKindDashboard ScopeKind = "dashboard"
	// ScopeKindPanel restricts to the specified panel IDs.
	ScopeKindPanel ScopeKind = "panel"
	// ScopeKindDevice restricts to the specified device IDs.
	ScopeKindDevice ScopeKind = "device"
)

// ReportScope is the JSON-encoded scope field of a report_job row.
// Exactly one of the ID slices is non-empty; Kind determines which one applies.
type ReportScope struct {
	Kind         ScopeKind `json:"kind"`
	DashboardIDs []int64   `json:"dashboard_ids,omitempty"`
	PanelIDs     []int64   `json:"panel_ids,omitempty"`
	DeviceIDs    []int64   `json:"device_ids,omitempty"`
}

var (
	// ErrHiddenScopeIDs is returned when one or more explicitly requested scope
	// IDs are not visible to the requester. We never broaden or silently drop them.
	ErrHiddenScopeIDs = errors.New("one or more requested scope IDs are not visible")

	// ErrEmptyScope is returned when scope resolution yields no visible devices.
	ErrEmptyScope = errors.New("report scope contains no visible devices")
)
