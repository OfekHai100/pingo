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

func listAlertsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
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
		alerts, err := store.ListAlertsForUser(c.Request.Context(), userID, fromTime, toTime)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list alerts"})
			return
		}
		if alerts == nil {
			alerts = []domain.LogEntry{}
		}
		c.JSON(http.StatusOK, alerts)
	}
}

func statusChangeSummaryHandler(store *db.Store, timezone string) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		// Same filters as /api/status-history (minus date range, which doesn't
		// apply to these fixed today/7-days/since-Sunday periods) so the
		// counters and the row list below them are always in sync.
		filters := db.StatusChangeFilters{
			UserID:             userID,
			IsAdmin:            isAdmin,
			Search:             strings.TrimSpace(c.Query("search")),
			CriticalOnly:       c.Query("critical_only") == "true",
			StatusOnly:         c.Query("status_only") == "true",
			ExcludeMuted:       c.Query("exclude_muted") == "true",
			Transitions:        c.QueryArray("transitions"),
			QualityTransitions: c.QueryArray("quality_transitions"),
			Dashboards:         c.QueryArray("dashboards"),
			Panels:             c.QueryArray("panels"),
		}
		s, err := store.CountStatusChangesSummaryForUser(c.Request.Context(), filters, timezone)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load status change summary"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"today":                s.Today,
			"today_devices":        s.TodayDevices,
			"last_7_days":          s.Last7Days,
			"last_7_days_devices":  s.Last7DaysDevices,
			"since_sunday":         s.SinceSunday,
			"since_sunday_devices": s.SinceSundayDevices,
			"down_today": gin.H{
				"count": s.DownTodayCount, "count_critical": s.DownTodayCountCritical,
				"now_up": s.DownTodayNowUp, "now_up_critical": s.DownTodayNowUpCritical,
				"now_flickering": s.DownTodayNowFlickering, "now_flickering_critical": s.DownTodayNowFlickeringCritical,
				"now_down": s.DownTodayNowDown, "now_down_critical": s.DownTodayNowDownCritical,
			},
			"down_7_days": gin.H{
				"count": s.Down7DaysCount, "count_critical": s.Down7DaysCountCritical,
				"now_up": s.Down7DaysNowUp, "now_up_critical": s.Down7DaysNowUpCritical,
				"now_flickering": s.Down7DaysNowFlickering, "now_flickering_critical": s.Down7DaysNowFlickeringCritical,
				"now_down": s.Down7DaysNowDown, "now_down_critical": s.Down7DaysNowDownCritical,
			},
			"down_since_sunday": gin.H{
				"count": s.DownWeekCount, "count_critical": s.DownWeekCountCritical,
				"now_up": s.DownWeekNowUp, "now_up_critical": s.DownWeekNowUpCritical,
				"now_flickering": s.DownWeekNowFlickering, "now_flickering_critical": s.DownWeekNowFlickeringCritical,
				"now_down": s.DownWeekNowDown, "now_down_critical": s.DownWeekNowDownCritical,
			},
			"flickering_today": gin.H{
				"count": s.FlickeringTodayCount, "count_critical": s.FlickeringTodayCountCritical,
				"now_up": s.FlickeringTodayNowUp, "now_up_critical": s.FlickeringTodayNowUpCritical,
				"now_flickering": s.FlickeringTodayNowFlickering, "now_flickering_critical": s.FlickeringTodayNowFlickeringCritical,
				"now_down": s.FlickeringTodayNowDown, "now_down_critical": s.FlickeringTodayNowDownCritical,
			},
			"flickering_7_days": gin.H{
				"count": s.Flickering7DaysCount, "count_critical": s.Flickering7DaysCountCritical,
				"now_up": s.Flickering7DaysNowUp, "now_up_critical": s.Flickering7DaysNowUpCritical,
				"now_flickering": s.Flickering7DaysNowFlickering, "now_flickering_critical": s.Flickering7DaysNowFlickeringCritical,
				"now_down": s.Flickering7DaysNowDown, "now_down_critical": s.Flickering7DaysNowDownCritical,
			},
			"flickering_since_sunday": gin.H{
				"count": s.FlickeringWeekCount, "count_critical": s.FlickeringWeekCountCritical,
				"now_up": s.FlickeringWeekNowUp, "now_up_critical": s.FlickeringWeekNowUpCritical,
				"now_flickering": s.FlickeringWeekNowFlickering, "now_flickering_critical": s.FlickeringWeekNowFlickeringCritical,
				"now_down": s.FlickeringWeekNowDown, "now_down_critical": s.FlickeringWeekNowDownCritical,
			},
		})
	}
}

type createLogRequest struct {
	EntityType string `json:"entity_type" binding:"required"`
	EntityID   int64  `json:"entity_id"`
	ActionType string `json:"action_type" binding:"required"`
}

func createLogHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req createLogRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
			return
		}

		userID := auth.GetUserID(c)
		username := auth.GetUsername(c)

		entry := &domain.LogEntry{
			UserID:      &userID,
			EntityType:  req.EntityType,
			EntityID:    &req.EntityID,
			ActionType:  req.ActionType,
			PerformedBy: &username,
		}

		if err := store.InsertLog(c.Request.Context(), entry); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create log"})
			return
		}

		c.JSON(http.StatusCreated, gin.H{"ok": true})
	}
}

