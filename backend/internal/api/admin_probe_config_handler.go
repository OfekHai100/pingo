package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/rollup"
	"pinger/backend/internal/sched"
)

type adaptiveStatusProvider interface {
	AdaptiveStatus() sched.AdaptiveStatus
}

type retentionStatusProvider interface {
	RetentionStatus() rollup.RetentionStatus
}

type adminProbeConfigResponse struct {
	sched.AdaptiveStatus
	Retention rollup.RetentionStatus `json:"retention"`
}

func adminProbeConfigHandler(
	provider adaptiveStatusProvider,
	retentionProvider retentionStatusProvider,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		if provider == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"error": "scheduler status is unavailable",
			})
			return
		}
		response := adminProbeConfigResponse{AdaptiveStatus: provider.AdaptiveStatus()}
		if retentionProvider != nil {
			response.Retention = retentionProvider.RetentionStatus()
		}
		c.JSON(http.StatusOK, response)
	}
}
