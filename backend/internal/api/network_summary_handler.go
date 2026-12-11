package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
)

func networkSummaryHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		from, to, ok := parseSummaryWindow(c)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid from/to parameters"})
			return
		}

		params := db.NetworkSummaryParams{
			UserID:       userID,
			IsAdmin:      isAdmin,
			From:         from,
			To:           to,
			ExcludeMuted: c.Query("exclude_muted") == "true",
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		result, err := store.GetNetworkSummary(dbCtx, params)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load network summary"})
			return
		}

		c.JSON(http.StatusOK, result)
	}
}

// parseSummaryWindow reads "from" and "to" query params as Unix seconds.
// Both are required.
func parseSummaryWindow(c *gin.Context) (from, to time.Time, ok bool) {
	fromStr := c.Query("from")
	toStr := c.Query("to")
	if fromStr == "" || toStr == "" {
		return
	}
	fromSec, err1 := strconv.ParseInt(fromStr, 10, 64)
	toSec, err2 := strconv.ParseInt(toStr, 10, 64)
	if err1 != nil || err2 != nil {
		return
	}
	from = time.Unix(fromSec, 0).UTC()
	to = time.Unix(toSec, 0).UTC()
	ok = true
	return
}
