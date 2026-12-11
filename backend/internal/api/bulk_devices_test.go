// Integration tests for the bulk device delete/move handlers: verifies the
// fix for non-transactional, unaudited bulk device operations (the same
// issue fixed for panels in bulk_panels_test.go). Requires PINGER_TEST_DB_DSN;
// see openTestDBStore in sensitive_actions_test.go.
package api

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

func makeBulkDevicesRouter(store *db.Store, secret []byte) *gin.Engine {
	r := gin.New()
	authed := r.Group("/api")
	authed.Use(auth.JWTMiddleware(secret))
	authed.DELETE("/devices/bulk", bulkDeleteDevicesHandler(store))
	authed.PATCH("/devices/bulk-move", bulkMoveDevicesHandler(store))
	return r
}

// createBulkDevicesTestUser creates a user + JWT for the bulk-device tests.
func createBulkDevicesTestUser(t *testing.T, store *db.Store, secret []byte, suffix string) (int64, string) {
	t.Helper()
	ctx := context.Background()
	username := fmt.Sprintf("bulk_devices_api_%s_%d", suffix, time.Now().UnixNano())
	now := time.Now()
	u, err := store.CreateUser(ctx, username, []byte("hash"), "user", &now, "")
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	t.Cleanup(func() {
		store.Pool().Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) //nolint:errcheck
	})
	tok := signedToken(t, u.ID, u.Username, "user", secret)
	return u.ID, tok
}

func createBulkDevicesTestDevice(t *testing.T, store *db.Store, panelID, userID int64, name string, ipIdx int) *domain.Device {
	t.Helper()
	n := time.Now().UnixNano() + int64(ipIdx)
	ip := fmt.Sprintf("10.%d.%d.%d", (n>>16)&0xFF, (n>>8)&0xFF, (n^int64(ipIdx))&0xFF)
	dev := &domain.Device{PanelID: panelID, UserID: userID, Name: name, Type: "Server"}
	created, err := store.CreateDevice(context.Background(), dev, ip)
	if err != nil {
		t.Fatalf("create device %q: %v", name, err)
	}
	return created
}

// TestBulkDeleteDevices_WritesAuditLogPerDevice is the regression test for
// bulk device delete having no audit trail (unlike single-device delete).
func TestBulkDeleteDevices_WritesAuditLogPerDevice(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-bulk-devices")
	r := makeBulkDevicesRouter(store, secret)
	ctx := context.Background()

	userID, tok := createBulkDevicesTestUser(t, store, secret, "delete_audit")
	dash, err := store.CreateDashboard(ctx, userID, fmt.Sprintf("dash_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dashboard: %v", err)
	}
	panel, err := store.CreatePanel(ctx, dash.ID, "Panel")
	if err != nil {
		t.Fatalf("create panel: %v", err)
	}
	devA := createBulkDevicesTestDevice(t, store, panel.ID, userID, "APIDevA", 1)
	devB := createBulkDevicesTestDevice(t, store, panel.ID, userID, "APIDevB", 2)

	w := doRequest(r, "DELETE", "/api/devices/bulk", tok, map[string]any{
		"device_ids": []int64{devA.ID, devB.ID},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("bulk delete: got %d, body=%s", w.Code, w.Body.String())
	}

	entries, err := store.ListCRUDHistory(ctx, userID, false, "device", "delete", nil, nil)
	if err != nil {
		t.Fatalf("ListCRUDHistory: %v", err)
	}
	found := map[int64]bool{}
	for _, e := range entries {
		if e.EntityID != nil {
			found[*e.EntityID] = true
		}
	}
	if !found[devA.ID] || !found[devB.ID] {
		t.Errorf("audit log missing entries for bulk-deleted devices: found=%v, want both %d and %d", found, devA.ID, devB.ID)
	}
}

// TestBulkMoveDevices_WritesAuditLogPerDevice is the regression test for bulk
// device move having no audit trail.
func TestBulkMoveDevices_WritesAuditLogPerDevice(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-bulk-devices")
	r := makeBulkDevicesRouter(store, secret)
	ctx := context.Background()

	userID, tok := createBulkDevicesTestUser(t, store, secret, "move_audit")
	srcDash, err := store.CreateDashboard(ctx, userID, fmt.Sprintf("src_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create src dashboard: %v", err)
	}
	srcPanel, err := store.CreatePanel(ctx, srcDash.ID, "Src")
	if err != nil {
		t.Fatalf("create src panel: %v", err)
	}
	dstPanel, err := store.CreatePanel(ctx, srcDash.ID, "Dst")
	if err != nil {
		t.Fatalf("create dst panel: %v", err)
	}
	devA := createBulkDevicesTestDevice(t, store, srcPanel.ID, userID, "MoveDevA", 3)

	w := doRequest(r, "PATCH", "/api/devices/bulk-move", tok, map[string]any{
		"device_ids":      []int64{devA.ID},
		"target_panel_id": dstPanel.ID,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("bulk move: got %d, body=%s", w.Code, w.Body.String())
	}

	entries, err := store.ListCRUDHistory(ctx, userID, false, "device", "update", nil, nil)
	if err != nil {
		t.Fatalf("ListCRUDHistory: %v", err)
	}
	found := false
	for _, e := range entries {
		if e.EntityID != nil && *e.EntityID == devA.ID {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("audit log missing entry for bulk-moved device %d", devA.ID)
	}
}

// TestBulkDeleteDevices_AtomicRollbackViaAPI verifies a bulk delete that
// includes a device the caller doesn't own is rejected outright (via the
// existing CheckDevicesOwnedBy guard) and leaves the owned device untouched
// — proving the ownership check still gates the batch as a whole.
func TestBulkDeleteDevices_AtomicRollbackViaAPI(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-bulk-devices")
	r := makeBulkDevicesRouter(store, secret)
	ctx := context.Background()

	userID, tok := createBulkDevicesTestUser(t, store, secret, "delete_forbidden")
	otherUserID, _ := createBulkDevicesTestUser(t, store, secret, "delete_forbidden_other")

	dash, err := store.CreateDashboard(ctx, userID, fmt.Sprintf("dash_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dashboard: %v", err)
	}
	panel, err := store.CreatePanel(ctx, dash.ID, "Panel")
	if err != nil {
		t.Fatalf("create panel: %v", err)
	}
	devMine := createBulkDevicesTestDevice(t, store, panel.ID, userID, "MineDev", 4)

	otherDash, err := store.CreateDashboard(ctx, otherUserID, fmt.Sprintf("odash_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create other dashboard: %v", err)
	}
	otherPanel, err := store.CreatePanel(ctx, otherDash.ID, "OtherPanel")
	if err != nil {
		t.Fatalf("create other panel: %v", err)
	}
	devOther := createBulkDevicesTestDevice(t, store, otherPanel.ID, otherUserID, "OtherDev", 5)
	t.Cleanup(func() {
		store.Pool().Exec(context.Background(), `DELETE FROM devices WHERE id = $1`, devOther.ID) //nolint:errcheck
	})

	w := doRequest(r, "DELETE", "/api/devices/bulk", tok, map[string]any{
		"device_ids": []int64{devMine.ID, devOther.ID},
	})
	if w.Code == http.StatusOK {
		t.Fatalf("expected forbidden for a batch containing another user's device, got 200: %s", w.Body.String())
	}

	var count int
	if err := store.Pool().QueryRow(ctx, `SELECT COUNT(*) FROM devices WHERE id = $1`, devMine.ID).Scan(&count); err != nil {
		t.Fatalf("count devMine: %v", err)
	}
	if count != 1 {
		t.Errorf("devMine should still exist after a rejected mixed-ownership bulk delete, count=%d", count)
	}
}
