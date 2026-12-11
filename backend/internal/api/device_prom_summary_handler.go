package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
)

// promSummaryResult is the response for GET /api/analytics/device/:id/prom-summary.
// Availability is in percent [0, 100]. Pointer fields are nil when Prometheus
// has no data for the metric over the last 24 hours.
type promSummaryResult struct {
	AvailabilityPct *float64 `json:"availability_pct"`
	AvgRttMs        *float64 `json:"avg_rtt_ms"`
	AvgLossPct      *float64 `json:"avg_loss_pct"`
}

// devicePromSummaryHandler serves GET /api/analytics/device/:id/prom-summary.
//
// Queries Prometheus directly with the same PromQL expressions the Grafana stat
// panels use, so the behaviour-summary sentence and the Grafana panels show
// identical numbers.
func devicePromSummaryHandler(store *db.Store, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
			return
		}

		ctx, cancel := dbReadContext(c)
		defer cancel()

		dev, err := store.GetDevice(ctx, id)
		if err != nil {
			if err == pgx.ErrNoRows {
				c.JSON(http.StatusNotFound, gin.H{"error": "device not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to get device"})
			return
		}

		if !applyDeviceAccess(c, ctx, store, dev) {
			return
		}

		ip := dev.IP
		if ip == "" {
			c.JSON(http.StatusOK, promSummaryResult{})
			return
		}

		promBase := strings.TrimRight(cfg.Prometheus.URL, "/")
		qctx, qcancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer qcancel()

		// Same PromQL as the Grafana stat panels, with a fixed 60 s subquery step
		// (equivalent to Grafana's $__interval for a 24 h range at typical widths).
		avail, _ := queryPromScalar(qctx, promBase, fmt.Sprintf(
			`max(avg_over_time((pingo_target_status{ip=%q} == bool 2)[24h:60s])) * 100`, ip))
		rtt, _ := queryPromScalar(qctx, promBase, fmt.Sprintf(
			`avg(avg_over_time((pingo_target_rtt_avg_ms{ip=%q} > 0)[24h:60s]))`, ip))
		loss, _ := queryPromScalar(qctx, promBase, fmt.Sprintf(
			`avg(avg_over_time(pingo_target_loss_pct{ip=%q}[24h:60s]))`, ip))

		c.JSON(http.StatusOK, promSummaryResult{
			AvailabilityPct: avail,
			AvgRttMs:        rtt,
			AvgLossPct:      loss,
		})
	}
}

// queryPromScalar executes a Prometheus instant query and returns the first
// scalar value. Returns (nil, nil) when the result set is empty.
func queryPromScalar(ctx context.Context, promBase, query string) (*float64, error) {
	u := promBase + "/api/v1/query?" + url.Values{"query": {query}}.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var result struct {
		Status string `json:"status"`
		Data   struct {
			Result []struct {
				Value [2]json.RawMessage `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	if result.Status != "success" || len(result.Data.Result) == 0 {
		return nil, nil
	}

	var s string
	if err := json.Unmarshal(result.Data.Result[0].Value[1], &s); err != nil {
		return nil, err
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil, err
	}
	return &v, nil
}
