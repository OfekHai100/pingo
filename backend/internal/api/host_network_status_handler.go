package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/hostnet"
)

type hostNetworkStatusProvider interface {
	HostNetworkStatus() hostnet.Status
}

// hostNetworkStatusHandler serves the current host-network state for initial
// page load — the WebSocket host_network_status message only fires on
// transitions, so a freshly loaded client needs a snapshot to render the
// banner (or lack of one) immediately.
func hostNetworkStatusHandler(provider hostNetworkStatusProvider) gin.HandlerFunc {
	return func(c *gin.Context) {
		if provider == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"error": "host network status is unavailable",
			})
			return
		}
		c.JSON(http.StatusOK, provider.HostNetworkStatus())
	}
}
