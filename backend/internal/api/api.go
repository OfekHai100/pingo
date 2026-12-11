package api

import (
	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/prombridge"
	"pinger/backend/internal/reports"
	"pinger/backend/internal/ws"
)

func Register(r *gin.Engine, store *db.Store, hub *ws.Hub, cfg *config.Config) {
	Register2(r, store, hub, cfg, nil, nil, nil, nil)
}

// Register2 is the full registration function; storage may be nil when the
// report worker is not configured (artifact download returns 501 in that case).
func Register2(
	r *gin.Engine,
	store *db.Store,
	hub *ws.Hub,
	cfg *config.Config,
	storage *reports.Storage,
	scheduler adaptiveStatusProvider,
	retention retentionStatusProvider,
	hostNetwork hostNetworkStatusProvider,
) {
	jwtSecret := []byte(cfg.Server.JWTSecret)

	// Public routes — auth needs the DB (credential/registration lookups),
	// so these 503 like everything else in degraded mode.
	r.POST("/api/auth/login", requireDB(store), loginHandler(store, jwtSecret))
	r.POST("/api/auth/register", requireDB(store), registerHandler(store, jwtSecret))
	r.POST("/api/auth/forgot-password", requireDB(store), forgotPasswordHandler(store, hub))

	// WebSocket (authenticated via query param). Stays reachable in degraded
	// mode: JWTs are self-contained (HMAC, no DB lookup — see
	// auth.JWTMiddleware), and the hub itself degrades per-message when the
	// store has no live connection (see ws.Hub.BroadcastStateChange).
	r.GET("/ws", ws.ServeWS(hub, jwtSecret))

	// Core routes: JWT-authenticated but DB-free, so they stay up in
	// degraded mode as the minimal read-only surface.
	core := r.Group("/api")
	core.Use(auth.JWTMiddleware(jwtSecret))
	{
		// Runtime config (effective policy values the frontend must mirror)
		core.GET("/config", runtimeConfigHandler(cfg))

		// In-memory scheduler status (target counts, effective intervals) —
		// the one device-status signal available while /api/devices and
		// friends are 503ing for lack of a DB connection.
		core.GET("/status/summary", statusSummaryHandler(store, scheduler))
	}

	// Authenticated routes
	authed := r.Group("/api")
	authed.Use(auth.JWTMiddleware(jwtSecret), requireDB(store))
	{
		// Profile
		authed.GET("/auth/me", profileHandler(store))
		authed.POST("/auth/logout", logoutHandler())
		authed.PATCH("/auth/password", changePasswordHandler(store))

		// Users (for share picker)
		authed.GET("/users", listUsersHandler(store))

		// Dashboards
		authed.GET("/dashboards", listDashboardsHandler(store))
		authed.GET("/dashboards/:id", getDashboardHandler(store))
		authed.GET("/dashboards/:id/snapshot", getDashboardSnapshotHandler(store))
		authed.POST("/dashboards", createDashboardHandler(store))
		authed.PATCH("/dashboards/:id", updateDashboardHandler(store))
		authed.PATCH("/dashboards/:id/note", updateDashboardNoteHandler(store))
		authed.PATCH("/dashboards/:id/notifications", updateDashboardNotificationsHandler(store))
		authed.PATCH("/dashboards/:id/panels/order", reorderDashboardPanelsHandler(store))
		authed.DELETE("/dashboards/:id", deleteDashboardHandler(store))

		// Dashboard shares
		authed.GET("/dashboards/:id/shares", listEntitySharesHandler(store, "dashboard"))
		authed.POST("/dashboards/:id/shares", createEntityShareHandler(store, "dashboard"))
		authed.DELETE("/dashboards/:id/shares/:shareId", deleteEntityShareHandler(store))

		// Panel shares
		authed.GET("/panels/:id/shares", listEntitySharesHandler(store, "panel"))
		authed.POST("/panels/:id/shares", createEntityShareHandler(store, "panel"))
		authed.DELETE("/panels/:id/shares/:shareId", deleteEntityShareHandler(store))

		// Shared-with-me / my shares
		authed.GET("/shared-with-me", getSharedWithMeHandler(store))
		authed.GET("/my-shares", getMySharesHandler(store))

		// Panels
		authed.GET("/panels", listPanelsHandler(store))
		authed.DELETE("/panels/bulk", bulkDeletePanelsHandler(store))
		authed.PATCH("/panels/bulk-move", bulkMovePanelsHandler(store))
		authed.GET("/panels/:id", getPanelHandler(store))
		authed.POST("/panels", createPanelHandler(store))
		authed.POST("/panels/:id/copy", copyPanelHandler(store))
		authed.PATCH("/panels/:id", updatePanelHandler(store))
		authed.PATCH("/panels/:id/note", updatePanelNoteHandler(store))
		authed.PATCH("/panels/:id/notifications", updatePanelNotificationsHandler(store))
		authed.PATCH("/panels/:id/critical", updatePanelCriticalHandler(store))
		authed.DELETE("/panels/:id", deletePanelHandler(store))

		// Devices
		authed.GET("/devices", listDevicesHandler(store))
		authed.PATCH("/devices/order", reorderPanelDevicesHandler(store))
		authed.DELETE("/devices/bulk", bulkDeleteDevicesHandler(store))
		authed.PATCH("/devices/bulk-move", bulkMoveDevicesHandler(store))
		authed.PATCH("/devices/bulk-type", bulkUpdateDeviceTypeHandler(store))
		authed.GET("/devices/:id", getDeviceHandler(store))
		authed.GET("/devices/:id/details", getDeviceDetailsHandler(store))
		authed.POST("/devices", createDeviceHandler(store))
		authed.PATCH("/devices/:id", updateDeviceHandler(store))
		authed.PATCH("/devices/:id/note", updateDeviceNoteHandler(store))
		authed.PATCH("/devices/:id/notifications", updateDeviceNotificationsHandler(store))
		authed.DELETE("/devices/:id", deleteDeviceHandler(store))

		// Topologies
		authed.GET("/topologies", listTopologiesHandler(store))
		authed.GET("/topologies/:id", getTopologyHandler(store))
		authed.POST("/topologies", createTopologyHandler(store))
		authed.PATCH("/topologies/:id", updateTopologyHandler(store))
		authed.PATCH("/topologies/:id/note", updateTopologyNoteHandler(store))
		authed.PATCH("/topologies/:id/save", updateTopologySavedHandler(store))
		authed.DELETE("/topologies/:id", deleteTopologyHandler(store))
		authed.POST("/topologies/from-outage", createTopologyFromOutageHandler(store))
		authed.POST("/topologies/:id/auto-wire", autoWireTopologyHandler(store))

		authed.POST("/topology-nodes", createTopologyNodeHandler(store))
		authed.PATCH("/topology-nodes/:id", updateTopologyNodeHandler(store))
		authed.PATCH("/topology-nodes/:id/position", updateTopologyNodePositionHandler(store))
		authed.DELETE("/topology-nodes/:id", deleteTopologyNodeHandler(store))

		authed.POST("/topology-edges", createTopologyEdgeHandler(store))
		authed.PATCH("/topology-edges/:id", updateTopologyEdgeHandler(store))
		authed.DELETE("/topology-edges/:id", deleteTopologyEdgeHandler(store))

		authed.POST("/topology-blocks", createTopologyBlockHandler(store))
		authed.PATCH("/topology-blocks/:id", updateTopologyBlockHandler(store))
		authed.PATCH("/topology-blocks/:id/geometry", updateTopologyBlockGeometryHandler(store))
		authed.DELETE("/topology-blocks/:id", deleteTopologyBlockHandler(store))

		// Targets / Snapshots
		authed.GET("/targets/critical-ids", getCriticalTargetIDsHandler(store))
		authed.GET("/targets/muted-ids", getMutedTargetIDsHandler(store))
		authed.GET("/targets/:id/snapshot", getTargetSnapshotHandler(store))
		authed.GET("/targets/:id/route", getTargetRouteHandler(store))

		// Alerts
		authed.GET("/alerts", listAlertsHandler(store))
		authed.GET("/alerts/summary", statusChangeSummaryHandler(store, cfg.Rollup.Timezone))
		authed.POST("/logs", createLogHandler(store))
		authed.GET("/logs/history", listCRUDHistoryHandler(store))

		// Status history (paginated, server-side filtered)
		authed.GET("/status-history", statusHistoryHandler(store))
		authed.GET("/status-history/down-devices", downDevicesHandler(store, cfg.Rollup.Timezone))
		authed.GET("/status-history/correlated-outages", correlatedOutagesHandler(store))

		// Host network status (host's own gateway/domain connectivity vs. a
		// genuine all-devices-down outage — see internal/hostnet)
		authed.GET("/host-network/status", hostNetworkStatusHandler(hostNetwork))
		authed.GET("/host-network/history", hostNetworkHistoryHandler(store))

		// Network summary (grouped status changes for a time window)
		authed.GET("/network-summary", networkSummaryHandler(store))
		authed.GET("/network-summary/export", networkSummaryExportHandler(store))
		authed.GET("/network-summary/notes", listSummaryNotesHandler(store))
		authed.GET("/network-summary/note", getSummaryNoteHandler(store))
		authed.PUT("/network-summary/note", upsertSummaryNoteHandler(store))
		authed.GET("/network-summary/saved", listSavedSummariesHandler(store))
		authed.PUT("/network-summary/saved", saveSummaryHandler(store))
		authed.DELETE("/network-summary/saved", unsaveSummaryHandler(store))

		// Panel view preferences (per-user, never WebSocket-broadcast)
		authed.GET("/preferences/dashboards/:id", getPanelPreferencesHandler(store))
		authed.PUT("/preferences/dashboards/:id", setPanelPreferencesHandler(store))

		// Analytics (permission-aware timeseries and device summary)
		authed.GET("/analytics/timeseries", analyticsTimeseriesHandler(store, cfg))
		authed.GET("/analytics/device/:id/summary", analyticsDeviceSummaryHandler(store, cfg))
		authed.GET("/analytics/device/:id/prom-summary", devicePromSummaryHandler(store, cfg))
		authed.GET("/analytics/recovery-trend", networkRecoveryTrendHandler(store))
		authed.GET("/analytics/daily-status-counts", dailyStatusCountsHandler(store))
		authed.GET("/analytics/outage-heatmap", outageHeatmapHandler(store))
		authed.GET("/analytics/shift-type-comparison", shiftTypeComparisonHandler(store))
		authed.GET("/analytics/duration-distribution", durationDistributionHandler(store))
		authed.GET("/analytics/slowest-recovery", slowestRecoveryHandler(store))
		authed.GET("/analytics/incidents-by-dashboard", incidentsByDashboardHandler(store))
		authed.GET("/analytics/stability-by-criticality", stabilityByCriticalityHandler(store))

		// Incident workflow (read + technician patch; computed evidence is read-only)
		authed.GET("/analytics/incidents/:id", getIncidentHandler(store))
		authed.PATCH("/analytics/incidents/:id", patchIncidentHandler(store))

		// Report jobs — per-user async analysis pipeline.
		// Preview runs analysis immediately without creating a job.
		// All other endpoints operate on persisted jobs the caller owns.
		authed.POST("/report-jobs/preview", reportJobPreviewHandler(store, cfg))
		authed.POST("/report-jobs", reportJobCreateHandler(store, cfg))
		authed.GET("/report-jobs", reportJobListHandler(store))
		authed.GET("/report-jobs/:id", reportJobDetailHandler(store))
		authed.POST("/report-jobs/:id/cancel", reportJobCancelHandler(store))
		authed.POST("/report-jobs/:id/rerun", reportJobRerunHandler(store, cfg))
		authed.DELETE("/report-jobs/:id", reportJobDeleteHandler(store, storage))
		authed.GET("/report-jobs/:id/artifacts", reportJobArtifactsHandler(store))
		authed.GET("/report-jobs/:id/artifacts/:artifactId/download", artifactDownloadHandler(store, storage))
		authed.POST("/report-jobs/download-zip", reportJobsZipDownloadHandler(store, storage))

		// Report schedules — recurring report creation with DST-aware period
		// computation, scope revalidation at fire time, pause/resume, and delivery.
		authed.POST("/report-schedules", reportScheduleCreateHandler(store))
		authed.GET("/report-schedules", reportScheduleListHandler(store))
		authed.GET("/report-schedules/:id", reportScheduleDetailHandler(store))
		authed.PATCH("/report-schedules/:id", reportScheduleUpdateHandler(store))
		authed.DELETE("/report-schedules/:id", reportScheduleDeleteHandler(store))
		authed.POST("/report-schedules/:id/pause", reportSchedulePauseHandler(store, true))
		authed.POST("/report-schedules/:id/resume", reportSchedulePauseHandler(store, false))

		// Grafana secure embed bootstrap — issues a short-lived HttpOnly cookie that
		// authorises the subsequent /grafana/* proxy requests for the requested target.
		authed.GET("/grafana/embed", grafanaEmbedHandler(store, jwtSecret, cfg))
	}

	// Grafana reverse proxy — validates the embed ticket cookie and forwards to
	// the configured Grafana instance with X-Grafana-User injected. No JWT auth:
	// the embed ticket cookie is the credential. Both GET and HEAD (for preflight)
	// are registered; Gin's Any registers all methods.
	if cfg.Prometheus.GrafanaURL != "" {
		r.Any("/grafana/*path", requireDB(store), grafanaProxyHandler(jwtSecret, cfg))
	}

	// Prometheus remote-read bridge (token-protected; called by Prometheus, not users).
	// Uses a static bearer token instead of JWT since Prometheus is a machine caller.
	r.POST("/api/internal/remote-read",
		prombridge.BridgeTokenMiddleware(cfg.Prometheus.RemoteReadToken),
		requireDB(store),
		prombridge.RemoteReadHandler(store),
	)

	// Grafana→Prometheus permission-aware query proxy (no JWT — uses Grafana service key)
	if cfg.Prometheus.GrafanaKey != "" || cfg.Prometheus.Enable {
		proxyCfg := prombridge.ProxyConfig{
			PrometheusURL:     cfg.Prometheus.URL,
			GrafanaServiceKey: cfg.Prometheus.GrafanaKey,
		}
		proxyHandlers := prombridge.ProxyHandlers(store, proxyCfg)
		grafanaGroup := r.Group("/api/grafana/prometheus/api/v1")
		grafanaGroup.Use(requireDB(store))
		{
			grafanaGroup.GET("/query", proxyHandlers["query"])
			grafanaGroup.POST("/query", proxyHandlers["query"])
			grafanaGroup.GET("/query_range", proxyHandlers["query_range"])
			grafanaGroup.POST("/query_range", proxyHandlers["query_range"])
			grafanaGroup.POST("/query_exemplars", proxyHandlers["query_exemplars"])
			grafanaGroup.GET("/series", proxyHandlers["series"])
			grafanaGroup.POST("/series", proxyHandlers["series"])
			grafanaGroup.GET("/labels", proxyHandlers["labels"])
			grafanaGroup.POST("/labels", proxyHandlers["labels"])
			grafanaGroup.GET("/label/:name/values", proxyHandlers["label_values"])
			grafanaGroup.GET("/metadata", proxyHandlers["metadata"])
		}
	}

	// Admin-only routes
	admin := r.Group("/api/admin")
	admin.Use(auth.JWTMiddleware(jwtSecret), auth.AdminOnly(), requireDB(store))
	{
		admin.GET("/registrations", listRegistrationsHandler(store))
		admin.POST("/registrations/:id/approve", approveRegistrationHandler(store))
		admin.POST("/registrations/:id/reject", rejectRegistrationHandler(store))
		admin.GET("/users", listAdminUsersHandler(store))
		admin.POST("/users/:id/promote", promoteUserHandler(store))
		admin.POST("/users/:id/delete", deleteAdminUserHandler(store))
		admin.GET("/password-reset-requests", listPasswordResetRequestsHandler(store))
		admin.POST("/password-reset-requests/:id/approve", approvePasswordResetHandler(store))
		admin.POST("/password-reset-requests/:id/deny", denyPasswordResetHandler(store))
		admin.GET("/registration-history", listRegistrationHistoryHandler(store))
		admin.GET("/password-reset-history", listPasswordResetHistoryHandler(store))
		admin.GET("/probe-config", adminProbeConfigHandler(scheduler, retention))
		admin.GET("/docker-volumes", adminDockerVolumesGetHandler(cfg))
		admin.PATCH("/docker-volumes", adminDockerVolumesPatchHandler(cfg))

		// Alert notifications (chat/email), self-service — see
		// alertSettingsUpdater's doc comment for why this is a type
		// assertion rather than a typed scheduler parameter.
		var alertUpdater alertSettingsUpdater
		if updater, ok := scheduler.(alertSettingsUpdater); ok {
			alertUpdater = updater
		}
		admin.GET("/alert-settings", adminAlertSettingsGetHandler(store))
		admin.PUT("/alert-settings", adminAlertSettingsPutHandler(store, alertUpdater))
		admin.POST("/alert-settings/test-chat", adminAlertSettingsTestChatHandler(store))
		admin.POST("/alert-settings/test-email", adminAlertSettingsTestEmailHandler(store))
	}
}
