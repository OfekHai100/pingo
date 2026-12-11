package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
)

// getDeviceDetailsHandler serves GET /api/devices/:id/details.
//
// Returns device metadata merged with a complete target snapshot
// (last_checked_at, one_before, IP, latency/loss/jitter) in a single response,
// eliminating the sequential GET /devices/:id + GET /targets/:id/snapshot pattern.
//
// Permission model:
//   - Device owner (device.user_id == caller) or admin: full access.
//   - Dashboard share (full access level): full access.
//   - Panel share: allowed only when the device's panel is in the share list.
//   - Otherwise: 404 (not 403, to avoid device enumeration).
func getDeviceDetailsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
			return
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		dev, err := store.GetDeviceDetails(ctx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "device not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to get device"})
			return
		}

		if !applyDeviceAccess(c, ctx, store, dev) {
			return
		}

		// Enrich one_before with live monitoring metadata for this user.
		if dev.OneBefore != nil && dev.OneBefore.Address != "" {
			monitoredByIP, mErr := store.MonitoredHopMetaForUser(ctx, userID, isAdmin, []string{dev.OneBefore.Address})
			if mErr == nil {
				dev.OneBefore = mergeOneBeforeWithMonitoredData(dev.OneBefore, monitoredByIP)
			}
		}

		c.JSON(http.StatusOK, dev)
	}
}
