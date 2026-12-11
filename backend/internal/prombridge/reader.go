package prombridge

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang/snappy"
)

const bridgeQueryTimeout = 30 * time.Second

// BridgeTokenMiddleware returns a Gin middleware that validates the static
// bearer token Prometheus sends when calling the remote-read bridge.
// When token is empty, all requests are allowed (dev/isolated-network mode).
func BridgeTokenMiddleware(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if token == "" {
			c.Next()
			return
		}
		auth := c.GetHeader("Authorization")
		const prefix = "Bearer "
		if len(auth) <= len(prefix) || auth[:len(prefix)] != prefix || auth[len(prefix):] != token {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid bridge token"})
			return
		}
		c.Next()
	}
}

// RemoteReadHandler returns a Gin handler for POST /api/internal/remote-read.
// This endpoint is called by Prometheus to read pingo_* metrics from
// PostgreSQL. Access must be restricted to admin-only or internal-only callers
// by the route registration (no additional auth is performed here).
func RemoteReadHandler(store Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodPost {
			c.Status(http.StatusMethodNotAllowed)
			return
		}

		compressed, err := io.ReadAll(io.LimitReader(c.Request.Body, 32<<20))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "read body: " + err.Error()})
			return
		}

		raw, err := snappy.Decode(nil, compressed)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "snappy decode: " + err.Error()})
			return
		}

		req, err := DecodeReadRequest(raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "protobuf decode: " + err.Error()})
			return
		}

		ctx, cancel := context.WithTimeout(c.Request.Context(), bridgeQueryTimeout)
		defer cancel()

		resp, err := executeReadRequest(ctx, store, req)
		if err != nil {
			log.Printf("prombridge: remote-read error: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "query failed"})
			return
		}

		encoded := EncodeReadResponse(resp)
		compressed2 := snappy.Encode(nil, encoded)

		c.Header("Content-Type", "application/x-protobuf")
		c.Header("Content-Encoding", "snappy")
		c.Header("X-Prometheus-Remote-Read-Version", "0.1.0")
		c.Status(http.StatusOK)
		_, _ = c.Writer.Write(compressed2)
	}
}

// executeReadRequest processes one ReadRequest and returns a ReadResponse.
func executeReadRequest(ctx context.Context, store Store, req *PBReadRequest) (*PBReadResponse, error) {
	resp := &PBReadResponse{Results: make([]PBQueryResult, len(req.Queries))}

	for qi, query := range req.Queries {
		qr, err := executeQuery(ctx, store, &query)
		if err != nil {
			return nil, fmt.Errorf("query %d: %w", qi, err)
		}
		resp.Results[qi] = *qr
	}
	return resp, nil
}

func executeQuery(ctx context.Context, store Store, q *PBQuery) (*PBQueryResult, error) {
	start := time.UnixMilli(q.StartMs).UTC()
	end := time.UnixMilli(q.EndMs).UTC()

	metricName := ""
	var targetIDs []int64
	var ipMatcher *PBMatcher

	for _, m := range q.Matchers {
		if m.Name == "__name__" && m.Type == MatcherEQ {
			metricName = m.Value
		}
		if m.Name == "target_id" {
			ids, err := resolveTargetIDsFromMatcher(m)
			if err != nil {
				return &PBQueryResult{}, nil
			}
			targetIDs = ids
		}
		if m.Name == "ip" {
			matcher := m
			ipMatcher = &matcher
		}
	}

	def, ok := Allowlist[metricName]
	if !ok {
		return &PBQueryResult{}, nil
	}

	if ipMatcher != nil {
		// Admin queries pass through the HTTP proxy without an injected
		// target_id matcher. The remote-read endpoint is internal-only, so use
		// the complete target set as the starting scope and narrow it by IP.
		if len(targetIDs) == 0 {
			var err error
			targetIDs, err = store.GetVisibleTargetIDs(ctx, 0, true)
			if err != nil {
				return nil, fmt.Errorf("resolve targets for IP matcher: %w", err)
			}
		}
		var err error
		targetIDs, err = filterTargetIDsByIPMatcher(ctx, store, targetIDs, *ipMatcher)
		if err != nil {
			return nil, err
		}
		if len(targetIDs) == 0 {
			return &PBQueryResult{}, nil
		}
	}
	if len(targetIDs) == 0 {
		// Admin queries pass through the proxy without a target_id selector.
		// This endpoint is internal-only (called by Prometheus), so it is safe
		// to fall back to the full visible target set rather than return empty.
		var err error
		targetIDs, err = store.GetVisibleTargetIDs(ctx, 0, true)
		if err != nil {
			return nil, fmt.Errorf("resolve all targets for unscoped remote-read: %w", err)
		}
		if len(targetIDs) == 0 {
			return &PBQueryResult{}, nil
		}
	}

	res := ChooseResolution(def, q.StepMs)
	return fetchTimeSeries(ctx, store, def, res, targetIDs, metricName, start, end)
}

// filterTargetIDsByIPMatcher applies an IP label matcher to the already
// authorization-scoped target IDs. The remote-read bridge resolves IPs after
// reading PostgreSQL, so it must enforce this matcher before fetching samples.
func filterTargetIDsByIPMatcher(
	ctx context.Context,
	store Store,
	targetIDs []int64,
	matcher PBMatcher,
) ([]int64, error) {
	ipMap, err := store.GetTargetIPs(ctx, targetIDs)
	if err != nil {
		return nil, fmt.Errorf("resolve target IP matcher: %w", err)
	}

	var re *regexp.Regexp
	if matcher.Type == MatcherRE || matcher.Type == MatcherNRE {
		re, err = regexp.Compile("^(?:" + matcher.Value + ")$")
		if err != nil {
			return nil, fmt.Errorf("invalid IP matcher regex: %w", err)
		}
	}

	filtered := make([]int64, 0, len(targetIDs))
	for _, targetID := range targetIDs {
		ip := ipMap[targetID]
		matches := false
		switch matcher.Type {
		case MatcherEQ:
			matches = ip == matcher.Value
		case MatcherNEQ:
			matches = ip != matcher.Value
		case MatcherRE:
			matches = re.MatchString(ip)
		case MatcherNRE:
			matches = !re.MatchString(ip)
		}
		if matches {
			filtered = append(filtered, targetID)
		}
	}
	return filtered, nil
}

// resolveTargetIDsFromMatcher extracts int64 target IDs from a label matcher.
// EQ "5" → [5]; RE "1|2|3" → [1, 2, 3]; others → empty (conservative).
func resolveTargetIDsFromMatcher(m PBMatcher) ([]int64, error) {
	switch m.Type {
	case MatcherEQ:
		id, err := strconv.ParseInt(m.Value, 10, 64)
		if err != nil {
			return nil, err
		}
		return []int64{id}, nil
	case MatcherRE:
		// Pattern is "1|2|3" (injected by the proxy)
		parts := strings.Split(m.Value, "|")
		ids := make([]int64, 0, len(parts))
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			id, err := strconv.ParseInt(p, 10, 64)
			if err != nil {
				continue
			}
			ids = append(ids, id)
		}
		return ids, nil
	default:
		return nil, nil
	}
}

func fetchTimeSeries(
	ctx context.Context,
	store Store,
	def MetricDef,
	res MetricResolution,
	targetIDs []int64,
	metricName string,
	start, end time.Time,
) (*PBQueryResult, error) {

	var col string
	var samples []BridgeSample
	var err error

	switch res {
	case ResolutionRaw:
		col = def.RawCol
		if col == "" {
			col = def.HourlyCol
			res = ResolutionHourly
		}
	case ResolutionHourly:
		col = def.HourlyCol
	case ResolutionDaily:
		col = def.DailyCol
	}

	if col == "" {
		return &PBQueryResult{}, nil
	}

	switch res {
	case ResolutionRaw:
		samples, err = store.FetchBridgeRawSamples(ctx, targetIDs, col, start, end)
	case ResolutionHourly:
		samples, err = store.FetchBridgeHourlySamples(ctx, targetIDs, col, start, end)
	default: // daily
		// FetchBridgeDailySamples uses date-level SQL comparisons and adds a 1-day
		// lookback internally, so passing the raw start/end is correct here.
		samples, err = store.FetchBridgeDailySamples(ctx, targetIDs, col, start, end)
	}
	if err != nil {
		return nil, fmt.Errorf("fetchTimeSeries %s: %w", metricName, err)
	}

	// Group samples by target_id
	byTarget := map[int64][]BridgeSample{}
	for _, s := range samples {
		byTarget[s.TargetID] = append(byTarget[s.TargetID], s)
	}

	// Look up IPs so dashboards can filter by ip label.
	ipMap, err := store.GetTargetIPs(ctx, targetIDs)
	if err != nil {
		log.Printf("prombridge: GetTargetIPs: %v", err)
		ipMap = map[int64]string{}
	}

	var tsList []PBTimeSeries
	for targetID, ss := range byTarget {
		labels := []PBLabel{
			{Name: "__name__", Value: metricName},
			{Name: "target_id", Value: strconv.FormatInt(targetID, 10)},
		}
		if ip := ipMap[targetID]; ip != "" {
			labels = append(labels, PBLabel{Name: "ip", Value: ip})
		}
		ts := PBTimeSeries{Labels: labels}
		for _, s := range ss {
			val := deriveValue(def, metricName, s.Value)
			sampleTime := s.Timestamp
			// Daily rows have a DATE-derived midnight timestamp. Prometheus's
			// staleness window (5 min default) would mark them stale for any
			// afternoon query. Stamp daily samples at the end of their day
			// (23:59:59), capped at end-1ms, so they're always within range.
			if res == ResolutionDaily {
				dayEnd := s.Timestamp.Add(24*time.Hour - time.Second)
				if dayEnd.After(end) {
					dayEnd = end.Add(-time.Millisecond)
				}
				sampleTime = dayEnd
			}
			ts.Samples = append(ts.Samples, PBSample{
				Value:     val,
				Timestamp: sampleTime.UnixMilli(),
			})
		}
		tsList = append(tsList, ts)
	}

	return &PBQueryResult{TimeSeries: tsList}, nil
}

// deriveValue applies metric-specific transformations to the raw DB value.
func deriveValue(_ MetricDef, metricName string, raw float64) float64 {
	switch metricName {
	case "pingo_target_availability_pct":
		// availability_pct is stored as up_seconds; we return it as-is and let
		// Grafana compute the pct via panel transformations, or callers use:
		//   pingo_target_up_seconds / (pingo_target_observed_seconds) * 100
		// For direct availability_pct, we return up_seconds here; operators
		// should use the dedicated up_seconds + observed_seconds metrics.
		return raw
	default:
		return raw
	}
}
