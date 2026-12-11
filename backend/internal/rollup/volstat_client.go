package rollup

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// volstatFreshnessWindow is how old a volstat reading may be before it is
// treated as stale and refused (mem-reduction-plan.md Step 1) — the
// deployment can be broken in a way that still answers HTTP 200 with frozen
// numbers, so staleness is checked independently of the HTTP call succeeding.
const volstatFreshnessWindow = 5 * time.Minute

// volstatTimeout bounds the live k8s free-space check so a hung volstat
// deployment blocks compaction (fail-safe direction) rather than the nightly
// job itself.
const volstatTimeout = 2 * time.Second

// volstatResponse is the JSON body served by the volstat Deployment
// (cmd/pinger volstat subcommand) — a statfs of the read-only-mounted PVC.
type volstatResponse struct {
	TotalBytes int64     `json:"total_bytes"`
	FreeBytes  int64     `json:"free_bytes"`
	Timestamp  time.Time `json:"timestamp"`
}

var volstatHTTPClient = &http.Client{Timeout: volstatTimeout}

// fetchVolstatFreeBytes calls the k8s volstat endpoint and returns its
// reported free bytes, refusing (returning an error) on any HTTP failure,
// non-200 status, malformed body, or a timestamp older than
// volstatFreshnessWindow. This is the k8s live outer bound for the
// partition-compaction disk-space gate — never treated as optional when
// db.volume_stat_url is configured.
func fetchVolstatFreeBytes(ctx context.Context, url string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, volstatTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, fmt.Errorf("rollup: build volstat request: %w", err)
	}
	resp, err := volstatHTTPClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("rollup: volstat request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("rollup: volstat returned status %d", resp.StatusCode)
	}

	var body volstatResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, fmt.Errorf("rollup: decode volstat response: %w", err)
	}

	age := time.Since(body.Timestamp)
	if age > volstatFreshnessWindow {
		return 0, fmt.Errorf("rollup: volstat reading is stale (age %s > %s)", age.Round(time.Second), volstatFreshnessWindow)
	}
	if age < -volstatFreshnessWindow {
		return 0, fmt.Errorf("rollup: volstat reading timestamp is implausibly in the future (%s)", body.Timestamp)
	}

	return body.FreeBytes, nil
}
