package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
)

// parseSummaryType reads the "type" query param, restricted to the known
// summary period kinds.
func parseSummaryType(c *gin.Context) (string, bool) {
	t := c.Query("type")
	if t != "shift" && t != "weekend" {
		return "", false
	}
	return t, true
}

func listSavedSummariesHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := dbReadContext(c)
		defer cancel()

		entries, err := store.ListSavedSummaries(ctx)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load saved summaries"})
			return
		}
		if entries == nil {
			entries = []db.SavedSummaryEntry{}
		}
		c.JSON(http.StatusOK, entries)
	}
}

func saveSummaryHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)

		from, to, ok := parseSummaryWindow(c)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid from/to parameters"})
			return
		}
		periodType, ok := parseSummaryType(c)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid type parameter"})
			return
		}

		ctx, cancel := dbReadContext(c)
		defer cancel()

		if err := store.SaveSummary(ctx, from, to, periodType, userID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save summary"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"saved": true})
	}
}

func unsaveSummaryHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		from, to, ok := parseSummaryWindow(c)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid from/to parameters"})
			return
		}
		periodType, ok := parseSummaryType(c)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid type parameter"})
			return
		}

		ctx, cancel := dbReadContext(c)
		defer cancel()

		if err := store.UnsaveSummary(ctx, from, to, periodType); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to unsave summary"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"saved": false})
	}
}
