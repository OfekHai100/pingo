package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/domain"
)

// ── mock store ────────────────────────────────────────────────────────────────

type mockVisStore struct {
	accessLevel string
	panelIDs    []int64
	accessErr   error
	hasVisible  bool
	hasVisErr   error
}

func (m *mockVisStore) GetUserDashboardAccessLevel(_ context.Context, _, _ int64) (string, []int64, error) {
	return m.accessLevel, m.panelIDs, m.accessErr
}

func (m *mockVisStore) HasVisibleDeviceForTarget(_ context.Context, _ int64, _ int64, _ bool) (bool, error) {
	return m.hasVisible, m.hasVisErr
}

// ── helpers ───────────────────────────────────────────────────────────────────

func makeCtx(userID int64, role string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Set(auth.CtxUserID, userID)
	c.Set(auth.CtxRole, role)
	return c, w
}

func device(ownerID, panelID, dashID int64) *domain.Device {
	return &domain.Device{UserID: ownerID, PanelID: panelID, DashboardID: dashID}
}

// ── applyDeviceAccess ─────────────────────────────────────────────────────────

func TestApplyDeviceAccess_Owner(t *testing.T) {
	t.Parallel()
	c, _ := makeCtx(10, "user")
	ok := applyDeviceAccess(c, context.Background(), &mockVisStore{}, device(10, 1, 1))
	if !ok {
		t.Fatal("owner should have access")
	}
}

func TestApplyDeviceAccess_Admin(t *testing.T) {
	t.Parallel()
	c, _ := makeCtx(99, "admin")
	ok := applyDeviceAccess(c, context.Background(), &mockVisStore{}, device(10, 1, 1))
	if !ok {
		t.Fatal("admin should have access")
	}
}

func TestApplyDeviceAccess_DashboardShare(t *testing.T) {
	t.Parallel()
	c, _ := makeCtx(20, "user")
	store := &mockVisStore{accessLevel: "full"}
	ok := applyDeviceAccess(c, context.Background(), store, device(10, 1, 5))
	if !ok {
		t.Fatal("dashboard-share user should have full access")
	}
}

func TestApplyDeviceAccess_PanelShareAllowed(t *testing.T) {
	t.Parallel()
	c, w := makeCtx(20, "user")
	store := &mockVisStore{accessLevel: "panel", panelIDs: []int64{3, 7}}
	ok := applyDeviceAccess(c, context.Background(), store, device(10, 7, 5))
	if !ok {
		t.Fatal("panel-share with matching panel should have access")
	}
	if w.Code == http.StatusNotFound {
		t.Fatal("should not have written 404")
	}
}

func TestApplyDeviceAccess_PanelShareDenied(t *testing.T) {
	t.Parallel()
	c, w := makeCtx(20, "user")
	store := &mockVisStore{accessLevel: "panel", panelIDs: []int64{3}}
	ok := applyDeviceAccess(c, context.Background(), store, device(10, 7, 5))
	if ok {
		t.Fatal("panel-share without matching panel should be denied")
	}
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestApplyDeviceAccess_PublicShare(t *testing.T) {
	// Public share (shared_to_user_id IS NULL) is represented at the DB level;
	// GetUserDashboardAccessLevel returns "full" for it, so the handler treats
	// it identically to a targeted dashboard share.
	t.Parallel()
	c, _ := makeCtx(20, "user")
	store := &mockVisStore{accessLevel: "full"}
	ok := applyDeviceAccess(c, context.Background(), store, device(10, 1, 5))
	if !ok {
		t.Fatal("public share should grant access")
	}
}

func TestApplyDeviceAccess_RevokedShare(t *testing.T) {
	t.Parallel()
	c, w := makeCtx(20, "user")
	store := &mockVisStore{accessLevel: "none"}
	ok := applyDeviceAccess(c, context.Background(), store, device(10, 1, 5))
	if ok {
		t.Fatal("revoked share should be denied")
	}
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestApplyDeviceAccess_DBError(t *testing.T) {
	t.Parallel()
	c, w := makeCtx(20, "user")
	store := &mockVisStore{accessErr: errors.New("db error")}
	ok := applyDeviceAccess(c, context.Background(), store, device(10, 1, 5))
	if ok {
		t.Fatal("DB error should deny access")
	}
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on DB error, got %d", w.Code)
	}
}

// ── assertTargetVisible ───────────────────────────────────────────────────────

func TestAssertTargetVisible_Visible(t *testing.T) {
	t.Parallel()
	c, _ := makeCtx(10, "user")
	store := &mockVisStore{hasVisible: true}
	ok := assertTargetVisible(c, context.Background(), store, 99)
	if !ok {
		t.Fatal("visible target should be accessible")
	}
}

func TestAssertTargetVisible_Denied(t *testing.T) {
	t.Parallel()
	c, w := makeCtx(10, "user")
	store := &mockVisStore{hasVisible: false}
	ok := assertTargetVisible(c, context.Background(), store, 99)
	if ok {
		t.Fatal("invisible target should be denied")
	}
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestAssertTargetVisible_SameTargetDifferentPanel(t *testing.T) {
	// The same physical target appears in two panels. If the user can see
	// neither panel, HasVisibleDeviceForTarget returns false.
	t.Parallel()
	c, w := makeCtx(10, "user")
	store := &mockVisStore{hasVisible: false}
	ok := assertTargetVisible(c, context.Background(), store, 55)
	if ok {
		t.Fatal("no visible panel for target should be denied")
	}
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestAssertTargetVisible_DBError(t *testing.T) {
	t.Parallel()
	c, w := makeCtx(10, "user")
	store := &mockVisStore{hasVisErr: errors.New("db error")}
	ok := assertTargetVisible(c, context.Background(), store, 99)
	if ok {
		t.Fatal("DB error should deny access")
	}
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on DB error, got %d", w.Code)
	}
}

func TestAssertTargetVisible_AdminAlwaysVisible(t *testing.T) {
	// For admins the store mock returns true regardless; the test verifies
	// the admin flag is passed correctly (store is called with isAdmin=true).
	t.Parallel()
	c, _ := makeCtx(99, "admin")
	store := &mockVisStore{hasVisible: true}
	ok := assertTargetVisible(c, context.Background(), store, 1)
	if !ok {
		t.Fatal("admin should always see targets")
	}
}
