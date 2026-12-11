package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

// getPanelPreferencesHandler returns the caller's view preferences for every
// panel in the given dashboard.  These are personal display choices (minimized /
// multi-row) and are never broadcast via WebSocket.
func getPanelPreferencesHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		dashboardID, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || dashboardID <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid dashboard id"})
			return
		}
		userID := auth.GetUserID(c)

		ctx, cancel := dbReadContext(c)
		defer cancel()

		prefs, err := store.GetDashboardPanelPreferences(ctx, userID, dashboardID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load preferences"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"panel_preferences": prefs})
	}
}

type setPanelPreferencesRequest struct {
	PanelPreferences []domain.PanelPreference `json:"panel_preferences"`
}

// setPanelPreferencesHandler bulk-upserts the caller's view preferences for the
// given dashboard.  The request body carries only the panels whose state has
// changed; omitted panels are untouched.  This endpoint is write-only and never
// triggers a WebSocket broadcast.
func setPanelPreferencesHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		dashboardID, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || dashboardID <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid dashboard id"})
			return
		}
		userID := auth.GetUserID(c)

		var req setPanelPreferencesRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}

		ctx, cancel := dbReadContext(c)
		defer cancel()

		if err := store.SetDashboardPanelPreferences(ctx, userID, dashboardID, req.PanelPreferences); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save preferences"})
			return
		}
		c.Status(http.StatusNoContent)
	}
}
