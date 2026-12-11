// Package verify implements the installer's readiness/health assertions
// (docs/offline-installer-plan.md Part E step 7 / Part F). The critical rule
// throughout the plan: a running backend process proves nothing by itself —
// degraded-mode support (see backend's Store.MonitorHealth) means the
// backend answers HTTP requests happily even with a dead/misconfigured
// Postgres. Every readiness/verify check here must therefore assert FULL
// mode explicitly (`/healthz` 200 AND `/api/status/summary` degraded:false),
// never just "did we get any HTTP response."
package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type HealthzResult struct {
	StatusCode int
	OK         bool
	DatabaseOK bool
}

// Healthz calls GET /healthz. A non-200 or ok:false is not a Go error — it's
// exactly the degraded-mode signal callers need to distinguish from a
// genuinely unreachable backend (which returns a network error instead).
func Healthz(baseURL string, timeout time.Duration) (HealthzResult, error) {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(baseURL + "/healthz")
	if err != nil {
		return HealthzResult{}, fmt.Errorf("GET /healthz: %w", err)
	}
	defer resp.Body.Close()

	var payload struct {
		OK       bool `json:"ok"`
		Database struct {
			OK bool `json:"ok"`
		} `json:"database"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return HealthzResult{}, fmt.Errorf("decode /healthz response: %w", err)
	}
	return HealthzResult{
		StatusCode: resp.StatusCode,
		OK:         payload.OK,
		DatabaseOK: payload.Database.OK,
	}, nil
}

// Login calls POST /api/auth/login and returns the JWT on success.
func Login(baseURL, username, password string, timeout time.Duration) (string, error) {
	body, err := json.Marshal(struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}{username, password})
	if err != nil {
		return "", err
	}

	client := &http.Client{Timeout: timeout}
	resp, err := client.Post(baseURL+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("POST /api/auth/login: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errPayload struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&errPayload)
		return "", fmt.Errorf("login failed (HTTP %d): %s", resp.StatusCode, errPayload.Error)
	}

	var payload struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", fmt.Errorf("decode login response: %w", err)
	}
	if payload.Token == "" {
		return "", fmt.Errorf("login response had no token")
	}
	return payload.Token, nil
}

// StatusSummary calls the authenticated GET /api/status/summary and reports
// the backend's own degraded flag — the definitive full-vs-degraded signal
// (mirrors requireDB's gate; see backend/internal/api/status_summary.go).
func StatusSummary(baseURL, token string, timeout time.Duration) (degraded bool, err error) {
	req, err := http.NewRequest(http.MethodGet, baseURL+"/api/status/summary", nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return false, fmt.Errorf("GET /api/status/summary: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("GET /api/status/summary: HTTP %d", resp.StatusCode)
	}

	var payload struct {
		Degraded bool `json:"degraded"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return false, fmt.Errorf("decode /api/status/summary response: %w", err)
	}
	return payload.Degraded, nil
}

// FullMode is the composite assertion Part E step 7 and Part F's status
// output both need: /healthz must be 200, and /api/status/summary (which
// requires logging in first) must report degraded:false. detail explains
// which half failed, so callers can print "backend up, degraded, Postgres
// problem" rather than a bare boolean.
func FullMode(baseURL, adminUsername, adminPassword string, timeout time.Duration) (ok bool, detail string, err error) {
	hz, err := Healthz(baseURL, timeout)
	if err != nil {
		return false, "", fmt.Errorf("backend unreachable: %w", err)
	}
	if hz.StatusCode != http.StatusOK || !hz.OK {
		reason := "unknown"
		if !hz.DatabaseOK {
			reason = "database unreachable"
		}
		return false, fmt.Sprintf("backend is up but degraded (/healthz HTTP %d): %s", hz.StatusCode, reason), nil
	}

	token, err := Login(baseURL, adminUsername, adminPassword, timeout)
	if err != nil {
		return false, "", fmt.Errorf("healthz OK but login failed: %w", err)
	}

	degraded, err := StatusSummary(baseURL, token, timeout)
	if err != nil {
		return false, "", err
	}
	if degraded {
		return false, "backend is up and /healthz is 200, but /api/status/summary still reports degraded:true", nil
	}
	return true, "full mode: healthz 200, degraded:false", nil
}
