package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/auth"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

const (
	analyticsPointBudget  = 500
	analyticsMaxRangeDays = 400
	analyticsTimeout      = 30 * time.Second
	// analyticsAggregationVersion matches the engine version used for rollups.
	analyticsAggregationVersion = 1
)

// analyticsStore is the subset of db.Store needed by the analytics handlers.
// It is a superset of visibilityStore so values satisfying analyticsStore also
// satisfy the applyDeviceAccess contract.
type analyticsStore interface {
	// permission
	GetUserDashboardAccessLevel(ctx context.Context, dashboardID, userID int64) (string, []int64, error)
	HasVisibleDeviceForTarget(ctx context.Context, targetID, userID int64, isAdmin bool) (bool, error)
	// device
	GetDevice(ctx context.Context, id int64) (*domain.Device, error)
	// analytics data
	FetchPingHistorySamples(ctx context.Context, targetID int64, from, to time.Time) (*analytics.Sample, []analytics.Sample, error)
	FetchDeviceAnnotations(ctx context.Context, deviceID, panelID, dashboardID int64, from, to time.Time) ([]domain.AnalyticsAnnotation, error)
}

// analyticsTimeseriesHandler serves GET /api/analytics/timeseries.
//
// Query parameters:
//
//	device_id  int64  (required)
//	from       RFC3339 time (required)
//	to         RFC3339 time (required)
//	timezone   IANA timezone name (optional, default "UTC")
//	comparison bool (optional, default false) — include previous-period aggregate
//	baseline   bool (optional, default false) — include 30-day rolling baseline
func analyticsTimeseriesHandler(store analyticsStore, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		deviceID, err := strconv.ParseInt(c.Query("device_id"), 10, 64)
		if err != nil || deviceID <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid device_id", "code": "INVALID_PARAM"})
			return
		}

		from, to, loc, tzName, ok := parseAnalyticsRange(c)
		if !ok {
			return
		}

		wantComparison, _ := strconv.ParseBool(c.DefaultQuery("comparison", "false"))
		wantBaseline, _ := strconv.ParseBool(c.DefaultQuery("baseline", "false"))

		ctx, cancel := context.WithTimeout(c.Request.Context(), analyticsTimeout)
		defer cancel()

		dev, ok2 := loadAndCheckDevice(c, ctx, store, deviceID)
		if !ok2 {
			return
		}

		caps := capsFromCfg(cfg)
		duration := to.Sub(from)
		res := domain.Resolution(analytics.SelectResolution(duration.Seconds(), analyticsPointBudget))

		pre, samples, err := store.FetchPingHistorySamples(ctx, dev.TargetID, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch analytics data"})
			return
		}

		points := buildAnalyticsPoints(samples, pre, caps, from, to, loc, res)
		rawIncidents := analytics.ExtractIncidents(samples, pre, caps, from, to)
		incidents := toAPIIncidents(rawIncidents)

		annotations, _ := store.FetchDeviceAnnotations(ctx, dev.ID, dev.PanelID, dev.DashboardID, from, to)
		if annotations == nil {
			annotations = []domain.AnalyticsAnnotation{}
		}

		resp := domain.TimeseriesResponse{
			Meta: domain.TimeseriesMeta{
				DeviceID:           dev.ID,
				TargetID:           dev.TargetID,
				DeviceIP:           dev.IP,
				From:               from,
				To:                 to,
				Timezone:           tzName,
				Resolution:         res,
				AggregationVersion: analyticsAggregationVersion,
				PointCount:         len(points),
			},
			Points:      points,
			Incidents:   incidents,
			Annotations: annotations,
		}

		if wantComparison || wantBaseline {
			currentAgg := analytics.AnalyzeWithPreSample(samples, pre, caps, from, to)
			if wantComparison {
				resp.Comparison = computePrevPeriod(ctx, store, dev.TargetID, from, to, caps, currentAgg)
			}
			if wantBaseline {
				resp.Baseline = computeBaseline(ctx, store, dev.TargetID, from, caps, currentAgg)
			}
		}

		c.JSON(http.StatusOK, resp)
	}
}

// analyticsDeviceSummaryHandler serves GET /api/analytics/device/:id/summary.
//
// Path parameter: :id is the device ID.
// Query parameters: from, to, timezone, comparison, baseline (same as timeseries).
func analyticsDeviceSummaryHandler(store analyticsStore, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		deviceID, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || deviceID <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id", "code": "INVALID_PARAM"})
			return
		}

		from, to, _, tzName, ok := parseAnalyticsRange(c)
		if !ok {
			return
		}

		wantComparison, _ := strconv.ParseBool(c.DefaultQuery("comparison", "false"))
		wantBaseline, _ := strconv.ParseBool(c.DefaultQuery("baseline", "false"))

		ctx, cancel := context.WithTimeout(c.Request.Context(), analyticsTimeout)
		defer cancel()

		dev, ok2 := loadAndCheckDevice(c, ctx, store, deviceID)
		if !ok2 {
			return
		}

		caps := capsFromCfg(cfg)

		pre, samples, err := store.FetchPingHistorySamples(ctx, dev.TargetID, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch analytics data"})
			return
		}

		agg := analytics.AnalyzeWithPreSample(samples, pre, caps, from, to)
		rawIncidents := analytics.ExtractIncidents(samples, pre, caps, from, to)
		stats := analytics.SummarizeIncidents(rawIncidents)
		score := analytics.ScoreInstability(agg, stats, analytics.DefaultWeights())

		resp := domain.DeviceSummaryResponse{
			DeviceID:  dev.ID,
			TargetID:  dev.TargetID,
			From:      from,
			To:        to,
			Timezone:  tzName,
			Aggregate: toAPIPeriodAggregate(agg),
			Incidents: toAPIIncidentSummary(stats),
			Instability: domain.InstabilityResult{
				Total:           score.Total,
				TransitionScore: score.TransitionScore,
				DownScore:       score.DownScore,
				FlickerScore:    score.FlickerScore,
				DegradedScore:   score.DegradedScore,
				LowCovScore:     score.LowCovScore,
			},
		}

		if wantComparison {
			resp.Comparison = computePrevPeriod(ctx, store, dev.TargetID, from, to, caps, agg)
		}
		if wantBaseline {
			resp.Baseline = computeBaseline(ctx, store, dev.TargetID, from, caps, agg)
		}

		c.JSON(http.StatusOK, resp)
	}
}

// networkRecoveryTrendHandler serves GET /api/analytics/recovery-trend.
//
// Query parameters:
//
//	days int (optional, default 14, max 60) — number of trailing days to include
//
// Returns one point per day, giving the network-wide average time incidents
// (DOWN or FLICKERING) that closed that day took to recover back to UP,
// aggregated across every target the caller can see.
func networkRecoveryTrendHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := 14
		if v, err := strconv.Atoi(c.Query("days")); err == nil && v > 0 {
			days = v
		}
		if days > 60 {
			days = 60
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		targetIDs, err := store.GetVisibleTargetIDs(c.Request.Context(), userID, isAdmin)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load visible targets"})
			return
		}
		targetIDs, err = filterExcludeMuted(c.Request.Context(), store, userID, targetIDs, c.Query("exclude_muted") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load muted targets"})
			return
		}
		targetIDs, err = filterCriticalOnly(c.Request.Context(), store, userID, targetIDs, c.Query("critical_only") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load critical targets"})
			return
		}

		to := time.Now().UTC().Truncate(24 * time.Hour)
		from := to.AddDate(0, 0, -(days - 1))

		points, err := store.FetchDailyRecoveryTrend(c.Request.Context(), targetIDs, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load recovery trend"})
			return
		}

		byDay := make(map[string]db.DailyRecoveryPoint, len(points))
		for _, p := range points {
			byDay[p.Day.Format("2006-01-02")] = p
		}

		out := make([]gin.H, 0, days)
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			key := d.Format("2006-01-02")
			p := byDay[key]
			out = append(out, gin.H{
				"day":                  key,
				"incident_count":       p.ClosedIncidentCount,
				"avg_recovery_minutes": p.AvgRecoverySeconds / 60,
			})
		}

		c.JSON(http.StatusOK, gin.H{"days": out})
	}
}

// dailyStatusCountsHandler serves GET /api/analytics/daily-status-counts.
//
// Query parameters:
//
//	days int (optional, default 7, max 90) — trailing days to include
//
// Returns one point per day, giving the network-wide count of genuine
// incident starts (a device that was UP and transitioned to DOWN or
// FLICKERING) split by status, plus how many distinct devices (unique IPs)
// recovered to UP that day — aggregated across every target the caller can
// see.
func dailyStatusCountsHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := 7
		if v, err := strconv.Atoi(c.Query("days")); err == nil && v > 0 {
			days = v
		}
		if days > 90 {
			days = 90
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		targetIDs, err := store.GetVisibleTargetIDs(c.Request.Context(), userID, isAdmin)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load visible targets"})
			return
		}
		targetIDs, err = filterExcludeMuted(c.Request.Context(), store, userID, targetIDs, c.Query("exclude_muted") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load muted targets"})
			return
		}
		targetIDs, err = filterCriticalOnly(c.Request.Context(), store, userID, targetIDs, c.Query("critical_only") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load critical targets"})
			return
		}

		to := time.Now().UTC().Truncate(24 * time.Hour)
		from := to.AddDate(0, 0, -(days - 1))

		points, err := store.FetchDailyStatusCounts(c.Request.Context(), targetIDs, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load daily status counts"})
			return
		}

		byDay := make(map[string]db.DailyStatusCounts, len(points))
		for _, p := range points {
			byDay[p.Day.Format("2006-01-02")] = p
		}

		out := make([]gin.H, 0, days)
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			key := d.Format("2006-01-02")
			p := byDay[key]
			out = append(out, gin.H{
				"day":              key,
				"down_count":       p.DownCount,
				"flickering_count": p.FlickeringCount,
				"recovered_count":  p.RecoveredCount,
			})
		}

		c.JSON(http.StatusOK, gin.H{"days": out})
	}
}

// outageHeatmapHandler serves GET /api/analytics/outage-heatmap.
//
// Query parameters:
//
//	days int (optional, default 30, max 90) — trailing days to include
//
// Buckets incident-start counts (a device that was UP and transitioned to
// DOWN or FLICKERING) by local weekday and hour-of-day, summed across every
// target the caller can see, to surface when real תקלות happen most during
// the week.
func outageHeatmapHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := 30
		if v, err := strconv.Atoi(c.Query("days")); err == nil && v > 0 {
			days = v
		}
		if days > 90 {
			days = 90
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		targetIDs, err := store.GetVisibleTargetIDs(c.Request.Context(), userID, isAdmin)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load visible targets"})
			return
		}
		targetIDs, err = filterExcludeMuted(c.Request.Context(), store, userID, targetIDs, c.Query("exclude_muted") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load muted targets"})
			return
		}
		targetIDs, err = filterCriticalOnly(c.Request.Context(), store, userID, targetIDs, c.Query("critical_only") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load critical targets"})
			return
		}

		to := time.Now().UTC().Truncate(24 * time.Hour)
		from := to.AddDate(0, 0, -(days - 1))

		cells, err := store.FetchOutageHeatmap(c.Request.Context(), targetIDs, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load outage heatmap"})
			return
		}

		grid := make([][]int, 7)
		for i := range grid {
			grid[i] = make([]int, 24)
		}
		for _, cell := range cells {
			if cell.Weekday >= 0 && cell.Weekday < 7 && cell.HourOfDay >= 0 && cell.HourOfDay < 24 {
				grid[cell.Weekday][cell.HourOfDay] = cell.StartCount
			}
		}

		c.JSON(http.StatusOK, gin.H{"incidents_by_weekday_hour": grid})
	}
}

// shiftTypeComparisonHandler serves GET /api/analytics/shift-type-comparison.
//
// Query parameters:
//
//	days int (optional, default 30, max 90) — trailing days to include
//
// Returns one point per date in range with that date's day-shift incident
// count and the night-shift (starting that evening) incident count — not a
// single 30-day total — between day-shift hours (09:00-20:59) and
// night-shift hours (21:00-08:59), the same boundaries currentShiftWindow()
// uses on the frontend, over every target the caller can see.
func shiftTypeComparisonHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := 30
		if v, err := strconv.Atoi(c.Query("days")); err == nil && v > 0 {
			days = v
		}
		if days > 90 {
			days = 90
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		targetIDs, err := store.GetVisibleTargetIDs(c.Request.Context(), userID, isAdmin)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load visible targets"})
			return
		}
		targetIDs, err = filterExcludeMuted(c.Request.Context(), store, userID, targetIDs, c.Query("exclude_muted") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load muted targets"})
			return
		}
		targetIDs, err = filterCriticalOnly(c.Request.Context(), store, userID, targetIDs, c.Query("critical_only") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load critical targets"})
			return
		}

		to := time.Now().UTC().Truncate(24 * time.Hour)
		from := to.AddDate(0, 0, -(days - 1))

		points, err := store.FetchDailyShiftTypeComparison(c.Request.Context(), targetIDs, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load shift type comparison"})
			return
		}

		type dayNight struct{ day, night int }
		byDate := make(map[string]*dayNight, len(points))
		for _, p := range points {
			key := p.ShiftDate.Format("2006-01-02")
			e, ok := byDate[key]
			if !ok {
				e = &dayNight{}
				byDate[key] = e
			}
			if p.IsDay {
				e.day = p.Count
			} else {
				e.night = p.Count
			}
		}

		out := make([]gin.H, 0, days)
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			key := d.Format("2006-01-02")
			e := byDate[key]
			dayCount, nightCount := 0, 0
			if e != nil {
				dayCount, nightCount = e.day, e.night
			}
			out = append(out, gin.H{
				"date":        key,
				"day_count":   dayCount,
				"night_count": nightCount,
			})
		}

		c.JSON(http.StatusOK, gin.H{"days": out})
	}
}

// durationDistributionHandler serves GET /api/analytics/duration-distribution.
//
// Query parameters:
//
//	days int (optional, default 30, max 90) — trailing days to include
//
// Returns how many closed incidents (DOWN or FLICKERING) fell into each
// duration bucket, summed across every target the caller can see.
func durationDistributionHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := 30
		if v, err := strconv.Atoi(c.Query("days")); err == nil && v > 0 {
			days = v
		}
		if days > 90 {
			days = 90
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		targetIDs, err := store.GetVisibleTargetIDs(c.Request.Context(), userID, isAdmin)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load visible targets"})
			return
		}
		targetIDs, err = filterExcludeMuted(c.Request.Context(), store, userID, targetIDs, c.Query("exclude_muted") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load muted targets"})
			return
		}
		targetIDs, err = filterCriticalOnly(c.Request.Context(), store, userID, targetIDs, c.Query("critical_only") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load critical targets"})
			return
		}

		to := time.Now().UTC().Truncate(24 * time.Hour)
		from := to.AddDate(0, 0, -(days - 1))

		dist, err := store.FetchDurationDistribution(c.Request.Context(), targetIDs, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load duration distribution"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"buckets": []gin.H{
				{"label": "under_1m", "count": dist.Under1m},
				{"label": "1_5m", "count": dist.From1To5m},
				{"label": "5_15m", "count": dist.From5To15m},
				{"label": "15_60m", "count": dist.From15To60m},
				{"label": "60_120m", "count": dist.From60To120m},
				{"label": "120_180m", "count": dist.From120To180m},
				{"label": "over_180m", "count": dist.Over180m},
			},
		})
	}
}

// slowestRecoveryHandler serves GET /api/analytics/slowest-recovery.
//
// Query parameters:
//
//	days          int (optional, default 30, max 90) — trailing days to include
//	limit         int (optional, default 10, max 50) — max devices returned
//	min_incidents int (optional, default 1) — exclude targets with fewer
//	              closed incidents in range
//
// Ranks every target the caller can see by its single longest closed
// incident (the longest a device was DOWN/FLICKERING before coming back UP)
// in range, descending — not an average. Identified by unique IP address
// (targets.ip is unique), not device name — the same target can be
// referenced by differently-named device entries across panels/dashboards.
// Also returns overall_avg_recovery_minutes: the mean recovery time across
// every qualifying target (same min_incidents filter), not just the
// returned top-N, as a reference point for the leaderboard.
func slowestRecoveryHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := 30
		if v, err := strconv.Atoi(c.Query("days")); err == nil && v > 0 {
			days = v
		}
		if days > 90 {
			days = 90
		}
		limit := 10
		if v, err := strconv.Atoi(c.Query("limit")); err == nil && v > 0 {
			limit = v
		}
		if limit > 50 {
			limit = 50
		}
		minIncidents := 1
		if v, err := strconv.Atoi(c.Query("min_incidents")); err == nil && v > 0 {
			minIncidents = v
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		targetIDs, err := store.GetVisibleTargetIDs(c.Request.Context(), userID, isAdmin)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load visible targets"})
			return
		}
		targetIDs, err = filterExcludeMuted(c.Request.Context(), store, userID, targetIDs, c.Query("exclude_muted") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load muted targets"})
			return
		}
		targetIDs, err = filterCriticalOnly(c.Request.Context(), store, userID, targetIDs, c.Query("critical_only") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load critical targets"})
			return
		}

		to := time.Now().UTC().Truncate(24 * time.Hour)
		from := to.AddDate(0, 0, -(days - 1))

		devices, err := store.FetchSlowestRecoveryDevices(c.Request.Context(), targetIDs, from, to, minIncidents, limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load slowest recovery devices"})
			return
		}

		overallAvgSeconds, err := store.FetchSlowestRecoveryOverallAvgSeconds(c.Request.Context(), targetIDs, from, to, minIncidents)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load overall recovery average"})
			return
		}

		out := make([]gin.H, 0, len(devices))
		for _, d := range devices {
			out = append(out, gin.H{
				"target_id":                d.TargetID,
				"ip":                       d.IP,
				"closed_incident_count":    d.ClosedIncidentCount,
				"longest_recovery_minutes": d.LongestRecoverySeconds / 60,
			})
		}

		c.JSON(http.StatusOK, gin.H{
			"devices":                      out,
			"overall_avg_recovery_minutes": overallAvgSeconds / 60,
		})
	}
}

// incidentsByDashboardHandler serves GET /api/analytics/incidents-by-dashboard.
//
// Query parameters:
//
//	days int (optional, default 30, max 90) — trailing days to include
//
// Breaks down incident-start count (a device that was UP and transitioned to
// DOWN or FLICKERING, counted once on the day that happened — regardless of
// whether it has since recovered) by dashboard, over every target the caller
// can see. A target shared across multiple dashboards contributes to each.
// Devices that are continuously/permanently down don't get re-counted once
// per day they stay down, and outages already underway when the range
// starts (or with no prior sample confirming the device was ever UP) don't
// count as a fresh event.
func incidentsByDashboardHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := 30
		if v, err := strconv.Atoi(c.Query("days")); err == nil && v > 0 {
			days = v
		}
		if days > 90 {
			days = 90
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		targetIDs, err := store.GetVisibleTargetIDs(c.Request.Context(), userID, isAdmin)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load visible targets"})
			return
		}
		targetIDs, err = filterExcludeMuted(c.Request.Context(), store, userID, targetIDs, c.Query("exclude_muted") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load muted targets"})
			return
		}
		targetIDs, err = filterCriticalOnly(c.Request.Context(), store, userID, targetIDs, c.Query("critical_only") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load critical targets"})
			return
		}

		to := time.Now().UTC().Truncate(24 * time.Hour)
		from := to.AddDate(0, 0, -(days - 1))

		dashboards, err := store.FetchIncidentsByDashboard(c.Request.Context(), targetIDs, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load incidents by dashboard"})
			return
		}

		out := make([]gin.H, 0, len(dashboards))
		for _, d := range dashboards {
			out = append(out, gin.H{
				"dashboard_id":   d.DashboardID,
				"name":           d.DashboardName,
				"incident_count": d.IncidentCount,
			})
		}

		c.JSON(http.StatusOK, gin.H{"dashboards": out})
	}
}

// stabilityByCriticalityHandler serves GET /api/analytics/stability-by-criticality.
//
// Query parameters:
//
//	days int (optional, default 30, max 90) — trailing days to include
//
// Compares average incident-start count per device between critical
// (at least one linked device is flagged is_critical) and regular targets,
// over every target the caller can see. Per-device average is used rather
// than a raw total since the two groups are usually very different sizes.
// Deliberately ignores a critical_only query param (unlike the other
// analytics endpoints) — narrowing to critical-only first would eliminate
// the "regular" comparison group this endpoint exists to show.
func stabilityByCriticalityHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := 30
		if v, err := strconv.Atoi(c.Query("days")); err == nil && v > 0 {
			days = v
		}
		if days > 90 {
			days = 90
		}

		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		targetIDs, err := store.GetVisibleTargetIDs(c.Request.Context(), userID, isAdmin)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load visible targets"})
			return
		}
		targetIDs, err = filterExcludeMuted(c.Request.Context(), store, userID, targetIDs, c.Query("exclude_muted") == "true")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load muted targets"})
			return
		}

		to := time.Now().UTC().Truncate(24 * time.Hour)
		from := to.AddDate(0, 0, -(days - 1))

		groups, err := store.FetchStabilityByCriticality(c.Request.Context(), targetIDs, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load stability by criticality"})
			return
		}

		critical := gin.H{"device_count": 0, "total_incidents": 0, "avg_incidents_per_device": 0.0}
		regular := gin.H{"device_count": 0, "total_incidents": 0, "avg_incidents_per_device": 0.0}
		for _, g := range groups {
			entry := gin.H{
				"device_count":             g.DeviceCount,
				"total_incidents":          g.TotalIncidents,
				"avg_incidents_per_device": g.AvgIncidentsPerDevice,
			}
			if g.IsCritical {
				critical = entry
			} else {
				regular = entry
			}
		}

		c.JSON(http.StatusOK, gin.H{"critical": critical, "regular": regular})
	}
}

// filterExcludeMuted narrows targetIDs to exclude any target with at least
// one muted device owned by userID, when excludeMuted is true. Mirrors the
// exclude_muted convention used by network-summary/alerts/status-history
// (see internal/db/network_summary.go), just applied as an ID-list filter
// rather than a SQL join — target_daily_rollup has no per-device rows to
// join a mute flag against, only a target_id.
func filterExcludeMuted(ctx context.Context, store *db.Store, userID int64, targetIDs []int64, excludeMuted bool) ([]int64, error) {
	if !excludeMuted || len(targetIDs) == 0 {
		return targetIDs, nil
	}
	mutedIDs, err := store.GetMutedTargetIDs(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(mutedIDs) == 0 {
		return targetIDs, nil
	}
	muted := make(map[int64]bool, len(mutedIDs))
	for _, id := range mutedIDs {
		muted[id] = true
	}
	out := make([]int64, 0, len(targetIDs))
	for _, id := range targetIDs {
		if !muted[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

// filterCriticalOnly narrows targetIDs to only those with at least one
// device flagged is_critical, owned by userID, when criticalOnly is true.
// Mirrors filterExcludeMuted (same shape, opposite direction: an include
// filter rather than an exclude filter), using the same target_ids
// convention as GET /api/targets/critical-ids. Deliberately NOT applied by
// stabilityByCriticalityHandler — that endpoint's entire purpose is
// comparing critical vs regular targets in one query, so narrowing to
// critical-only first would eliminate the "regular" comparison group.
func filterCriticalOnly(ctx context.Context, store *db.Store, userID int64, targetIDs []int64, criticalOnly bool) ([]int64, error) {
	if !criticalOnly || len(targetIDs) == 0 {
		return targetIDs, nil
	}
	criticalIDs, err := store.GetCriticalTargetIDs(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(criticalIDs) == 0 {
		return nil, nil
	}
	critical := make(map[int64]bool, len(criticalIDs))
	for _, id := range criticalIDs {
		critical[id] = true
	}
	out := make([]int64, 0, len(targetIDs))
	for _, id := range targetIDs {
		if critical[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Request parsing
// ---------------------------------------------------------------------------

// parseAnalyticsRange parses and validates from, to, timezone query params.
// Returns (from, to, loc, tzName, ok); ok=false means a response was written.
func parseAnalyticsRange(c *gin.Context) (from, to time.Time, loc *time.Location, tzName string, ok bool) {
	fromStr := c.Query("from")
	toStr := c.Query("to")
	tzName = c.DefaultQuery("timezone", "UTC")

	if fromStr == "" || toStr == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "from and to are required", "code": "INVALID_RANGE"})
		return
	}

	var err error
	loc, err = time.LoadLocation(tzName)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid timezone", "code": "INVALID_TIMEZONE"})
		return
	}

	from, err = time.Parse(time.RFC3339, fromStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid from: use RFC3339", "code": "INVALID_RANGE"})
		return
	}

	to, err = time.Parse(time.RFC3339, toStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid to: use RFC3339", "code": "INVALID_RANGE"})
		return
	}

	if !to.After(from) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "to must be after from", "code": "INVALID_RANGE"})
		return
	}

	maxRange := time.Duration(analyticsMaxRangeDays) * 24 * time.Hour
	if to.Sub(from) > maxRange {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "range exceeds maximum of 400 days",
			"code":  "RANGE_TOO_LARGE",
		})
		return
	}

	ok = true
	return
}

// ---------------------------------------------------------------------------
// Permission helpers
// ---------------------------------------------------------------------------

// loadAndCheckDevice fetches a device by ID and verifies caller access.
// On failure it writes the response to c and returns (nil, false).
func loadAndCheckDevice(c *gin.Context, ctx context.Context, store analyticsStore, deviceID int64) (*domain.Device, bool) {
	dev, err := store.GetDevice(ctx, deviceID)
	if err != nil {
		if err == pgx.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "device not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to get device"})
		}
		return nil, false
	}
	if !applyDeviceAccess(c, ctx, store, dev) {
		return nil, false
	}
	return dev, true
}

// ---------------------------------------------------------------------------
// Config helpers
// ---------------------------------------------------------------------------

func capsFromCfg(cfg *config.Config) analytics.SchedulerCaps {
	if cfg == nil {
		return analytics.CapsFromConfig(0, 0, 0)
	}
	return analytics.CapsFromConfig(
		cfg.Ping.IntervalUpSeconds,
		cfg.Ping.IntervalFlickeringSeconds,
		cfg.Ping.IntervalDownMaxSeconds,
	)
}

// ---------------------------------------------------------------------------
// Timeseries construction
// ---------------------------------------------------------------------------

func buildAnalyticsPoints(
	samples []analytics.Sample,
	preSample *analytics.Sample,
	caps analytics.SchedulerCaps,
	from, to time.Time,
	loc *time.Location,
	res domain.Resolution,
) []domain.AnalyticsPoint {
	switch res {
	case domain.ResolutionRaw:
		return buildRawPoints(samples)
	case domain.ResolutionHourly:
		aggs := analytics.AnalyzeByHourWithPreSample(samples, preSample, caps, from, to, loc)
		return buildBucketPoints(aggs)
	default: // daily
		aggs := analytics.AnalyzeByDayWithPreSample(samples, preSample, caps, from, to, loc)
		return buildBucketPoints(aggs)
	}
}

func buildRawPoints(samples []analytics.Sample) []domain.AnalyticsPoint {
	points := make([]domain.AnalyticsPoint, 0, len(samples))
	for _, s := range samples {
		q := s.Quality
		if q == "" {
			q = "GOOD"
		}
		pt := domain.AnalyticsPoint{
			Timestamp:     s.At,
			Status:        s.Status,
			Quality:       q,
			LossPct:       s.LossPct,
			JitterMs:      s.JitterMs,
			CoverageRatio: 1.0,
		}
		if s.LatencyMs != nil && *s.LatencyMs > 0 {
			v := float64(*s.LatencyMs)
			pt.RttAvgMs = &v
			pt.RttP50Ms = s.LatencyMs
		}
		if s.Thresholds != nil {
			bc := 0
			if (s.LossPct != nil && *s.LossPct >= s.Thresholds.LossPct) ||
				(s.JitterMs != nil && *s.JitterMs >= s.Thresholds.JitterMs) {
				bc = 1
			}
			pt.BreachCount = &bc
		}
		points = append(points, pt)
	}
	return points
}

func buildBucketPoints(aggs []analytics.Aggregate) []domain.AnalyticsPoint {
	points := make([]domain.AnalyticsPoint, 0, len(aggs))
	for _, agg := range aggs {
		cr := agg.CoverageRatio()
		pt := domain.AnalyticsPoint{
			Timestamp:     agg.PeriodStart,
			Status:        analytics.DominantStatus(agg),
			Quality:       analytics.DominantQuality(agg),
			RttAvgMs:      agg.AvgLatencyMs,
			RttP50Ms:      agg.P50LatencyMs,
			RttP95Ms:      agg.P95LatencyMs,
			RttMaxMs:      agg.MaxLatencyMs,
			LossPct:       agg.AvgLossPct,
			JitterMs:      agg.AvgJitterMs,
			CoverageRatio: cr,
			NoData:        cr == 0,
			BreachCount:   agg.BreachCount,
			BreachSeconds: agg.BreachDuration,
		}
		points = append(points, pt)
	}
	return points
}

// ---------------------------------------------------------------------------
// Type conversion helpers
// ---------------------------------------------------------------------------

func toAPIIncidents(raw []analytics.RawIncident) []domain.AnalyticsIncident {
	result := make([]domain.AnalyticsIncident, 0, len(raw))
	for _, r := range raw {
		result = append(result, domain.AnalyticsIncident{
			StartedAt:       r.StartedAt,
			EndedAt:         r.EndedAt,
			Status:          r.Status,
			DurationSeconds: r.DurationSeconds,
			SampleCount:     r.SampleCount,
			IsOpen:          r.IsOpen(),
		})
	}
	return result
}

func toAPIPeriodAggregate(agg analytics.Aggregate) domain.PeriodAggregate {
	return domain.PeriodAggregate{
		UpSeconds:       agg.UpSeconds,
		DownSeconds:     agg.DownSeconds,
		FlickerSeconds:  agg.FlickerSeconds,
		UnknownSeconds:  agg.UnknownSeconds,
		ObservedSeconds: agg.ObservedSeconds,
		NoDataSeconds:   agg.NoDataSeconds,
		CoverageRatio:   agg.CoverageRatio(),
		Availability:    agg.Availability(),
		GoodSeconds:     agg.GoodSeconds,
		DegradedSeconds: agg.DegradedSeconds,
		BadSeconds:      agg.BadSeconds,
		SampleCount:     agg.SampleCount,
		AvgRttMs:        agg.AvgLatencyMs,
		P50RttMs:        agg.P50LatencyMs,
		P95RttMs:        agg.P95LatencyMs,
		MaxRttMs:        agg.MaxLatencyMs,
		AvgLossPct:      agg.AvgLossPct,
		MaxLossPct:      agg.MaxLossPct,
		AvgJitterMs:     agg.AvgJitterMs,
		MaxJitterMs:     agg.MaxJitterMs,
		BreachCount:     agg.BreachCount,
		BreachSeconds:   agg.BreachDuration,
	}
}

func toAPIIncidentSummary(stats analytics.IncidentStats) domain.IncidentSummary {
	return domain.IncidentSummary{
		Count:              stats.Count,
		ClosedCount:        stats.ClosedCount,
		LongestSeconds:     stats.LongestSeconds,
		TotalSeconds:       stats.TotalSeconds,
		AvgDurationSeconds: stats.AvgDurationSeconds,
		MTTR:               stats.MTTR,
		IsOpen:             stats.OpenIncident != nil,
	}
}

// ---------------------------------------------------------------------------
// Comparison and baseline computation
// ---------------------------------------------------------------------------

// computePrevPeriod fetches and aggregates the period immediately before [from, to).
// Returns nil when the fetch fails (non-fatal).
func computePrevPeriod(
	ctx context.Context,
	store analyticsStore,
	targetID int64,
	from, to time.Time,
	caps analytics.SchedulerCaps,
	currentAgg analytics.Aggregate,
) *domain.PrevPeriodResult {
	duration := to.Sub(from)
	prevFrom := from.Add(-duration)
	prevTo := from

	pre, samples, err := store.FetchPingHistorySamples(ctx, targetID, prevFrom, prevTo)
	if err != nil {
		return nil
	}

	prevAgg := analytics.AnalyzeWithPreSample(samples, pre, caps, prevFrom, prevTo)
	pa := toAPIPeriodAggregate(prevAgg)
	result := &domain.PrevPeriodResult{
		From:      prevFrom,
		To:        prevTo,
		Aggregate: &pa,
	}

	currentAvail := currentAgg.Availability()
	prevAvail := prevAgg.Availability()
	if currentAvail >= 0 && prevAvail >= 0 {
		delta := (currentAvail - prevAvail) * 100
		result.AvailDeltaPct = &delta
	}
	return result
}

// computeBaseline fetches the 30-day window before from and classifies the
// current period relative to the baseline. Returns nil on fetch failure.
func computeBaseline(
	ctx context.Context,
	store analyticsStore,
	targetID int64,
	from time.Time,
	caps analytics.SchedulerCaps,
	currentAgg analytics.Aggregate,
) *domain.BaselineResult {
	const baselineDays = 30
	baselineFrom := from.Add(-baselineDays * 24 * time.Hour)
	baselineTo := from

	pre, samples, err := store.FetchPingHistorySamples(ctx, targetID, baselineFrom, baselineTo)
	if err != nil {
		return nil
	}

	baselineAgg := analytics.AnalyzeWithPreSample(samples, pre, caps, baselineFrom, baselineTo)

	if baselineAgg.CoverageRatio() < 0.30 || baselineAgg.SampleCount < 10 {
		return &domain.BaselineResult{Status: domain.BaselineStatusInsufficient}
	}

	bAvail := baselineAgg.Availability()
	cAvail := currentAgg.Availability()
	if bAvail < 0 || cAvail < 0 {
		return &domain.BaselineResult{Status: domain.BaselineStatusInsufficient}
	}

	bPct := bAvail * 100
	cPct := cAvail * 100
	delta := cPct - bPct

	var status domain.BaselineStatus
	switch {
	case delta < -5:
		status = domain.BaselineStatusDegraded
	case delta > 5:
		status = domain.BaselineStatusImproved
	default:
		status = domain.BaselineStatusNormal
	}

	return &domain.BaselineResult{
		Status:           status,
		BaselineAvailPct: &bPct,
		CurrentAvailPct:  &cPct,
		AvailDeltaPct:    &delta,
	}
}
