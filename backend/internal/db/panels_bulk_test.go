package db

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// createBulkTestUser creates a user for the bulk panel tests and registers
// cleanup. Dashboards/panels created under it are removed via CASCADE.
func createBulkTestUser(t *testing.T, s *Store, suffix string) int64 {
	t.Helper()
	ctx := context.Background()
	username := fmt.Sprintf("bulk_panel_%s_%d", suffix, time.Now().UnixNano())
	now := time.Now()
	u, err := s.CreateUser(ctx, username, []byte("hash"), "user", &now, "")
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	t.Cleanup(func() {
		s.pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) //nolint:errcheck
	})
	return u.ID
}

// TestDeletePanelsBulk_DeletesAllInOneCall verifies the batched delete
// removes every given panel (functional equivalence to calling DeletePanel
// once per panel, but through the single new bulk method).
func TestDeletePanelsBulk_DeletesAllInOneCall(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	userID := createBulkTestUser(t, s, "delete_all")
	dash, err := s.CreateDashboard(ctx, userID, fmt.Sprintf("dash_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dashboard: %v", err)
	}
	panelA, err := s.CreatePanel(ctx, dash.ID, "PanelA")
	if err != nil {
		t.Fatalf("create panelA: %v", err)
	}
	panelB, err := s.CreatePanel(ctx, dash.ID, "PanelB")
	if err != nil {
		t.Fatalf("create panelB: %v", err)
	}

	if err := s.DeletePanelsBulk(ctx, []int64{panelA.ID, panelB.ID}); err != nil {
		t.Fatalf("DeletePanelsBulk: %v", err)
	}

	var count int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM panels WHERE id = ANY($1)`,
		[]int64{panelA.ID, panelB.ID}).Scan(&count); err != nil {
		t.Fatalf("count remaining panels: %v", err)
	}
	if count != 0 {
		t.Errorf("remaining panels = %d, want 0 (both should be deleted)", count)
	}
}

// TestDeletePanelsBulk_AtomicRollbackOnFailure is the regression test for
// non-transactional bulk delete: when the operation fails partway, nothing
// committed should remain — either all panels are deleted, or none are.
// Forces the failure via an already-cancelled context so the transaction
// aborts deterministically.
func TestDeletePanelsBulk_AtomicRollbackOnFailure(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	userID := createBulkTestUser(t, s, "delete_rollback")
	dash, err := s.CreateDashboard(ctx, userID, fmt.Sprintf("dash_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dashboard: %v", err)
	}
	panelA, err := s.CreatePanel(ctx, dash.ID, "PanelA")
	if err != nil {
		t.Fatalf("create panelA: %v", err)
	}
	panelB, err := s.CreatePanel(ctx, dash.ID, "PanelB")
	if err != nil {
		t.Fatalf("create panelB: %v", err)
	}
	t.Cleanup(func() {
		s.pool.Exec(context.Background(), `DELETE FROM panels WHERE id = ANY($1)`, //nolint:errcheck
			[]int64{panelA.ID, panelB.ID})
	})

	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := s.DeletePanelsBulk(cancelledCtx, []int64{panelA.ID, panelB.ID}); err == nil {
		t.Fatal("expected an error from the cancelled context, got nil")
	}

	var count int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM panels WHERE id = ANY($1)`,
		[]int64{panelA.ID, panelB.ID}).Scan(&count); err != nil {
		t.Fatalf("count remaining panels: %v", err)
	}
	if count != 2 {
		t.Errorf("remaining panels = %d, want 2 (a failed bulk delete must not partially commit)", count)
	}
}

// TestMovePanelsToDashboardBulk_AtomicRollbackOnNameConflict is the
// regression test for non-transactional bulk move: a name conflict on the
// second panel must roll back the first panel's already-applied move too,
// proving the batch is genuinely all-or-nothing rather than a bare loop.
func TestMovePanelsToDashboardBulk_AtomicRollbackOnNameConflict(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	userID := createBulkTestUser(t, s, "move_rollback")
	srcDash, err := s.CreateDashboard(ctx, userID, fmt.Sprintf("src_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create src dashboard: %v", err)
	}
	dstDash, err := s.CreateDashboard(ctx, userID, fmt.Sprintf("dst_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dst dashboard: %v", err)
	}

	panelA, err := s.CreatePanel(ctx, srcDash.ID, "PanelA")
	if err != nil {
		t.Fatalf("create panelA: %v", err)
	}
	panelDup, err := s.CreatePanel(ctx, srcDash.ID, "Dup")
	if err != nil {
		t.Fatalf("create panelDup: %v", err)
	}
	// Target dashboard already has a panel named "Dup" — moving panelDup
	// there must collide on the unique (dashboard_id, lower(name)) index.
	if _, err := s.CreatePanel(ctx, dstDash.ID, "Dup"); err != nil {
		t.Fatalf("create conflicting dst panel: %v", err)
	}

	err = s.MovePanelsToDashboardBulk(ctx, []int64{panelA.ID, panelDup.ID}, dstDash.ID)
	if err == nil {
		t.Fatal("expected a name-conflict error, got nil")
	}

	var gotDashboardID int64
	if err := s.pool.QueryRow(ctx, `SELECT dashboard_id FROM panels WHERE id = $1`, panelA.ID).
		Scan(&gotDashboardID); err != nil {
		t.Fatalf("query panelA: %v", err)
	}
	if gotDashboardID != srcDash.ID {
		t.Errorf("panelA dashboard_id = %d, want unchanged %d (rollback must revert the first panel's move too)",
			gotDashboardID, srcDash.ID)
	}
}

// TestGetPanelsAuditInfo_ReturnsPreOperationMetadata verifies the audit
// snapshot used by the bulk handlers captures name/dashboard_id correctly.
func TestGetPanelsAuditInfo_ReturnsPreOperationMetadata(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	userID := createBulkTestUser(t, s, "audit_info")
	dash, err := s.CreateDashboard(ctx, userID, fmt.Sprintf("dash_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dashboard: %v", err)
	}
	panelA, err := s.CreatePanel(ctx, dash.ID, "AuditPanelA")
	if err != nil {
		t.Fatalf("create panelA: %v", err)
	}
	t.Cleanup(func() {
		s.pool.Exec(context.Background(), `DELETE FROM panels WHERE id = $1`, panelA.ID) //nolint:errcheck
	})

	infos, err := s.GetPanelsAuditInfo(ctx, []int64{panelA.ID})
	if err != nil {
		t.Fatalf("GetPanelsAuditInfo: %v", err)
	}
	if len(infos) != 1 {
		t.Fatalf("infos = %+v, want 1 entry", infos)
	}
	if infos[0].ID != panelA.ID || infos[0].Name != "AuditPanelA" || infos[0].DashboardID != dash.ID {
		t.Errorf("infos[0] = %+v, want {ID:%d Name:AuditPanelA DashboardID:%d}", infos[0], panelA.ID, dash.ID)
	}
}
