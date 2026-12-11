package prombridge

import (
	"context"
	"time"
)

// BridgeSample is one (target_id, timestamp, value) triple returned by bridge DB queries.
type BridgeSample struct {
	TargetID  int64
	Timestamp time.Time
	Value     float64
}

// Store is the subset of db.Store required by prombridge.
type Store interface {
	// GetVisibleTargetIDs returns all target IDs visible to userID.
	// Admins receive all target IDs that have at least one device.
	GetVisibleTargetIDs(ctx context.Context, userID int64, isAdmin bool) ([]int64, error)

	// GetUserByLogin looks up a pinger user by their username/login.
	// Returns (userID, role, nil) on success; (0, "", err) when not found.
	GetUserByLogin(ctx context.Context, login string) (int64, string, error)

	// FetchBridgeRawSamples returns raw ping_history data for the given metric.
	// targetIDs is never empty (caller ensures this).
	FetchBridgeRawSamples(ctx context.Context, targetIDs []int64, col string, start, end time.Time) ([]BridgeSample, error)

	// FetchBridgeHourlySamples returns target_hourly_rollup data.
	FetchBridgeHourlySamples(ctx context.Context, targetIDs []int64, col string, start, end time.Time) ([]BridgeSample, error)

	// FetchBridgeDailySamples returns target_daily_rollup (v2) data.
	FetchBridgeDailySamples(ctx context.Context, targetIDs []int64, col string, start, end time.Time) ([]BridgeSample, error)

	// GetTargetIPs returns a map from target ID to IP string for the given IDs.
	// Missing IDs are silently omitted from the result.
	GetTargetIPs(ctx context.Context, targetIDs []int64) (map[int64]string, error)
}
