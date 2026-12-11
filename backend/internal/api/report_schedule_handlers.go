package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/domain"
	"pinger/backend/internal/reports"
)

// scheduleStore is the db.Store subset the schedule handlers require.
type scheduleStore interface {
	CreateSchedule(ctx context.Context, req domain.CreateScheduleRequest, ownerID int64, nextRunAt time.Time) (*domain.ReportSchedule, error)
	GetSchedule(ctx context.Context, id string, callerID int64, isAdmin bool) (*domain.ReportSchedule, error)
	ListSchedules(ctx context.Context, callerID int64, isAdmin bool) ([]domain.ReportSchedule, error)
	UpdateSchedule(ctx context.Context, id string, req domain.UpdateScheduleRequest, callerID int64, isAdmin bool) (*domain.ReportSchedule, error)
	DeleteSchedule(ctx context.Context, id string, callerID int64, isAdmin bool) error
}

// -- POST /api/report-schedules -----------------------------------------------

func reportScheduleCreateHandler(store scheduleStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req domain.CreateScheduleRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error_code": reports.ErrCodeInvalidPeriod, "message": "invalid body: " + err.Error()})
			return
		}

		// Callers (the UI included) only choose a recurrence; the report "type"
		// — which just drives labelling/breakdown — follows from that unless
		// explicitly overridden.
		if req.Type == "" {
			req.Type = reports.DefaultTypeForRecur(req.RecurPeriod)
		}

		if err := validateScheduleRequest(req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error_code": reports.ErrCodeInvalidPeriod, "message": err.Error()})
			return
		}

		loc, _ := time.LoadLocation(req.Timezone)
		if loc == nil {
			loc = time.UTC
		}

		nextRunAt, err := reports.NextRunTime(req.RecurPeriod, loc, time.Now())
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error_code": reports.ErrCodeInvalidPeriod, "message": err.Error()})
			return
		}

		userID := auth.GetUserID(c)
		ctx, cancel := dbReadContext(c)
		defer cancel()

		sc, err := store.CreateSchedule(ctx, req, userID, nextRunAt.UTC())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to create schedule"})
			return
		}
		c.JSON(http.StatusCreated, sc)
	}
}

// -- GET /api/report-schedules ------------------------------------------------

func reportScheduleListHandler(store scheduleStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		list, err := store.ListSchedules(ctx, userID, isAdmin)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to list schedules"})
			return
		}
		if list == nil {
			list = []domain.ReportSchedule{}
		}
		c.JSON(http.StatusOK, list)
	}
}

// -- GET /api/report-schedules/:id --------------------------------------------

func reportScheduleDetailHandler(store scheduleStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		sc, err := store.GetSchedule(ctx, id, userID, isAdmin)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error_code": "not_found", "message": "schedule not found"})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to get schedule"})
			}
			return
		}
		c.JSON(http.StatusOK, sc)
	}
}

// -- PATCH /api/report-schedules/:id ------------------------------------------

func reportScheduleUpdateHandler(store scheduleStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var req domain.UpdateScheduleRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error_code": "invalid_request", "message": "invalid body: " + err.Error()})
			return
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		sc, err := store.UpdateSchedule(ctx, id, req, userID, isAdmin)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error_code": "not_found", "message": "schedule not found"})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to update schedule"})
			}
			return
		}
		c.JSON(http.StatusOK, sc)
	}
}

// -- DELETE /api/report-schedules/:id -----------------------------------------

func reportScheduleDeleteHandler(store scheduleStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		if err := store.DeleteSchedule(ctx, id, userID, isAdmin); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error_code": "not_found", "message": "schedule not found"})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to delete schedule"})
			}
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// -- POST /api/report-schedules/:id/pause and /resume -------------------------

func reportSchedulePauseHandler(store scheduleStore, pause bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		ctx, cancel := dbReadContext(c)
		defer cancel()

		req := domain.UpdateScheduleRequest{Paused: &pause}
		sc, err := store.UpdateSchedule(ctx, id, req, userID, isAdmin)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error_code": "not_found", "message": "schedule not found"})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"error_code": "internal_error", "message": "failed to update schedule"})
			}
			return
		}
		c.JSON(http.StatusOK, sc)
	}
}

// -- Validation ---------------------------------------------------------------

func validateScheduleRequest(req domain.CreateScheduleRequest) error {
	if req.Title == "" {
		return fmt.Errorf("title is required")
	}
	if !reports.ValidReportTypes[req.Type] {
		return fmt.Errorf("unknown report type %q", req.Type)
	}
	if !domain.ValidRecurPeriods[req.RecurPeriod] {
		return fmt.Errorf("unknown recur_period %q", req.RecurPeriod)
	}
	if req.Timezone != "" {
		if _, err := time.LoadLocation(req.Timezone); err != nil {
			return fmt.Errorf("invalid timezone %q", req.Timezone)
		}
	}
	return nil
}
