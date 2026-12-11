package api

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
)

// statusHistoryDefaultLimit and statusHistorySoftCap: mem-reduction-plan.md
// Step 9 Phase 1 (discovery, non-breaking). Today the handler honors any
// positive limit unbounded, so introducing a hard cap here would itself be a
// behavior change — worse, a *silent* clamp would make an external client
// requesting 5000 and paging by 5000 skip rows with no way to notice. This
// phase only adds warn-level visibility so real over-cap consumers surface
// during a soak; Phase 2 (a follow-up, gated on that soak showing zero
// over-cap consumers or their migration, with operator sign-off) turns the
// cap into a loud HTTP 400.
const (
	statusHistoryDefaultLimit = 500
	statusHistorySoftCap      = 1000
)

// parseStatusHistoryLimit resolves the "limit" query param per Phase 1's
// discovery rules: missing → default; malformed/non-integer/overflow/
// zero/negative → default, with a warning naming the raw value; any
// positive value → honored unchanged (including above the soft cap), with a
// warning when it exceeds statusHistorySoftCap so real over-cap consumers
// surface during the soak. warning is "" when nothing worth logging occurred
// (missing param, or a valid value at or under the soft cap). Pure and
// side-effect-free so it is unit-testable without an HTTP request or DB.
func parseStatusHistoryLimit(raw string) (limit int, warning string) {
	if raw == "" {
		return statusHistoryDefaultLimit, ""
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return statusHistoryDefaultLimit, fmt.Sprintf("malformed/non-positive limit=%q; falling back to default %d", raw, statusHistoryDefaultLimit)
	}
	if n > statusHistorySoftCap {
		return n, fmt.Sprintf("limit=%d exceeds the %d soft cap (honored unchanged this phase — see mem-reduction-plan.md Step 9)", n, statusHistorySoftCap)
	}
	return n, ""
}

func statusHistoryHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		from := parseTime(c.Query("from"))
		to := parseTime(c.Query("to"))

		limit, warning := parseStatusHistoryLimit(c.Query("limit"))
		if warning != "" {
			log.Printf("status_history: user=%d: %s", userID, warning)
		}
		offset := 0
		if s := c.Query("offset"); s != "" {
			if n, err := strconv.Atoi(s); err == nil && n >= 0 {
				offset = n
			}
		}

		params := db.StatusHistoryParams{
			UserID:             userID,
			IsAdmin:            isAdmin,
			From:               from,
			To:                 to,
			Search:             strings.TrimSpace(c.Query("search")),
			CriticalOnly:       c.Query("critical_only") == "true",
			StatusOnly:         c.Query("status_only") == "true",
			ExcludeMuted:       c.Query("exclude_muted") == "true",
			Transitions:        c.QueryArray("transitions"),
			QualityTransitions: c.QueryArray("quality_transitions"),
			Dashboards:         c.QueryArray("dashboards"),
			Panels:             c.QueryArray("panels"),
			Limit:              limit,
			Offset:             offset,
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		result, err := store.ListStatusHistory(dbCtx, params)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load status history"})
			return
		}

		c.JSON(http.StatusOK, result)
	}
}

// downDevicesHandler backs the drill-down device list behind a "went down"
// or "went unstable" counter on /status-history: the distinct devices that
// transitioned to the given status in the given fixed period, each with its
// current status for color-coding. Uses the same filters as /status-history
// and /alerts/summary so the row count here always matches the summary
// counter that linked here.
func downDevicesHandler(store *db.Store, timezone string) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		period := strings.TrimSpace(c.Query("period"))
		if period != "today" && period != "7days" && period != "sunday" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid or missing period"})
			return
		}
		toStatus := strings.ToUpper(strings.TrimSpace(c.Query("status")))
		if toStatus == "" {
			toStatus = "DOWN"
		}
		if toStatus != "DOWN" && toStatus != "FLICKERING" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid status"})
			return
		}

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

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		rows, err := store.ListDownDevicesForPeriod(dbCtx, filters, period, toStatus, timezone)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load device list"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"rows": rows})
	}
}

// correlatedOutagesHandler backs the "תקלה משותפת" drill-down button on
// /status-history: every correlated-outage cluster (targets that transitioned
// from UP to DOWN/FLICKERING and share a traceroute hop within
// db.CorrelationWindow of each other) within the given date range, using the
// same filters as /status-history so it always matches what the page shows.
func correlatedOutagesHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		from := parseTime(c.Query("from"))
		to := parseTime(c.Query("to"))

		filters := db.StatusChangeFilters{
			UserID:             userID,
			IsAdmin:            isAdmin,
			Search:             strings.TrimSpace(c.Query("search")),
			CriticalOnly:       c.Query("critical_only") == "true",
			ExcludeMuted:       c.Query("exclude_muted") == "true",
			Transitions:        c.QueryArray("transitions"),
			QualityTransitions: c.QueryArray("quality_transitions"),
			Dashboards:         c.QueryArray("dashboards"),
			Panels:             c.QueryArray("panels"),
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		events, err := store.ListCorrelatedOutages(dbCtx, filters, from, to)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load correlated outages"})
			return
		}
		if events == nil {
			events = []db.CorrelatedOutageEvent{}
		}
		c.JSON(http.StatusOK, gin.H{"events": events})
	}
}

func parseTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return &t
		}
	}
	return nil
}
