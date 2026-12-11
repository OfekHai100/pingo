package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

var historyEntityTypes = map[string]struct{}{
	"dashboard": {},
	"panel":     {},
	"device":    {},
}

var historyActionTypes = map[string]struct{}{
	"create": {},
	"update": {},
	"delete": {},
}

func listCRUDHistoryHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		entityType := strings.ToLower(strings.TrimSpace(c.Query("entity_type")))
		if entityType != "" {
			if _, ok := historyEntityTypes[entityType]; !ok {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid entity_type"})
				return
			}
		}

		actionType := strings.ToLower(strings.TrimSpace(c.Query("action_type")))
		if actionType != "" {
			if _, ok := historyActionTypes[actionType]; !ok {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid action_type"})
				return
			}
		}

		var fromTime, toTime *time.Time
		if fromStr := strings.TrimSpace(c.Query("from")); fromStr != "" {
			for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02"} {
				if t, err := time.Parse(layout, fromStr); err == nil {
					fromTime = &t
					break
				}
			}
		}
		if toStr := strings.TrimSpace(c.Query("to")); toStr != "" {
			for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02"} {
				if t, err := time.Parse(layout, toStr); err == nil {
					toTime = &t
					break
				}
			}
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		entries, err := store.ListCRUDHistory(c.Request.Context(), userID, isAdmin, entityType, actionType, fromTime, toTime)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list history"})
			return
		}
		if entries == nil {
			entries = []domain.LogEntry{}
		}
		c.JSON(http.StatusOK, entries)
	}
}
