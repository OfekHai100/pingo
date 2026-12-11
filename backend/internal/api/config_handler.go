package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/config"
)

// runtimeConfigHandler returns the effective runtime configuration values that
// the frontend needs to match backend display behaviour.  Authenticated only —
// this endpoint must not leak server internals to unauthenticated callers.
func runtimeConfigHandler(cfg *config.Config) gin.HandlerFunc {
	effective := cfg.Ping.Thresholds.EffectiveCapQualityByStatus()
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"cap_quality_by_status": effective,
		})
	}
}
