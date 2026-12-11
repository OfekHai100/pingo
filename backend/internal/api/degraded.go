package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/db"
)

// requireDB 503s any request while the Store has no live database
// connection, before the wrapped handler (or any Store method it calls) can
// run. Applied to every route group that touches Postgres; the small set of
// core routes registered outside these groups (/healthz, /ws,
// /api/config, /api/status/summary) stay reachable in degraded mode.
func requireDB(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !store.Available() {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"error": "database unavailable — running in degraded mode (core monitoring only)",
			})
			return
		}
		c.Next()
	}
}
