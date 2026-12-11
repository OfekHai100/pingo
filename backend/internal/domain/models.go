package domain

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"time"
)

var (
	ErrNotFound        = errors.New("not found")
	ErrAlreadyResolved = errors.New("already resolved")
	ErrIsAdmin         = errors.New("target is an admin")
)

// Status constants for targets.
const (
	StatusUnknown    = "UNKNOWN"
	StatusUp         = "UP"
	StatusDown       = "DOWN"
	StatusFlickering = "FLICKERING"
)

type QualityLevel string

const (
	QualityUnknown  QualityLevel = "UNKNOWN"
	QualityGood     QualityLevel = "GOOD"
	QualityDegraded QualityLevel = "DEGRADED"
	QualityBad      QualityLevel = "BAD"
)

// StatusToInt maps status strings to Prometheus gauge values.
func StatusToInt(s string) int {
	switch s {
	case StatusDown:
		return 0
	case StatusFlickering:
		return 1
	case StatusUp:
		return 2
	default:
		return -1
	}
}

// StatusFromInt maps Prometheus gauge values to status strings.
func StatusFromInt(i int) string {
	switch i {
	case 0:
		return StatusDown
	case 1:
		return StatusFlickering
	case 2:
		return StatusUp
	default:
		return StatusUnknown
	}
}

// CapQualityByStatus returns the quality level adjusted for display based on
// the current status. When enabled:
//   - DOWN always shows as BAD regardless of internal quality.
//   - FLICKERING shows at most DEGRADED (never GOOD).
//
// The internal quality stored in the database is not affected; this is a
// display-only transformation.
func CapQualityByStatus(status string, quality QualityLevel) QualityLevel {
	switch status {
	case StatusDown:
		return QualityBad
	case StatusFlickering:
		if quality == QualityGood {
			return QualityDegraded
		}
	}
	return quality
}

func NormalizeQuality(q QualityLevel) QualityLevel {
	switch q {
	case QualityUnknown, QualityGood, QualityDegraded, QualityBad:
		return q
	default:
		return QualityUnknown
	}
}

// QualityToInt maps quality strings to Prometheus gauge values.
func QualityToInt(q QualityLevel) int {
	switch NormalizeQuality(q) {
	case QualityBad:
		return 0
	case QualityDegraded:
		return 1
	case QualityGood:
		return 2
	default:
		return -1
	}
}

func (q *QualityLevel) Scan(value interface{}) error {
	if q == nil {
		return fmt.Errorf("quality scan target is nil")
	}

	switch v := value.(type) {
	case nil:
		*q = QualityUnknown
	case string:
		*q = NormalizeQuality(QualityLevel(v))
	case []byte:
		*q = NormalizeQuality(QualityLevel(string(v)))
	default:
		return fmt.Errorf("unsupported quality value %T", value)
	}
	return nil
}

func (q QualityLevel) Value() (driver.Value, error) {
	return string(NormalizeQuality(q)), nil
}

type User struct {
	ID           int64      `json:"id"`
	Username     string     `json:"username"`
	PasswordHash []byte     `json:"-"`
	Role         string     `json:"role"`
	CreatedAt    time.Time  `json:"created_at"`
	ApprovedAt   *time.Time `json:"approved_at,omitempty"`
	Note         *string    `json:"note,omitempty"`
}

type Dashboard struct {
	ID            int64   `json:"id"`
	UserID        int64   `json:"user_id"`
	Name          string  `json:"name"`
	Note          *string `json:"note,omitempty"`
	Panels        []Panel `json:"panels,omitempty"`
	IsShared      bool    `json:"is_shared,omitempty"`      // true when accessed via a share (not owned)
	OwnerUsername string  `json:"owner_username,omitempty"` // set on shared-with-me listings
}

type Share struct {
	ID               int64     `json:"id"`
	EntityType       string    `json:"entity_type"`
	EntityID         int64     `json:"entity_id"`
	OwnerUserID      int64     `json:"owner_user_id"`
	SharedToUserID   *int64    `json:"shared_to_user_id"`
	SharedToUsername string    `json:"shared_to_username,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

// ShareGroup groups all shares for one entity (dashboard or panel) owned by the current user.
type ShareGroup struct {
	EntityType    string  `json:"entity_type"`
	EntityID      int64   `json:"entity_id"`
	EntityName    string  `json:"entity_name"`
	DashboardName string  `json:"dashboard_name,omitempty"` // set when entity_type == "panel"
	DashboardID   int64   `json:"dashboard_id,omitempty"`   // set when entity_type == "panel"
	Shares        []Share `json:"shares"`
}

type Panel struct {
	ID          int64    `json:"id"`
	DashboardID int64    `json:"dashboard_id"`
	Name        string   `json:"name"`
	Note        *string  `json:"note,omitempty"`
	SortOrder   int      `json:"sort_order"`
	Devices     []Device `json:"devices,omitempty"`
}

type Device struct {
	ID                       int64      `json:"id"`
	PanelID                  int64      `json:"panel_id"`
	UserID                   int64      `json:"user_id"`
	Name                     string     `json:"name"`
	Note                     *string    `json:"note,omitempty"`
	TargetID                 int64      `json:"target_id"`
	Type                     string     `json:"type"`
	IsCritical               bool       `json:"is_critical"`
	NotificationsMuted       bool       `json:"notifications_muted"`
	NotificationsMutedAlways bool       `json:"notifications_muted_always,omitempty"`
	NotificationsMutedUntil  *time.Time `json:"notifications_muted_until,omitempty"`
	SortOrder                int        `json:"sort_order"`
	// Denormalized from target for API responses
	Status           string       `json:"status,omitempty"`
	Quality          QualityLevel `json:"quality,omitempty"`
	LatencyMs        *int         `json:"latency_ms,omitempty"`
	Loss             *float32     `json:"packet_loss_pct,omitempty"`
	JitterMs         *int         `json:"jitter_ms,omitempty"`
	LastUpAt         *time.Time   `json:"last_up_at,omitempty"`
	LastDownAt       *time.Time   `json:"last_down_at,omitempty"`
	LastDegradedAt   *time.Time   `json:"last_degraded_at,omitempty"`
	LastFlickeringAt *time.Time   `json:"last_flickering_at,omitempty"`
	LastCheckedAt    *time.Time   `json:"last_checked_at,omitempty"`
	IP               string       `json:"ip,omitempty"`
	PanelName        string       `json:"panel_name,omitempty"`
	DashboardID      int64        `json:"dashboard_id,omitempty"`
	DashboardName    string       `json:"dashboard_name,omitempty"`
	OneBefore        *OneBefore   `json:"one_before,omitempty"`
}

type Topology struct {
	ID     int64           `json:"id"`
	UserID int64           `json:"user_id"`
	Name   string          `json:"name"`
	Note   *string         `json:"note,omitempty"`
	Nodes  []TopologyNode  `json:"nodes,omitempty"`
	Edges  []TopologyEdge  `json:"edges,omitempty"`
	Blocks []TopologyBlock `json:"blocks,omitempty"`
	// CreatedAt, AutoCreated and Saved back the auto-cleanup of
	// correlated-outage topologies: only AutoCreated rows are ever purged, and
	// only once older than the current effective retention window - Saved
	// (user-pinned, mirrors saved_summaries) exempts a row from that cleanup
	// indefinitely.
	CreatedAt   time.Time `json:"created_at"`
	AutoCreated bool      `json:"auto_created"`
	Saved       bool      `json:"saved"`
}

type TopologyNode struct {
	ID         int64   `json:"id"`
	TopologyID int64   `json:"topology_id"`
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	DeviceID   *int64  `json:"device_id,omitempty"`
	// IP is a user-entered address for standalone nodes only (no linked
	// device to derive one from). Always nil when DeviceID is set - the
	// linked device's own IP is authoritative for display in that case.
	IP *string `json:"ip,omitempty"`
	// Status is a user-chosen UP/FLICKERING/DOWN for standalone nodes only,
	// since they have no linked device to derive a live status from. Ignored
	// for display when DeviceID is set - the linked device's own status is
	// authoritative in that case (see LinkedDevice.Status).
	Status string `json:"status"`
	// LinkedDevice is populated on read when DeviceID is set, carrying the
	// device's live Status/Quality/IP/DashboardName/PanelName for display.
	LinkedDevice *Device `json:"linked_device,omitempty"`
}

type TopologyEdge struct {
	ID         int64   `json:"id"`
	TopologyID int64   `json:"topology_id"`
	NodeAID    int64   `json:"node_a_id"`
	NodeBID    int64   `json:"node_b_id"`
	Label      *string `json:"label,omitempty"`
	LabelSize  int     `json:"label_size"`
}

// TopologyBlock is a purely visual background rectangle a user can place on
// a topology canvas to group/label an area (e.g. "DMZ", "Access Layer North").
// It never participates in device collision checks or wire obstacle-avoidance -
// devices are meant to sit on top of it.
type TopologyBlock struct {
	ID         int64   `json:"id"`
	TopologyID int64   `json:"topology_id"`
	Title      string  `json:"title"`
	TitleSize  int     `json:"title_size"`
	Note       *string `json:"note,omitempty"`
	NoteSize   int     `json:"note_size"`
	Color      string  `json:"color"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Width      float64 `json:"width"`
	Height     float64 `json:"height"`
}

type Target struct {
	ID             int64        `json:"id"`
	IP             string       `json:"ip"`
	LastStatus     string       `json:"last_status"`
	LastQuality    QualityLevel `json:"last_quality"`
	LastLatencyMs  *int         `json:"last_latency_ms,omitempty"`
	LastPacketLoss *float32     `json:"last_packet_loss_pct,omitempty"`
	LastJitterMs   *int         `json:"last_jitter_ms,omitempty"`
	LastCheckedAt  *time.Time   `json:"last_checked_at,omitempty"`
	OneBefore      *OneBefore   `json:"one_before,omitempty"`
}

type DailyRollup struct {
	TargetID       int64     `json:"target_id"`
	Day            time.Time `json:"day"`
	UptimePct      float32   `json:"uptime_pct"`
	AvgLatencyMs   *int      `json:"avg_latency_ms,omitempty"`
	FlickerMinutes int       `json:"flicker_minutes"`
	DownMinutes    int       `json:"down_minutes"`
	UpMinutes      int       `json:"up_minutes"`
}

type LogEntry struct {
	ID            int64       `json:"id"`
	UserID        *int64      `json:"user_id,omitempty"`
	EntityType    string      `json:"entity_type"`
	EntityID      *int64      `json:"entity_id,omitempty"`
	ActionType    string      `json:"action_type"`
	PreviousValue interface{} `json:"previous_value,omitempty"`
	NewValue      interface{} `json:"new_value,omitempty"`
	PerformedBy   *string     `json:"performed_by,omitempty"`
	Timestamp     time.Time   `json:"timestamp"`
}

type PasswordResetRequest struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	Username    string     `json:"username"`
	RequestedAt time.Time  `json:"requested_at"`
	Status      string     `json:"status"`
	ResolvedAt  *time.Time `json:"resolved_at,omitempty"`
	Note        *string    `json:"note,omitempty"`
}

// RegistrationHistoryItem is a unified view of approved and rejected registrations.
type RegistrationHistoryItem struct {
	ID           int64      `json:"id"`
	Username     string     `json:"username"`
	RegisteredAt *time.Time `json:"registered_at"`
	ResolvedAt   *time.Time `json:"resolved_at"`
	Status       string     `json:"status"` // "approved" | "rejected"
	Role         string     `json:"role,omitempty"`
	Note         *string    `json:"note,omitempty"`
}

// PanelPreference captures a single user's view layout choice for one panel.
// Minimized and MultiRow are personal display state that must never be shared.
type PanelPreference struct {
	PanelID   int64 `json:"panel_id"`
	Minimized bool  `json:"minimized"`
	MultiRow  bool  `json:"multi_row"`
}

type OneBefore struct {
	Address     string `json:"address"`
	IsFlapping  bool   `json:"is_flapping"`
	IsMonitored bool   `json:"is_monitored"`
	Status      string `json:"status,omitempty"`
	TargetID    *int64 `json:"target_id,omitempty"`
	DeviceID    *int64 `json:"device_id,omitempty"`
	DeviceName  string `json:"device_name,omitempty"`
}
