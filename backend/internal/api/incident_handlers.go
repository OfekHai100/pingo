package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/domain"
)

// incidentStore is the subset of db.Store used by the incident workflow handlers.
type incidentStore interface {
	GetIncident(ctx context.Context, id, userID int64, isAdmin bool) (*domain.Incident, error)
	UpdateIncident(ctx context.Context, id, userID int64, isAdmin bool, patch domain.IncidentPatch) (*domain.Incident, error)
}

// incidentResponse is the JSON shape returned by GET and PATCH incident endpoints.
type incidentResponse struct {
	ID              int64    `json:"id"`
	TargetID        int64    `json:"target_id"`
	Status          string   `json:"status"`
	StartedAt       string   `json:"started_at"`
	EndedAt         *string  `json:"ended_at"`
	DurationSeconds *float64 `json:"duration_seconds"`
	SampleCount     *int     `json:"sample_count"`
	// Technician workflow fields
	AcknowledgedAt *string `json:"acknowledged_at"`
	AcknowledgedBy *int64  `json:"acknowledged_by"`
	Notes          *string `json:"notes"`
	Resolution     *string `json:"resolution"`
	ConfirmedCause *string `json:"confirmed_cause"`
	// Audit
	UpdatedAt *string `json:"updated_at"`
	UpdatedBy *int64  `json:"updated_by"`
}

func toIncidentResponse(inc *domain.Incident) incidentResponse {
	r := incidentResponse{
		ID:              inc.ID,
		TargetID:        inc.TargetID,
		Status:          inc.Status,
		StartedAt:       inc.StartedAt.UTC().Format("2006-01-02T15:04:05Z"),
		DurationSeconds: inc.DurationSeconds,
		SampleCount:     inc.SampleCount,
		AcknowledgedBy:  inc.AcknowledgedBy,
		Notes:           inc.Notes,
		Resolution:      inc.Resolution,
		ConfirmedCause:  inc.ConfirmedCause,
		UpdatedBy:       inc.UpdatedBy,
	}
	if inc.EndedAt != nil {
		s := inc.EndedAt.UTC().Format("2006-01-02T15:04:05Z")
		r.EndedAt = &s
	}
	if inc.AcknowledgedAt != nil {
		s := inc.AcknowledgedAt.UTC().Format("2006-01-02T15:04:05Z")
		r.AcknowledgedAt = &s
	}
	if inc.UpdatedAt != nil {
		s := inc.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z")
		r.UpdatedAt = &s
	}
	return r
}

// getIncidentHandler handles GET /api/analytics/incidents/:id.
func getIncidentHandler(store incidentStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid incident id"})
			return
		}
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		inc, err := store.GetIncident(c.Request.Context(), id, userID, isAdmin)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error": "incident not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load incident"})
			return
		}
		c.JSON(http.StatusOK, toIncidentResponse(inc))
	}
}

// updateIncidentRequest is the JSON body accepted by PATCH /api/analytics/incidents/:id.
// Only technician-owned fields may be submitted. Computed evidence fields are
// read-only and must not appear here.
type updateIncidentRequest struct {
	Acknowledged   *bool   `json:"acknowledged"`
	Notes          *string `json:"notes"`
	Resolution     *string `json:"resolution"`
	ConfirmedCause *string `json:"confirmed_cause"`
}

// patchIncidentHandler handles PATCH /api/analytics/incidents/:id.
func patchIncidentHandler(store incidentStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid incident id"})
			return
		}

		var req updateIncidentRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		patch := domain.IncidentPatch{
			Acknowledged:   req.Acknowledged,
			Notes:          req.Notes,
			Resolution:     req.Resolution,
			ConfirmedCause: req.ConfirmedCause,
		}

		inc, err := store.UpdateIncident(c.Request.Context(), id, userID, isAdmin, patch)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error": "incident not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update incident"})
			return
		}
		c.JSON(http.StatusOK, toIncidentResponse(inc))
	}
}
