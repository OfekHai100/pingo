package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/ws"
)

type forgotPasswordRequest struct {
	Username string `json:"username" binding:"required"`
	Note     string `json:"note"`
}

func forgotPasswordHandler(store *db.Store, hub *ws.Hub) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req forgotPasswordRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
			return
		}
		req.Username = strings.TrimSpace(req.Username)

		user, err := store.GetUserByUsername(c.Request.Context(), req.Username)
		if err != nil {
			// Return success regardless to avoid username enumeration
			c.JSON(http.StatusOK, gin.H{"ok": true})
			return
		}
		if user.ApprovedAt == nil {
			c.JSON(http.StatusOK, gin.H{"ok": true})
			return
		}

		if _, err = store.CreatePasswordResetRequest(c.Request.Context(), user.ID, user.Username, req.Note); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		hub.BroadcastPasswordResetRequest(user.Username)

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func listPasswordResetRequestsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		requests, err := store.ListPendingPasswordResetRequests(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}
		if requests == nil {
			requests = []domain.PasswordResetRequest{}
		}
		c.JSON(http.StatusOK, requests)
	}
}

type approvePasswordResetRequest struct {
	Password string `json:"password" binding:"required"`
}

func approvePasswordResetHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var id int64
		if _, err := fmt.Sscan(c.Param("id"), &id); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
			return
		}

		var req approvePasswordResetRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "password is required"})
			return
		}

		hash, err := auth.HashPassword(req.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		if err := store.ApprovePasswordResetRequest(c.Request.Context(), id, hash); err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "request not found or already resolved"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func denyPasswordResetHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var id int64
		if _, err := fmt.Sscan(c.Param("id"), &id); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
			return
		}

		if err := store.DenyPasswordResetRequest(c.Request.Context(), id); err != nil {
			switch {
			case errors.Is(err, domain.ErrNotFound):
				c.JSON(http.StatusNotFound, gin.H{"error": "request not found"})
			case errors.Is(err, domain.ErrAlreadyResolved):
				c.JSON(http.StatusConflict, gin.H{"error": "request already resolved"})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
			}
			return
		}

		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}
