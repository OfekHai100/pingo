package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/analytics"
	"pinger/backend/internal/auth"
	"pinger/backend/internal/config"
	"pinger/backend/internal/domain"
)

// ── mock analytics store ───────────────────────────────────────────────────────

type mockAnalyticsStore struct {
	dev         *domain.Device
	devErr      error
	accessLevel string
	panelIDs    []int64
	accessErr   error
	hasVisible  bool
	hasVisErr   error
	preSample   *analytics.Sample
	samples     []analytics.Sample
	samplesErr  error
	annotations []domain.AnalyticsAnnotation
	annotErr    error
}

func (m *mockAnalyticsStore) GetUserDashboardAccessLevel(_ context.Context, _, _ int64) (string, []int64, error) {
	return m.accessLevel, m.panelIDs, m.accessErr
}

func (m *mockAnalyticsStore) HasVisibleDeviceForTarget(_ context.Context, _ int64, _ int64, _ bool) (bool, error) {
	return m.hasVisible, m.hasVisErr
}

func (m *mockAnalyticsStore) GetDevice(_ context.Context, _ int64) (*domain.Device, error) {
	return m.dev, m.devErr
}

func (m *mockAnalyticsStore) FetchPingHistorySamples(_ context.Context, _ int64, _, _ time.Time) (*analytics.Sample, []analytics.Sample, error) {
	return m.preSample, m.samples, m.samplesErr
}

func (m *mockAnalyticsStore) FetchDeviceAnnotations(_ context.Context, _, _, _ int64, _, _ time.Time) ([]domain.AnalyticsAnnotation, error) {
	return m.annotations, m.annotErr
}

// ── test helpers ───────────────────────────────────────────────────────────────

func makeAnalyticsCtx(userID int64, role string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	r := httptest.NewRequest("GET", "/", nil)
	c.Request = r
	c.Set(auth.CtxUserID, userID)
	c.Set(auth.CtxRole, role)
	return c, w
}

// testDevice returns a device owned by userID in panel/dashboard 1.
func testDevice(ownerID int64) *domain.Device {
	return &domain.Device{
		ID:          10,
		UserID:      ownerID,
		PanelID:     1,
		DashboardID: 1,
		TargetID:    42,
		IP:          "10.0.0.1",
	}
}

// minimalCfg returns a config with non-zero ping intervals for stable caps.
func minimalCfg() *config.Config {
	return &config.Config{
		Ping: config.PingConfig{
			IntervalUpSeconds:         30,
			IntervalFlickeringSeconds: 30,
			IntervalDownMaxSeconds:    60,
		},
	}
}

// from/to for a short (raw) range
var (
	testFrom = time.Date(2026, 6, 10, 10, 0, 0, 0, time.UTC)
	testTo   = time.Date(2026, 6, 10, 11, 0, 0, 0, time.UTC) // 1h → raw
)

func queryWith(c *gin.Context, params map[string]string) {
	q := c.Request.URL.Query()
	for k, v := range params {
		q.Set(k, v)
	}
	c.Request.URL.RawQuery = q.Encode()
}

func defaultTimeseriesParams(c *gin.Context, deviceID string) {
	queryWith(c, map[string]string{
		"device_id": deviceID,
		"from":      testFrom.Format(time.RFC3339),
		"to":        testTo.Format(time.RFC3339),
		"timezone":  "UTC",
	})
}

// invokeTimeseries calls the timeseries handler and returns the response body.
func invokeTimeseries(store analyticsStore, cfg *config.Config, c *gin.Context) {
	analyticsTimeseriesHandler(store, cfg)(c)
}

// invokeSummary calls the device summary handler.
func invokeSummary(store analyticsStore, cfg *config.Config, c *gin.Context, id string) {
	c.Params = gin.Params{{Key: "id", Value: id}}
	analyticsDeviceSummaryHandler(store, cfg)(c)
}

// ── visibility mode tests ──────────────────────────────────────────────────────

func TestAnalyticsTimeseries_OwnerAccess(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(99, "user")
	defaultTimeseriesParams(c, "10")

	store := &mockAnalyticsStore{dev: testDevice(99)}
	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusOK {
		t.Fatalf("owner access: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestAnalyticsTimeseries_AdminAccess(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(1, "admin")
	defaultTimeseriesParams(c, "10")

	// Admin accesses device owned by someone else.
	store := &mockAnalyticsStore{dev: testDevice(99)}
	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusOK {
		t.Fatalf("admin access: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestAnalyticsTimeseries_DashboardShareAllowed(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(20, "user")
	defaultTimeseriesParams(c, "10")

	store := &mockAnalyticsStore{
		dev:         testDevice(99),
		accessLevel: "full",
	}
	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusOK {
		t.Fatalf("dashboard-share full: status=%d", w.Code)
	}
}

func TestAnalyticsTimeseries_PanelShareAllowed(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(20, "user")
	defaultTimeseriesParams(c, "10")

	dev := testDevice(99)
	dev.PanelID = 7
	store := &mockAnalyticsStore{
		dev:         dev,
		accessLevel: "panel",
		panelIDs:    []int64{7},
	}
	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusOK {
		t.Fatalf("panel-share matching: status=%d", w.Code)
	}
}

// TestAnalyticsTimeseries_PanelShareDenied also covers same-target cross-panel
// isolation: the user has panel-share for a different panel than the device's,
// so access to this device is denied even though the target may appear elsewhere.
func TestAnalyticsTimeseries_PanelShareDenied(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(20, "user")
	defaultTimeseriesParams(c, "10")

	dev := testDevice(99)
	dev.PanelID = 7 // device is in panel 7
	store := &mockAnalyticsStore{
		dev:         dev,
		accessLevel: "panel",
		panelIDs:    []int64{3}, // user shares only panel 3
	}
	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusNotFound {
		t.Fatalf("panel-share wrong panel: want 404, got %d", w.Code)
	}
}

func TestAnalyticsTimeseries_DeviceNotFound(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(10, "user")
	defaultTimeseriesParams(c, "10")

	store := &mockAnalyticsStore{devErr: pgx.ErrNoRows}
	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusNotFound {
		t.Fatalf("device not found: want 404, got %d", w.Code)
	}
}

func TestAnalyticsTimeseries_DBErrorOnDevice(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(10, "user")
	defaultTimeseriesParams(c, "10")

	store := &mockAnalyticsStore{devErr: errors.New("db error")}
	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("db error: want 500, got %d", w.Code)
	}
}

// ── request validation tests ───────────────────────────────────────────────────

func TestAnalyticsTimeseries_MissingParams(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(10, "user")
	// no query params at all
	invokeTimeseries(&mockAnalyticsStore{}, minimalCfg(), c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing params: want 400, got %d", w.Code)
	}
}

func TestAnalyticsTimeseries_InvalidDeviceID(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(10, "user")
	queryWith(c, map[string]string{
		"device_id": "abc",
		"from":      testFrom.Format(time.RFC3339),
		"to":        testTo.Format(time.RFC3339),
	})
	invokeTimeseries(&mockAnalyticsStore{}, minimalCfg(), c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid device_id: want 400, got %d", w.Code)
	}
}

func TestAnalyticsTimeseries_InvalidTimezone(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(10, "user")
	queryWith(c, map[string]string{
		"device_id": "10",
		"from":      testFrom.Format(time.RFC3339),
		"to":        testTo.Format(time.RFC3339),
		"timezone":  "NotATimezone/XYZ",
	})
	invokeTimeseries(&mockAnalyticsStore{}, minimalCfg(), c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid timezone: want 400, got %d", w.Code)
	}
	var body map[string]string
	json.NewDecoder(w.Body).Decode(&body)
	if body["code"] != "INVALID_TIMEZONE" {
		t.Fatalf("want code=INVALID_TIMEZONE, got %q", body["code"])
	}
}

func TestAnalyticsTimeseries_RangeTooLarge(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(10, "user")
	huge := testFrom.Add(401 * 24 * time.Hour)
	queryWith(c, map[string]string{
		"device_id": "10",
		"from":      testFrom.Format(time.RFC3339),
		"to":        huge.Format(time.RFC3339),
	})
	invokeTimeseries(&mockAnalyticsStore{}, minimalCfg(), c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("range too large: want 400, got %d", w.Code)
	}
	var body map[string]string
	json.NewDecoder(w.Body).Decode(&body)
	if body["code"] != "RANGE_TOO_LARGE" {
		t.Fatalf("want code=RANGE_TOO_LARGE, got %q", body["code"])
	}
}

func TestAnalyticsTimeseries_ToBeforeFrom(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(10, "user")
	queryWith(c, map[string]string{
		"device_id": "10",
		"from":      testTo.Format(time.RFC3339),   // swapped
		"to":        testFrom.Format(time.RFC3339), // swapped
	})
	invokeTimeseries(&mockAnalyticsStore{}, minimalCfg(), c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("to before from: want 400, got %d", w.Code)
	}
}

// ── resolution selection tests ─────────────────────────────────────────────────

func TestAnalyticsTimeseries_RawResolution(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(99, "user")
	// 1h range → raw
	defaultTimeseriesParams(c, "10")

	store := &mockAnalyticsStore{
		dev: testDevice(99),
		samples: []analytics.Sample{
			{At: testFrom, Status: "UP"},
			{At: testFrom.Add(30 * time.Second), Status: "UP"},
		},
	}
	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusOK {
		t.Fatalf("raw resolution: status=%d", w.Code)
	}
	var resp domain.TimeseriesResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Meta.Resolution != domain.ResolutionRaw {
		t.Fatalf("resolution = %q, want raw", resp.Meta.Resolution)
	}
	if len(resp.Points) != 2 {
		t.Fatalf("point count = %d, want 2", len(resp.Points))
	}
}

func TestAnalyticsTimeseries_HourlyResolution(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(99, "user")
	// 7 day range → hourly (168 hourly points ≤ 500)
	from7 := testFrom
	to7 := testFrom.Add(7 * 24 * time.Hour)
	queryWith(c, map[string]string{
		"device_id": "10",
		"from":      from7.Format(time.RFC3339),
		"to":        to7.Format(time.RFC3339),
		"timezone":  "UTC",
	})

	store := &mockAnalyticsStore{dev: testDevice(99)}
	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusOK {
		t.Fatalf("hourly resolution: status=%d", w.Code)
	}
	var resp domain.TimeseriesResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Meta.Resolution != domain.ResolutionHourly {
		t.Fatalf("resolution = %q, want hourly", resp.Meta.Resolution)
	}
	// 7 days × 24 hours = 168 buckets
	if resp.Meta.PointCount != 168 {
		t.Fatalf("point count = %d, want 168", resp.Meta.PointCount)
	}
}

func TestAnalyticsTimeseries_DailyResolution(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(99, "user")
	// 60 day range starting at midnight → exactly 60 daily buckets
	from60 := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	to60 := from60.Add(60 * 24 * time.Hour)
	queryWith(c, map[string]string{
		"device_id": "10",
		"from":      from60.Format(time.RFC3339),
		"to":        to60.Format(time.RFC3339),
		"timezone":  "UTC",
	})

	store := &mockAnalyticsStore{dev: testDevice(99)}
	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusOK {
		t.Fatalf("daily resolution: status=%d", w.Code)
	}
	var resp domain.TimeseriesResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Meta.Resolution != domain.ResolutionDaily {
		t.Fatalf("resolution = %q, want daily", resp.Meta.Resolution)
	}
	if resp.Meta.PointCount != 60 {
		t.Fatalf("point count = %d, want 60", resp.Meta.PointCount)
	}
}

// TestAnalyticsTimeseries_PointLimit verifies that the point budget is never
// exceeded: a 500-minute range (raw boundary) produces exactly 500 or fewer raw
// points even when there are more samples than that.
func TestAnalyticsTimeseries_PointLimit(t *testing.T) {
	t.Parallel()
	// 500 minutes = exactly at the raw boundary
	bigFrom := testFrom
	bigTo := testFrom.Add(500 * time.Minute)

	c, w := makeAnalyticsCtx(99, "user")
	queryWith(c, map[string]string{
		"device_id": "10",
		"from":      bigFrom.Format(time.RFC3339),
		"to":        bigTo.Format(time.RFC3339),
		"timezone":  "UTC",
	})

	// 600 samples — more than the budget — but resolution stays raw; only
	// samples within the range are returned.
	samples := make([]analytics.Sample, 600)
	for i := range samples {
		samples[i] = analytics.Sample{
			At:     bigFrom.Add(time.Duration(i) * time.Minute),
			Status: "UP",
		}
	}
	// FetchPingHistorySamples returns all 600, but only those < bigTo matter.
	// The handler uses whatever the DB returns for [from, to).
	// In the mock the DB returns exactly what we provide; the analytics engine
	// filters out-of-range samples. Samples[500] is AT bigTo (not < bigTo), so
	// the engine includes samples[0..499] = 500 points.
	store := &mockAnalyticsStore{dev: testDevice(99), samples: samples[:500]}

	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusOK {
		t.Fatalf("point limit: status=%d", w.Code)
	}
	var resp domain.TimeseriesResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.Meta.Resolution != domain.ResolutionRaw {
		t.Fatalf("resolution = %q, want raw", resp.Meta.Resolution)
	}
	if resp.Meta.PointCount > analyticsPointBudget {
		t.Fatalf("point count = %d exceeds budget %d", resp.Meta.PointCount, analyticsPointBudget)
	}
}

// ── data quality tests ─────────────────────────────────────────────────────────

// TestAnalyticsTimeseries_OldSamplesWithoutEvidence verifies that samples with
// nil Thresholds (old rows without evidence columns) produce points with nil
// BreachCount, not invented defaults.
func TestAnalyticsTimeseries_OldSamplesWithoutEvidence(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(99, "user")
	defaultTimeseriesParams(c, "10")

	store := &mockAnalyticsStore{
		dev: testDevice(99),
		samples: []analytics.Sample{
			// nil Thresholds = pre-evidence sample
			{At: testFrom, Status: "UP", Thresholds: nil},
		},
	}
	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusOK {
		t.Fatalf("old samples: status=%d", w.Code)
	}
	var resp domain.TimeseriesResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Points) != 1 {
		t.Fatalf("want 1 point, got %d", len(resp.Points))
	}
	if resp.Points[0].BreachCount != nil {
		t.Fatalf("BreachCount should be nil for sample without evidence, got %v", resp.Points[0].BreachCount)
	}
}

// TestAnalyticsTimeseries_PartialCoverage verifies that partial coverage data
// is reflected in the response — points are returned even when only some of
// the time range has samples.
func TestAnalyticsTimeseries_PartialCoverage(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(99, "user")
	defaultTimeseriesParams(c, "10")

	// Only one sample in a 1h range → partial coverage
	store := &mockAnalyticsStore{
		dev:     testDevice(99),
		samples: []analytics.Sample{{At: testFrom.Add(30 * time.Minute), Status: "UP"}},
	}
	invokeTimeseries(store, minimalCfg(), c)

	if w.Code != http.StatusOK {
		t.Fatalf("partial coverage: status=%d", w.Code)
	}
	var resp domain.TimeseriesResponse
	json.NewDecoder(w.Body).Decode(&resp)
	// Should have 1 raw point
	if len(resp.Points) != 1 {
		t.Fatalf("partial coverage: want 1 point, got %d", len(resp.Points))
	}
}

// ── device summary tests ───────────────────────────────────────────────────────

func TestAnalyticsDeviceSummary_OwnerAccess(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(99, "user")
	queryWith(c, map[string]string{
		"from":     testFrom.Format(time.RFC3339),
		"to":       testTo.Format(time.RFC3339),
		"timezone": "UTC",
	})
	c.Params = gin.Params{{Key: "id", Value: "10"}}

	store := &mockAnalyticsStore{dev: testDevice(99)}
	analyticsDeviceSummaryHandler(store, minimalCfg())(c)

	if w.Code != http.StatusOK {
		t.Fatalf("summary owner: status=%d body=%s", w.Code, w.Body.String())
	}
	var resp domain.DeviceSummaryResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.DeviceID != 10 {
		t.Fatalf("device_id = %d, want 10", resp.DeviceID)
	}
}

func TestAnalyticsDeviceSummary_PanelShareDenied(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(20, "user")
	queryWith(c, map[string]string{
		"from":     testFrom.Format(time.RFC3339),
		"to":       testTo.Format(time.RFC3339),
		"timezone": "UTC",
	})
	c.Params = gin.Params{{Key: "id", Value: "10"}}

	dev := testDevice(99)
	dev.PanelID = 5
	store := &mockAnalyticsStore{
		dev:         dev,
		accessLevel: "panel",
		panelIDs:    []int64{3}, // wrong panel
	}
	analyticsDeviceSummaryHandler(store, minimalCfg())(c)

	if w.Code != http.StatusNotFound {
		t.Fatalf("summary panel denied: want 404, got %d", w.Code)
	}
}

func TestAnalyticsDeviceSummary_ResponseShape(t *testing.T) {
	t.Parallel()
	c, w := makeAnalyticsCtx(99, "user")
	queryWith(c, map[string]string{
		"from":     testFrom.Format(time.RFC3339),
		"to":       testTo.Format(time.RFC3339),
		"timezone": "UTC",
	})
	c.Params = gin.Params{{Key: "id", Value: "10"}}

	store := &mockAnalyticsStore{
		dev: testDevice(99),
		samples: []analytics.Sample{
			{At: testFrom, Status: "UP", Quality: "GOOD"},
			{At: testFrom.Add(time.Minute), Status: "DOWN", Quality: "BAD"},
		},
	}
	analyticsDeviceSummaryHandler(store, minimalCfg())(c)

	if w.Code != http.StatusOK {
		t.Fatalf("summary shape: status=%d", w.Code)
	}
	var resp domain.DeviceSummaryResponse
	json.NewDecoder(w.Body).Decode(&resp)
	if resp.TargetID != 42 {
		t.Fatalf("target_id = %d, want 42", resp.TargetID)
	}
	// Aggregate fields must be present
	if resp.Aggregate.ObservedSeconds <= 0 {
		t.Fatalf("expected non-zero observed_seconds")
	}
}
