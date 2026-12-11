package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
)

type createShareRequest struct {
	UserID *int64 `json:"user_id"` // nil = all users
}

// listUsersHandler returns all approved users (for the share picker).
func listUsersHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		users, err := store.ListApprovedUsers(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת משתמשים"})
			return
		}
		c.JSON(http.StatusOK, users)
	}
}

// getMySharesHandler returns entities the current user is sharing, grouped by entity.
func getMySharesHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		groups, err := store.GetMyShares(c.Request.Context(), userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת שיתופים"})
			return
		}
		c.JSON(http.StatusOK, groups)
	}
}

// getSharedWithMeHandler returns all dashboards/panels shared with the current user.
func getSharedWithMeHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)

		if role == "admin" {
			// Admins see all dashboards with full panel/device data for accurate counters.
			dashboards, err := store.ListAllDashboardsWithPanels(c.Request.Context())
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת לוחות הבקרה"})
				return
			}
			c.JSON(http.StatusOK, dashboards)
			return
		}

		dashboards, err := store.GetSharedWithMe(c.Request.Context(), userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת לוחות בקרה משותפים"})
			return
		}
		c.JSON(http.StatusOK, dashboards)
	}
}

// listEntitySharesHandler handles GET /dashboards/:id/shares and GET /panels/:id/shares.
func listEntitySharesHandler(store *db.Store, entityType string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}
		// Verify ownership.
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		if err := requireEntityOwnership(c, store, entityType, id, userID, role.(string)); err != nil {
			return
		}
		shares, err := store.ListSharesForEntity(c.Request.Context(), entityType, id)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת שיתופים"})
			return
		}
		c.JSON(http.StatusOK, shares)
	}
}

// createEntityShareHandler handles POST /dashboards/:id/shares and POST /panels/:id/shares.
func createEntityShareHandler(store *db.Store, entityType string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה לא תקין"})
			return
		}
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		if err := requireEntityOwnership(c, store, entityType, id, userID, role.(string)); err != nil {
			return
		}
		var req createShareRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		// Prevent sharing with oneself.
		if req.UserID != nil && *req.UserID == userID {
			c.JSON(http.StatusBadRequest, gin.H{"error": "לא ניתן לשתף עם עצמך"})
			return
		}
		share, err := store.CreateShare(c.Request.Context(), entityType, id, userID, req.UserID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה ביצירת השיתוף"})
			return
		}
		c.JSON(http.StatusCreated, share)
	}
}

// deleteEntityShareHandler handles DELETE /dashboards/:id/shares/:shareId and panel equivalent.
func deleteEntityShareHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		shareID, err := strconv.ParseInt(c.Param("shareId"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "מזהה שיתוף לא תקין"})
			return
		}
		userID := auth.GetUserID(c)
		if err := store.DeleteShare(c.Request.Context(), shareID, userID, false); err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "שיתוף לא נמצא"})
				return
			}
			if err.Error() == "forbidden" {
				c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה במחיקת השיתוף"})
			return
		}
		c.Status(http.StatusNoContent)
	}
}

// requireEntityOwnership checks that the requesting user owns the entity (or is admin).
// Writes the error response and returns non-nil on failure.
func requireEntityOwnership(c *gin.Context, store *db.Store, entityType string, entityID, userID int64, _ string) error {
	var ownerUserID int64
	var err error
	switch entityType {
	case "dashboard":
		ownerUserID, err = store.GetDashboardOwner(c.Request.Context(), entityID)
	case "panel":
		ownerUserID, err = store.GetPanelOwner(c.Request.Context(), entityID)
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "סוג ישות לא ידוע"})
		return errBadRequest
	}
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "לא נמצא"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאת מסד נתונים"})
		}
		return err
	}
	if ownerUserID != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "אין הרשאה"})
		return errForbidden
	}
	return nil
}

var errBadRequest = &apiError{"bad request"}
var errForbidden = &apiError{"forbidden"}

type apiError struct{ msg string }

func (e *apiError) Error() string { return e.msg }
