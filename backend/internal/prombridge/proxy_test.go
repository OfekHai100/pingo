package prombridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// Mock store
// ---------------------------------------------------------------------------

type mockStore struct {
	visibleIDs map[int64][]int64 // userID → visible target IDs
	userRoles  map[string]struct {
		id   int64
		role string
	}
	rawSamples    []BridgeSample
	hourlySamples []BridgeSample
	dailySamples  []BridgeSample
	targetIPs     map[int64]string
	requestedIDs  []int64
}

func (m *mockStore) GetVisibleTargetIDs(_ context.Context, userID int64, isAdmin bool) ([]int64, error) {
	if isAdmin {
		// return all unique IDs from all users
		seen := map[int64]bool{}
		var all []int64
		for _, ids := range m.visibleIDs {
			for _, id := range ids {
				if !seen[id] {
					seen[id] = true
					all = append(all, id)
				}
			}
		}
		return all, nil
	}
	return m.visibleIDs[userID], nil
}

func (m *mockStore) GetUserByLogin(_ context.Context, login string) (int64, string, error) {
	u, ok := m.userRoles[login]
	if !ok {
		return 0, "", errUserNotFound(login)
	}
	return u.id, u.role, nil
}

func (m *mockStore) FetchBridgeRawSamples(_ context.Context, targetIDs []int64, _ string, _, _ time.Time) ([]BridgeSample, error) {
	m.requestedIDs = append([]int64(nil), targetIDs...)
	return m.rawSamples, nil
}

func (m *mockStore) FetchBridgeHourlySamples(_ context.Context, _ []int64, _ string, _, _ time.Time) ([]BridgeSample, error) {
	return m.hourlySamples, nil
}

func (m *mockStore) FetchBridgeDailySamples(_ context.Context, _ []int64, _ string, _, _ time.Time) ([]BridgeSample, error) {
	return m.dailySamples, nil
}

func (m *mockStore) GetTargetIPs(_ context.Context, _ []int64) (map[int64]string, error) {
	return m.targetIPs, nil
}

type errUserNotFound string

func (e errUserNotFound) Error() string { return "user not found: " + string(e) }

// ---------------------------------------------------------------------------
// Proxy authentication tests
// ---------------------------------------------------------------------------

func newTestProxy(store Store, key string, promURL string) *proxy {
	return &proxy{
		store: store,
		cfg: ProxyConfig{
			PrometheusURL:     promURL,
			GrafanaServiceKey: key,
		},
	}
}

func TestProxy_AuthenticateRejectsBadKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	p := newTestProxy(&mockStore{}, "secret", "http://localhost:9090")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/", nil)
	c.Request.Header.Set("X-Grafana-Service-Key", "wrong")
	c.Request.Header.Set("X-Grafana-User", "alice")

	_, _, ok := p.authenticate(c)
	if ok {
		t.Error("expected authentication to fail with wrong service key")
	}
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

func TestProxy_AuthenticateAcceptsGoodKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	p := newTestProxy(&mockStore{}, "secret", "http://localhost:9090")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/", nil)
	c.Request.Header.Set("X-Grafana-Service-Key", "secret")
	c.Request.Header.Set("X-Grafana-User", "alice")

	login, _, ok := p.authenticate(c)
	if !ok {
		t.Error("expected authentication to succeed")
	}
	if login != "alice" {
		t.Errorf("expected login 'alice', got %q", login)
	}
}

func TestProxy_AuthenticateMissingUserHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	p := newTestProxy(&mockStore{}, "secret", "http://localhost:9090")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/", nil)
	c.Request.Header.Set("X-Grafana-Service-Key", "secret")
	// No X-Grafana-User header

	_, _, ok := p.authenticate(c)
	if ok {
		t.Error("expected failure when X-Grafana-User is missing")
	}
}

func TestProxy_AuthenticateEmptyKeySkipsCheck(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// Empty GrafanaServiceKey means service-key validation is disabled
	p := newTestProxy(&mockStore{}, "", "http://localhost:9090")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/", nil)
	c.Request.Header.Set("X-Grafana-User", "bob")
	// No service key header — should still pass when key is empty

	_, _, ok := p.authenticate(c)
	if !ok {
		t.Error("expected authentication to pass when service key is empty")
	}
}

// ---------------------------------------------------------------------------
// Proxy target resolution tests
// ---------------------------------------------------------------------------

func TestProxy_ResolveTargets_Owner(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &mockStore{
		visibleIDs: map[int64][]int64{10: {1, 2, 3}},
		userRoles: map[string]struct {
			id   int64
			role string
		}{"alice": {10, "user"}},
	}
	p := newTestProxy(store, "", "http://localhost:9090")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/", nil)

	ids, isAdmin, ok := p.resolveTargets(context.Background(), c, "alice", false)
	if !ok {
		t.Error("resolveTargets should succeed for owner")
	}
	if isAdmin {
		t.Error("owner should not resolve as admin")
	}
	if len(ids) != 3 {
		t.Errorf("expected 3 target IDs, got %d", len(ids))
	}
}

func TestProxy_ResolveTargets_Admin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &mockStore{
		visibleIDs: map[int64][]int64{
			1: {10, 11},
			2: {20, 21},
		},
	}
	p := newTestProxy(store, "", "http://localhost:9090")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/", nil)

	ids, isAdmin, ok := p.resolveTargets(context.Background(), c, "admin", true)
	if !ok {
		t.Error("resolveTargets should succeed for admin")
	}
	if !isAdmin {
		t.Error("admin should resolve as admin")
	}
	if len(ids) != 4 {
		t.Errorf("expected 4 target IDs for admin, got %d: %v", len(ids), ids)
	}
}

func TestProxy_ResolveTargets_RevokedUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &mockStore{
		visibleIDs: map[int64][]int64{}, // user has no visibility
		userRoles: map[string]struct {
			id   int64
			role string
		}{"alice": {99, "user"}},
	}
	p := newTestProxy(store, "", "http://localhost:9090")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/", nil)

	ids, isAdmin, ok := p.resolveTargets(context.Background(), c, "alice", false)
	if !ok {
		t.Error("resolveTargets should succeed even with no visibility")
	}
	if isAdmin {
		t.Error("revoked user should not resolve as admin")
	}
	if len(ids) != 0 {
		t.Errorf("expected 0 target IDs for revoked user, got %d", len(ids))
	}
}

func TestProxy_ResolveTargets_UnknownUserFails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &mockStore{
		userRoles: map[string]struct {
			id   int64
			role string
		}{}, // empty
	}
	p := newTestProxy(store, "", "http://localhost:9090")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/", nil)

	_, _, ok := p.resolveTargets(context.Background(), c, "nonexistent", false)
	if ok {
		t.Error("resolveTargets should fail for unknown user")
	}
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for unknown user, got %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// Label discovery: hidden target injection prevention
// ---------------------------------------------------------------------------

func TestProxy_LabelValues_ForbiddenLabel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &mockStore{
		visibleIDs: map[int64][]int64{1: {5}},
		userRoles: map[string]struct {
			id   int64
			role string
		}{"alice": {1, "user"}},
	}
	p := newTestProxy(store, "", "http://prometheus:9090")

	// device_name is still forbidden (not target-scoped).
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/api/v1/label/device_name/values", nil)
	c.Params = gin.Params{gin.Param{Key: "name", Value: "device_name"}}
	c.Request.Header.Set("X-Grafana-User", "alice")

	p.handleLabelValues(c)
	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 for 'device_name' label discovery, got %d", w.Code)
	}
}

func TestProxy_LabelValues_IPAllowed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &mockStore{
		visibleIDs: map[int64][]int64{1: {5}},
		userRoles: map[string]struct {
			id   int64
			role string
		}{"alice": {1, "user"}},
	}
	// ip is now allowed — the proxy forwards to Prometheus with target_id scoping.
	// Provide a metric-scoped match[] as Grafana does (label_values(metric, label)).
	// Without a real Prometheus, the request will fail at the forward step (502),
	// but it must not return 403 or 400 (auth/validation errors).
	p := newTestProxy(store, "", "http://127.0.0.1:0") // unreachable → 502 expected

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req, _ := http.NewRequest("GET", `/api/v1/label/ip/values?match[]={__name__="pinger_target_status"}`, nil)
	c.Request = req
	c.Params = gin.Params{gin.Param{Key: "name", Value: "ip"}}
	c.Request.Header.Set("X-Grafana-User", "alice")

	p.handleLabelValues(c)
	if w.Code == http.StatusForbidden || w.Code == http.StatusBadRequest {
		t.Errorf("ip label discovery must not return %d (auth/validation error); body: %s", w.Code, w.Body.String())
	}
}

// ---------------------------------------------------------------------------
// Same-target / different-panel isolation
// ---------------------------------------------------------------------------

func TestProxy_SameTargetDifferentPanelIsolation(t *testing.T) {
	// User A sees target 1 (via panel 10), user B sees target 1 (via panel 11).
	// Both should resolve exactly target_id=1 — no other targets should be visible.
	storeA := &mockStore{
		visibleIDs: map[int64][]int64{1: {1}},
		userRoles: map[string]struct {
			id   int64
			role string
		}{"alice": {1, "user"}},
	}
	storeB := &mockStore{
		visibleIDs: map[int64][]int64{2: {1}},
		userRoles: map[string]struct {
			id   int64
			role string
		}{"bob": {2, "user"}},
	}

	for _, tc := range []struct {
		store     Store
		userID    int64
		userLogin string
	}{
		{storeA, 1, "alice"},
		{storeB, 2, "bob"},
	} {
		gin.SetMode(gin.TestMode)
		p := newTestProxy(tc.store, "", "")

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest("GET", "/", nil)

		ids, _, ok := p.resolveTargets(context.Background(), c, tc.userLogin, false)
		if !ok {
			t.Errorf("resolveTargets should succeed for user %q", tc.userLogin)
			continue
		}
		if len(ids) != 1 || ids[0] != 1 {
			t.Errorf("user %q (uid=%d) should only see target 1, got %v", tc.userLogin, tc.userID, ids)
		}
	}
}

// ---------------------------------------------------------------------------
// Metadata endpoint tests
// ---------------------------------------------------------------------------

func TestProxy_Metadata_UnknownMetricRejected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// Use a mock prometheus upstream that always returns 200
	fakeProm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer fakeProm.Close()

	store := &mockStore{}
	p := newTestProxy(store, "", fakeProm.URL)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/api/v1/metadata?metric=totally_unknown", nil)
	c.Request.Header.Set("X-Grafana-User", "admin")
	c.Request.Header.Set("X-Grafana-Role", "Admin")

	p.handleMetadata(c)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for unknown metric, got %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// Query timeout simulation (proxy rejects missing query param)
// ---------------------------------------------------------------------------

func TestProxy_QueryMissingParamRejected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &mockStore{
		visibleIDs: map[int64][]int64{1: {5}},
		userRoles: map[string]struct {
			id   int64
			role string
		}{"alice": {1, "user"}},
	}
	p := newTestProxy(store, "", "http://localhost:9090")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/api/v1/query", nil)
	c.Request.Header.Set("X-Grafana-User", "alice")

	p.handleQuery(c)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for missing query param, got %d", w.Code)
	}
}

func TestProxy_QueryAdminRoleFromStoreAllowsFleetMetric(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var gotQuery string
	fakeProm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query().Get("query")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
	}))
	defer fakeProm.Close()

	store := &mockStore{
		visibleIDs: map[int64][]int64{1: {5}},
		userRoles: map[string]struct {
			id   int64
			role string
		}{"admin": {1, "admin"}},
	}
	p := newTestProxy(store, "", fakeProm.URL)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/api/v1/query?query=pingo%3Afleet%3Aup_count", nil)
	c.Request.Header.Set("X-Grafana-User", "admin")

	p.handleQuery(c)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	if gotQuery != "pingo:fleet:up_count" {
		t.Fatalf("expected fleet query to pass through unchanged, got %q", gotQuery)
	}
}

// TestProxy_QueryRangePOSTFormBodyParamsForwarded is the regression test for
// the Grafana proxy dropping POST body parameters. Grafana's Prometheus
// datasource defaults to POST for query_range, with query/start/end/step/
// timeout sent as a form-encoded body rather than in the URL query string.
// Before the fix, forwardToPrometheus built the upstream request from
// c.Request.URL.Query() only, so start/end/step were silently discarded and
// Prometheus would reject the resulting request.
func TestProxy_QueryRangePOSTFormBodyParamsForwarded(t *testing.T) {
	gin.SetMode(gin.TestMode)

	gotParams := url.Values{}
	var gotMethod string
	fakeProm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotParams = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[]}}`))
	}))
	defer fakeProm.Close()

	store := &mockStore{
		visibleIDs: map[int64][]int64{1: {5}},
		userRoles: map[string]struct {
			id   int64
			role string
		}{"admin": {1, "admin"}},
	}
	p := newTestProxy(store, "", fakeProm.URL)

	form := url.Values{}
	form.Set("query", "pingo:fleet:up_count")
	form.Set("start", "1700000000")
	form.Set("end", "1700003600")
	form.Set("step", "60")
	form.Set("timeout", "30s")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("POST", "/api/v1/query_range", strings.NewReader(form.Encode()))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c.Request.Header.Set("X-Grafana-User", "admin")

	p.handleQueryRange(c)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	if gotMethod != http.MethodGet {
		t.Fatalf("expected proxy to always issue GET upstream, got %s", gotMethod)
	}
	for _, tc := range []struct{ key, want string }{
		{"start", "1700000000"},
		{"end", "1700003600"},
		{"step", "60"},
		{"timeout", "30s"},
	} {
		if got := gotParams.Get(tc.key); got != tc.want {
			t.Errorf("upstream param %q = %q, want %q (was dropped from POST body)", tc.key, got, tc.want)
		}
	}
	if got := gotParams.Get("query"); got != "pingo:fleet:up_count" {
		t.Errorf("upstream query = %q, want unchanged fleet query", got)
	}
}
