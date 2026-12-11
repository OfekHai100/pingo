package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/db"
)

// hostNetworkHistoryHandler serves persisted gateway/domain-controller status
// transitions (see internal/hostnet.Monitor and migration 057) — system-wide,
// not user-scoped, matching the live /host-network/status endpoint.
func hostNetworkHistoryHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit, _ := strconv.Atoi(c.Query("limit"))
		offset, _ := strconv.Atoi(c.Query("offset"))

		result, err := store.ListHostNetworkHistory(c.Request.Context(), limit, offset)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load host network history"})
			return
		}
		c.JSON(http.StatusOK, result)
	}
}
