package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/db"
)

// statusSummaryHandler exposes the scheduler's in-memory adaptive status
// (target count, per-status counts, effective intervals) without touching
// the database, so it stays available in degraded mode — the one
// device-status signal a client can rely on while /api/devices and friends
// are 503ing. "degraded" mirrors what requireDB would otherwise gate on.
func statusSummaryHandler(store *db.Store, scheduler adaptiveStatusProvider) gin.HandlerFunc {
	return func(c *gin.Context) {
		if scheduler == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "scheduler status is unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"degraded": !store.Available(),
			"status":   scheduler.AdaptiveStatus(),
		})
	}
}
