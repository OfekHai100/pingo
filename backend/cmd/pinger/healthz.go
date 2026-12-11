package main

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/sched"
	"pinger/backend/internal/ws"
)

type dbPinger interface {
	Ping(context.Context) error
}

type schedulerHealthReporter interface {
	Health(time.Time) sched.HealthStatus
}

type hubHealthReporter interface {
	Health() ws.HealthStatus
}

func healthzHandler(rootCtx context.Context, store dbPinger, scheduler schedulerHealthReporter, hub hubHealthReporter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if rootCtx != nil && rootCtx.Err() != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"ok":     false,
				"reason": "shutting down",
			})
			return
		}

		pingCtx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()

		dbErr := store.Ping(pingCtx)
		schedulerStatus := scheduler.Health(time.Now())
		hubStatus := hub.Health()

		databasePayload := gin.H{
			"ok": dbErr == nil,
		}
		if dbErr != nil {
			databasePayload["error"] = dbErr.Error()
		}

		schedulerPayload := gin.H{
			"ok":               schedulerStatus.Healthy,
			"running":          schedulerStatus.Running,
			"started_at":       schedulerStatus.StartedAt,
			"last_progress_at": schedulerStatus.LastProgressAt,
			"stale_after":      schedulerStatus.StaleAfter.String(),
		}
		if schedulerStatus.Reason != "" {
			schedulerPayload["reason"] = schedulerStatus.Reason
		}

		hubPayload := gin.H{
			"ok":      hubStatus.Healthy,
			"running": hubStatus.Running,
			"clients": hubStatus.ClientCount,
		}
		if hubStatus.Reason != "" {
			hubPayload["reason"] = hubStatus.Reason
		}

		ok := dbErr == nil && schedulerStatus.Healthy && hubStatus.Healthy
		statusCode := http.StatusOK
		if !ok {
			statusCode = http.StatusServiceUnavailable
		}

		c.JSON(statusCode, gin.H{
			"ok":        ok,
			"database":  databasePayload,
			"scheduler": schedulerPayload,
			"websocket": hubPayload,
		})
	}
}
