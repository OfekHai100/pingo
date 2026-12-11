package domain

import "time"

// DeviceDimensionHistory is one row of device_dimension_history: a
// point-in-time snapshot of the attributes of a device.  Valid-time
// boundaries (ValidFrom / ValidUntil) allow the analytics engine to
// reconstruct what a device looked like during any past incident without
// relying on the live devices table.  ValidUntil nil means the row describes
// the device's current configuration.
//
// DeviceID and TargetID are stored as plain integers (not foreign keys in the
// DB) so that removing a device alias or target never cascade-deletes
// historical dimension rows.
type DeviceDimensionHistory struct {
	ID             int64
	DeviceID       int64
	TargetID       int64
	PanelID        *int64
	DashboardID    *int64
	ValidFrom      time.Time
	ValidUntil     *time.Time
	DeviceName     string
	PanelName      *string
	DashboardName  *string
	TargetIP       *string
	UserID         *int64
	DeviceType     *string
	IsCritical     *bool
	IsMuted        *bool
	SortOrder      *int
	PanelSortOrder *int
}
