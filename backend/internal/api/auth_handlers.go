package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
)

type loginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type registerRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
	Note     string `json:"note"`
}

func loginHandler(store *db.Store, secret []byte) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req loginRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Username = strings.TrimSpace(req.Username)

		user, err := store.GetUserByUsername(c.Request.Context(), req.Username)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusUnauthorized, gin.H{"error": "שם משתמש או סיסמה שגויים"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה פנימית"})
			return
		}

		ok, err := auth.VerifyPassword(user.PasswordHash, req.Password)
		if err != nil || !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "שם משתמש או סיסמה שגויים"})
			return
		}
		if user.ApprovedAt == nil {
			c.JSON(http.StatusForbidden, gin.H{"error": "החשבון ממתין לאישור מנהל"})
			return
		}

		token, err := auth.GenerateJWT(user.ID, user.Username, user.Role, secret)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה ביצירת אסימון"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"token": token,
			"user": gin.H{
				"id":       user.ID,
				"username": user.Username,
				"role":     user.Role,
			},
		})
	}
}

func registerHandler(store *db.Store, _ []byte) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req registerRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "בקשה לא תקינה"})
			return
		}
		req.Username = strings.TrimSpace(req.Username)
		if req.Username == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "שם המשתמש לא יכול להיות ריק"})
			return
		}

		hash, err := auth.HashPassword(req.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בהצפנת הסיסמה"})
			return
		}

		user, err := store.CreateUser(c.Request.Context(), req.Username, hash, "user", nil, req.Note)
		if err != nil {
			c.JSON(http.StatusConflict, gin.H{"error": "שם המשתמש כבר תפוס"})
			return
		}

		c.JSON(http.StatusAccepted, gin.H{
			"ok": true,
			"user": gin.H{
				"id":         user.ID,
				"username":   user.Username,
				"role":       user.Role,
				"created_at": user.CreatedAt,
			},
			"message": "registration submitted and pending admin approval",
		})
	}
}

func profileHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		user, err := store.GetUserByID(c.Request.Context(), userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת הפרופיל"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"id":          user.ID,
			"username":    user.Username,
			"role":        user.Role,
			"created_at":  user.CreatedAt,
			"approved_at": user.ApprovedAt,
		})
	}
}

func changePasswordHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)

		var req struct {
			CurrentPassword string `json:"current_password" binding:"required"`
			NewPassword     string `json:"new_password"     binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "יש לספק סיסמה נוכחית וסיסמה חדשה"})
			return
		}
		if len(strings.TrimSpace(req.NewPassword)) < 8 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "הסיסמה החדשה חייבת להכיל לפחות 8 תווים"})
			return
		}

		user, err := store.GetUserByID(c.Request.Context(), userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בטעינת המשתמש"})
			return
		}

		ok, err := auth.VerifyPassword(user.PasswordHash, req.CurrentPassword)
		if err != nil || !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "הסיסמה הנוכחית שגויה"})
			return
		}

		hash, err := auth.HashPassword(req.NewPassword)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בהצפנת הסיסמה"})
			return
		}

		if err := store.UpdateUserPassword(c.Request.Context(), userID, hash); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "שגיאה בשמירת הסיסמה"})
			return
		}

		c.Status(http.StatusNoContent)
	}
}

func logoutHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		// JWT is stateless; client discards token
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}
