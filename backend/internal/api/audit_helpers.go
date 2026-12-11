package api

import (
	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

func writeAuditLog(c *gin.Context, store *db.Store, entityType string, entityID int64, actionType string, previousValue interface{}, newValue interface{}) {
	userID := auth.GetUserID(c)
	username := auth.GetUsername(c)
	entryEntityID := entityID
	entryUserID := userID
	entryUsername := username

	entry := &domain.LogEntry{
		UserID:        &entryUserID,
		EntityType:    entityType,
		EntityID:      &entryEntityID,
		ActionType:    actionType,
		PreviousValue: previousValue,
		NewValue:      newValue,
		PerformedBy:   &entryUsername,
	}

	if err := store.InsertLog(c.Request.Context(), entry); err != nil {
		_ = c.Error(err)
	}
}
