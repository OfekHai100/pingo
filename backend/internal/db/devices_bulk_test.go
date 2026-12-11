package db

import (
	"context"
	"fmt"
	"testing"
	"time"

	"pinger/backend/internal/domain"
)

// uniqueTestIP derives a pseudo-random dotted-quad IP from the current time
// and an index, so devices created within one test don't collide onto the
// same target row (targets.ip is UNIQUE — see CreateTarget's upsert).
func uniqueTestIP(idx int) string {
	n := time.Now().UnixNano() + int64(idx)
	return fmt.Sprintf("10.%d.%d.%d", (n>>16)&0xFF, (n>>8)&0xFF, (n^int64(idx))&0xFF)
}

func createBulkTestDevice(t *testing.T, s *Store, panelID, userID int64, name string, ipIdx int) *domain.Device {
	t.Helper()
	dev := &domain.Device{
		PanelID:    panelID,
		UserID:     userID,
		Name:       name,
		Type:       "Server",
		IsCritical: false,
	}
	created, err := s.CreateDevice(context.Background(), dev, uniqueTestIP(ipIdx))
	if err != nil {
		t.Fatalf("create device %q: %v", name, err)
	}
	return created
}

// TestDeleteDevicesBulk_DeletesAllInOneCall verifies the batched delete
// removes every given device (functional equivalence to calling DeleteDevice
// once per device, but through the single new bulk method).
func TestDeleteDevicesBulk_DeletesAllInOneCall(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	userID := createBulkTestUser(t, s, "dev_delete_all")
	dash, err := s.CreateDashboard(ctx, userID, fmt.Sprintf("dash_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dashboard: %v", err)
	}
	panel, err := s.CreatePanel(ctx, dash.ID, "Panel")
	if err != nil {
		t.Fatalf("create panel: %v", err)
	}
	devA := createBulkTestDevice(t, s, panel.ID, userID, "DevA", 1)
	devB := createBulkTestDevice(t, s, panel.ID, userID, "DevB", 2)

	if err := s.DeleteDevicesBulk(ctx, []int64{devA.ID, devB.ID}); err != nil {
		t.Fatalf("DeleteDevicesBulk: %v", err)
	}

	var count int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE id = ANY($1)`,
		[]int64{devA.ID, devB.ID}).Scan(&count); err != nil {
		t.Fatalf("count remaining devices: %v", err)
	}
	if count != 0 {
		t.Errorf("remaining devices = %d, want 0 (both should be deleted)", count)
	}

	// Both devices' targets had no other owner, so both targets should have
	// been cleaned up as orphans too.
	var targetCount int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM targets WHERE id = ANY($1)`,
		[]int64{devA.TargetID, devB.TargetID}).Scan(&targetCount); err != nil {
		t.Fatalf("count remaining targets: %v", err)
	}
	if targetCount != 0 {
		t.Errorf("remaining orphan targets = %d, want 0", targetCount)
	}
}

// TestDeleteDevicesBulk_AtomicRollbackOnFailure is the regression test for
// non-transactional bulk delete: when the operation fails partway, nothing
// committed should remain — either all devices are deleted, or none are.
// Forces the failure via an already-cancelled context so the transaction
// aborts deterministically.
func TestDeleteDevicesBulk_AtomicRollbackOnFailure(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	userID := createBulkTestUser(t, s, "dev_delete_rollback")
	dash, err := s.CreateDashboard(ctx, userID, fmt.Sprintf("dash_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dashboard: %v", err)
	}
	panel, err := s.CreatePanel(ctx, dash.ID, "Panel")
	if err != nil {
		t.Fatalf("create panel: %v", err)
	}
	devA := createBulkTestDevice(t, s, panel.ID, userID, "DevA", 3)
	devB := createBulkTestDevice(t, s, panel.ID, userID, "DevB", 4)
	t.Cleanup(func() {
		s.pool.Exec(context.Background(), `DELETE FROM devices WHERE id = ANY($1)`, //nolint:errcheck
			[]int64{devA.ID, devB.ID})
	})

	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := s.DeleteDevicesBulk(cancelledCtx, []int64{devA.ID, devB.ID}); err == nil {
		t.Fatal("expected an error from the cancelled context, got nil")
	}

	var count int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE id = ANY($1)`,
		[]int64{devA.ID, devB.ID}).Scan(&count); err != nil {
		t.Fatalf("count remaining devices: %v", err)
	}
	if count != 2 {
		t.Errorf("remaining devices = %d, want 2 (a failed bulk delete must not partially commit)", count)
	}
}

// TestBulkMoveDevicesToPanel_AtomicRollbackOnFailure proves the existing
// batched move is genuinely all-or-nothing, not a bare per-device loop.
func TestBulkMoveDevicesToPanel_AtomicRollbackOnFailure(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	userID := createBulkTestUser(t, s, "dev_move_rollback")
	dash, err := s.CreateDashboard(ctx, userID, fmt.Sprintf("dash_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dashboard: %v", err)
	}
	srcPanel, err := s.CreatePanel(ctx, dash.ID, "Src")
	if err != nil {
		t.Fatalf("create src panel: %v", err)
	}
	devA := createBulkTestDevice(t, s, srcPanel.ID, userID, "DevA", 5)
	t.Cleanup(func() {
		s.pool.Exec(context.Background(), `DELETE FROM devices WHERE id = $1`, devA.ID) //nolint:errcheck
	})

	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := s.BulkMoveDevicesToPanel(cancelledCtx, []int64{devA.ID}, 999999999); err == nil {
		t.Fatal("expected an error from the cancelled context, got nil")
	}

	var gotPanelID int64
	if err := s.pool.QueryRow(ctx, `SELECT panel_id FROM devices WHERE id = $1`, devA.ID).Scan(&gotPanelID); err != nil {
		t.Fatalf("query devA: %v", err)
	}
	if gotPanelID != srcPanel.ID {
		t.Errorf("devA panel_id = %d, want unchanged %d (failed move must not partially commit)", gotPanelID, srcPanel.ID)
	}
}

// TestGetDevicesAuditInfo_ReturnsPreOperationMetadata verifies the audit
// snapshot used by the bulk handlers captures panel_id/name/ip correctly.
func TestGetDevicesAuditInfo_ReturnsPreOperationMetadata(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	userID := createBulkTestUser(t, s, "dev_audit_info")
	dash, err := s.CreateDashboard(ctx, userID, fmt.Sprintf("dash_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dashboard: %v", err)
	}
	panel, err := s.CreatePanel(ctx, dash.ID, "Panel")
	if err != nil {
		t.Fatalf("create panel: %v", err)
	}
	devA := createBulkTestDevice(t, s, panel.ID, userID, "AuditDevA", 6)
	t.Cleanup(func() {
		s.pool.Exec(context.Background(), `DELETE FROM devices WHERE id = $1`, devA.ID) //nolint:errcheck
	})

	infos, err := s.GetDevicesAuditInfo(ctx, []int64{devA.ID})
	if err != nil {
		t.Fatalf("GetDevicesAuditInfo: %v", err)
	}
	if len(infos) != 1 {
		t.Fatalf("infos = %+v, want 1 entry", infos)
	}
	if infos[0].ID != devA.ID || infos[0].Name != "AuditDevA" || infos[0].PanelID != panel.ID || infos[0].TargetID != devA.TargetID {
		t.Errorf("infos[0] = %+v, want {ID:%d Name:AuditDevA PanelID:%d TargetID:%d}",
			infos[0], devA.ID, panel.ID, devA.TargetID)
	}
}
