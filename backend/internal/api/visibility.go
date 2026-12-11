package api

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/domain"
)

// visibilityStore is the subset of db.Store that the visibility helpers need.
// All production callers pass *db.Store; tests pass a mock.
type visibilityStore interface {
	GetUserDashboardAccessLevel(ctx context.Context, dashboardID, userID int64) (string, []int64, error)
	HasVisibleDeviceForTarget(ctx context.Context, targetID, userID int64, isAdmin bool) (bool, error)
}

// applyDeviceAccess checks whether the gin caller can see dev.
// dev must already be populated with UserID, PanelID, and DashboardID
// (satisfied by GetDevice and GetDeviceDetails).
// Returns true if access is allowed. On denial it writes a 404 to c and returns false.
func applyDeviceAccess(c *gin.Context, ctx context.Context, store visibilityStore, dev *domain.Device) bool {
	userID := auth.GetUserID(c)
	role, _ := c.Get(auth.CtxRole)
	if role == "admin" || dev.UserID == userID {
		return true
	}

	accessLevel, panelIDs, err := store.GetUserDashboardAccessLevel(ctx, dev.DashboardID, userID)
	if err != nil || accessLevel == "none" || accessLevel == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "device not found"})
		return false
	}
	if accessLevel == "panel" {
		for _, pid := range panelIDs {
			if pid == dev.PanelID {
				return true
			}
		}
		c.JSON(http.StatusNotFound, gin.H{"error": "device not found"})
		return false
	}
	return true // "full" dashboard share
}

// assertTargetVisible checks that the caller has at least one visible device
// context for targetID. Returns true if access is allowed. On denial it writes
// a 404 (or 500 on DB error) to c and returns false.
func assertTargetVisible(c *gin.Context, ctx context.Context, store visibilityStore, targetID int64) bool {
	userID := auth.GetUserID(c)
	role, _ := c.Get(auth.CtxRole)
	isAdmin := role == "admin"

	visible, err := store.HasVisibleDeviceForTarget(ctx, targetID, userID, isAdmin)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify access"})
		return false
	}
	if !visible {
		c.JSON(http.StatusNotFound, gin.H{"error": "target not found"})
		return false
	}
	return true
}
