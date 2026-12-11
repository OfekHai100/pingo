// Integration tests for the bulk panel delete/move handlers: verifies the
// fix for non-transactional, unaudited bulk panel operations. Requires
// PINGER_TEST_DB_DSN; see openTestDBStore in sensitive_actions_test.go.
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
)

func makeBulkPanelsRouter(store *db.Store, secret []byte) *gin.Engine {
	r := gin.New()
	authed := r.Group("/api")
	authed.Use(auth.JWTMiddleware(secret))
	authed.DELETE("/panels/bulk", bulkDeletePanelsHandler(store))
	authed.PATCH("/panels/bulk-move", bulkMovePanelsHandler(store))
	return r
}

// createBulkPanelsTestUser creates a user + JWT for the bulk-panel tests.
func createBulkPanelsTestUser(t *testing.T, store *db.Store, secret []byte, suffix string) (int64, string) {
	t.Helper()
	ctx := context.Background()
	username := fmt.Sprintf("bulk_panels_api_%s_%d", suffix, time.Now().UnixNano())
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

// TestBulkDeletePanels_WritesAuditLogPerPanel is the regression test for
// bulk panel delete having no audit trail (unlike single-panel delete).
func TestBulkDeletePanels_WritesAuditLogPerPanel(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-bulk-panels")
	r := makeBulkPanelsRouter(store, secret)
	ctx := context.Background()

	userID, tok := createBulkPanelsTestUser(t, store, secret, "delete_audit")
	dash, err := store.CreateDashboard(ctx, userID, fmt.Sprintf("dash_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dashboard: %v", err)
	}
	panelA, err := store.CreatePanel(ctx, dash.ID, "APIPanelA")
	if err != nil {
		t.Fatalf("create panelA: %v", err)
	}
	panelB, err := store.CreatePanel(ctx, dash.ID, "APIPanelB")
	if err != nil {
		t.Fatalf("create panelB: %v", err)
	}

	w := doRequest(r, "DELETE", "/api/panels/bulk", tok, map[string]any{
		"panel_ids": []int64{panelA.ID, panelB.ID},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("bulk delete: got %d, body=%s", w.Code, w.Body.String())
	}

	entries, err := store.ListCRUDHistory(ctx, userID, false, "panel", "delete", nil, nil)
	if err != nil {
		t.Fatalf("ListCRUDHistory: %v", err)
	}
	found := map[int64]bool{}
	for _, e := range entries {
		if e.EntityID != nil {
			found[*e.EntityID] = true
		}
	}
	if !found[panelA.ID] || !found[panelB.ID] {
		t.Errorf("audit log missing entries for bulk-deleted panels: found=%v, want both %d and %d", found, panelA.ID, panelB.ID)
	}
}

// TestBulkMovePanels_WritesAuditLogPerPanel is the regression test for bulk
// panel move having no audit trail.
func TestBulkMovePanels_WritesAuditLogPerPanel(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-bulk-panels")
	r := makeBulkPanelsRouter(store, secret)
	ctx := context.Background()

	userID, tok := createBulkPanelsTestUser(t, store, secret, "move_audit")
	srcDash, err := store.CreateDashboard(ctx, userID, fmt.Sprintf("src_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create src dashboard: %v", err)
	}
	dstDash, err := store.CreateDashboard(ctx, userID, fmt.Sprintf("dst_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dst dashboard: %v", err)
	}
	panelA, err := store.CreatePanel(ctx, srcDash.ID, "MovePanelA")
	if err != nil {
		t.Fatalf("create panelA: %v", err)
	}

	w := doRequest(r, "PATCH", "/api/panels/bulk-move", tok, map[string]any{
		"panel_ids":           []int64{panelA.ID},
		"target_dashboard_id": dstDash.ID,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("bulk move: got %d, body=%s", w.Code, w.Body.String())
	}

	entries, err := store.ListCRUDHistory(ctx, userID, false, "panel", "update", nil, nil)
	if err != nil {
		t.Fatalf("ListCRUDHistory: %v", err)
	}
	found := false
	for _, e := range entries {
		if e.EntityID != nil && *e.EntityID == panelA.ID {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("audit log missing entry for bulk-moved panel %d", panelA.ID)
	}
}

// TestBulkMovePanels_NameConflictLeavesNoAuditEntries verifies that a failed
// (rolled-back) bulk move writes no audit entries at all — the audit loop
// only runs after MovePanelsToDashboardBulk succeeds.
func TestBulkMovePanels_NameConflictLeavesNoAuditEntries(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-bulk-panels")
	r := makeBulkPanelsRouter(store, secret)
	ctx := context.Background()

	userID, tok := createBulkPanelsTestUser(t, store, secret, "move_conflict")
	srcDash, err := store.CreateDashboard(ctx, userID, fmt.Sprintf("src_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create src dashboard: %v", err)
	}
	dstDash, err := store.CreateDashboard(ctx, userID, fmt.Sprintf("dst_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dst dashboard: %v", err)
	}
	panelDup, err := store.CreatePanel(ctx, srcDash.ID, "ConflictPanel")
	if err != nil {
		t.Fatalf("create panelDup: %v", err)
	}
	if _, err := store.CreatePanel(ctx, dstDash.ID, "ConflictPanel"); err != nil {
		t.Fatalf("create conflicting dst panel: %v", err)
	}

	before := time.Now()
	w := doRequest(r, "PATCH", "/api/panels/bulk-move", tok, map[string]any{
		"panel_ids":           []int64{panelDup.ID},
		"target_dashboard_id": dstDash.ID,
	})
	// Regression check: a name conflict must map to 409 (like single-panel
	// create/update/copy do via db.ErrPanelNameConflict), not a generic 500.
	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409 on name conflict, got %d: %s", w.Code, w.Body.String())
	}

	entries, err := store.ListCRUDHistory(ctx, userID, false, "panel", "update", &before, nil)
	if err != nil {
		t.Fatalf("ListCRUDHistory: %v", err)
	}
	for _, e := range entries {
		if e.EntityID != nil && *e.EntityID == panelDup.ID {
			t.Errorf("audit entry written for a panel move that failed and rolled back: %+v", e)
		}
	}
}
