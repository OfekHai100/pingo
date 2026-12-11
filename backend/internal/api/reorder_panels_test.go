// Integration test for the regression fix: reorderDashboardPanelsHandler
// used to return the raw store error (err.Error()) to the client, leaking
// internal wording ("panel %d does not belong to dashboard %d") instead of
// the Hebrew-localized message used by every other handler in this file.
// Requires PINGER_TEST_DB_DSN; see openTestDBStore in sensitive_actions_test.go.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
)

func makeReorderPanelsRouter(store *db.Store, secret []byte) *gin.Engine {
	r := gin.New()
	authed := r.Group("/api")
	authed.Use(auth.JWTMiddleware(secret))
	authed.PATCH("/dashboards/:id/panels/order", reorderDashboardPanelsHandler(store))
	return r
}

func TestReorderDashboardPanels_InvalidOrderReturnsLocalizedError(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-reorder-panels")
	r := makeReorderPanelsRouter(store, secret)
	ctx := context.Background()

	userID, tok := createBulkPanelsTestUser(t, store, secret, "reorder")
	dash, err := store.CreateDashboard(ctx, userID, fmt.Sprintf("dash_%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("create dashboard: %v", err)
	}
	panelA, err := store.CreatePanel(ctx, dash.ID, "ReorderPanelA")
	if err != nil {
		t.Fatalf("create panelA: %v", err)
	}

	// Request an order for a panel ID that doesn't belong to this dashboard —
	// triggers ReorderDashboardPanels's "panel %d does not belong to
	// dashboard %d" error.
	bogusPanelID := panelA.ID + 999999
	w := doRequest(r, "PATCH", fmt.Sprintf("/api/dashboards/%d/panels/order", dash.ID), tok, map[string]any{
		"panel_ids": []int64{bogusPanelID},
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400: %s", w.Code, w.Body.String())
	}

	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	if body.Error != "בקשה לא תקינה" {
		t.Errorf("error message = %q, want the generic localized message", body.Error)
	}
	if strings.Contains(body.Error, "does not belong") || strings.Contains(body.Error, fmt.Sprint(bogusPanelID)) {
		t.Errorf("error message leaks internal store wording: %q", body.Error)
	}
}
