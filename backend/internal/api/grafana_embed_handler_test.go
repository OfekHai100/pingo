package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/config"
)

// ---------------------------------------------------------------------------
// Stubs
// ---------------------------------------------------------------------------

type stubEmbedStore struct {
	visible    bool
	visibleErr error
}

func (s *stubEmbedStore) HasVisibleDeviceForTarget(_ context.Context, _, _ int64, _ bool) (bool, error) {
	return s.visible, s.visibleErr
}

func stubCfg(grafanaURL string) *config.Config {
	cfg := &config.Config{}
	cfg.Prometheus.GrafanaURL = grafanaURL
	cfg.Prometheus.Path = "/metrics"
	return cfg
}

func makeFakeGrafanaLogin(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/login" {
			t.Errorf("unexpected Grafana login path %q", r.URL.Path)
		}
		if got := r.Header.Get("X-Grafana-User"); got != "alice" {
			t.Errorf("expected X-Grafana-User=alice, got %q", got)
		}
		w.Header().Add("Set-Cookie", "grafana_session=sess123; Path=/grafana; HttpOnly")
		w.Header().Add("Set-Cookie", "grafana_session_expiry=456; Path=/grafana")
		http.Redirect(w, r, "/grafana/", http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

var testJWTSecret = []byte("test-secret-for-embed-tests")

func makeEmbedRequest(method, path string, queries map[string]string, cookies []*http.Cookie) (*httptest.ResponseRecorder, *gin.Context) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req, _ := http.NewRequest(method, path, nil)
	if len(queries) > 0 {
		q := req.URL.Query()
		for k, v := range queries {
			q.Set(k, v)
		}
		req.URL.RawQuery = q.Encode()
	}
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	c.Request = req
	return w, c
}

// ---------------------------------------------------------------------------
// signEmbedTicket / verifyEmbedTicket unit tests
// ---------------------------------------------------------------------------

func TestEmbedTicket_RoundTrip(t *testing.T) {
	key := embedTicketKey(testJWTSecret)
	expireUnix := time.Now().Add(embedTicketTTL).Unix()
	ticket := signEmbedTicket(key, "alice", 42, expireUnix)

	username, targetID, err := verifyEmbedTicket(key, ticket)
	if err != nil {
		t.Fatalf("verifyEmbedTicket: %v", err)
	}
	if username != "alice" || targetID != 42 {
		t.Errorf("got username=%q targetID=%d, want alice/42", username, targetID)
	}
}

func TestEmbedTicket_Expired(t *testing.T) {
	key := embedTicketKey(testJWTSecret)
	pastUnix := time.Now().Add(-time.Minute).Unix()
	ticket := signEmbedTicket(key, "alice", 1, pastUnix)

	_, _, err := verifyEmbedTicket(key, ticket)
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Errorf("expected expiry error, got %v", err)
	}
}

func TestEmbedTicket_WrongKey(t *testing.T) {
	key1 := embedTicketKey(testJWTSecret)
	key2 := embedTicketKey([]byte("different-secret"))
	expireUnix := time.Now().Add(embedTicketTTL).Unix()
	ticket := signEmbedTicket(key1, "alice", 1, expireUnix)

	_, _, err := verifyEmbedTicket(key2, ticket)
	if err == nil || !strings.Contains(err.Error(), "signature") {
		t.Errorf("expected signature error, got %v", err)
	}
}

func TestEmbedTicket_Tampered(t *testing.T) {
	key := embedTicketKey(testJWTSecret)
	expireUnix := time.Now().Add(embedTicketTTL).Unix()
	ticket := signEmbedTicket(key, "alice", 5, expireUnix)
	// Flip one byte in the middle of the ticket.
	runes := []byte(ticket)
	if len(runes) > 10 {
		runes[10] ^= 0xFF
	}
	_, _, err := verifyEmbedTicket(key, string(runes))
	if err == nil {
		t.Error("expected error for tampered ticket, got nil")
	}
}

func TestEmbedTicket_UsernameWithSpecialChars(t *testing.T) {
	key := embedTicketKey(testJWTSecret)
	expireUnix := time.Now().Add(embedTicketTTL).Unix()
	// Username containing colons must not break the format.
	ticket := signEmbedTicket(key, "user:with:colons", 7, expireUnix)
	username, targetID, err := verifyEmbedTicket(key, ticket)
	if err != nil {
		t.Fatalf("verifyEmbedTicket: %v", err)
	}
	if username != "user:with:colons" || targetID != 7 {
		t.Errorf("got username=%q targetID=%d", username, targetID)
	}
}

// ---------------------------------------------------------------------------
// grafanaEmbedHandler HTTP tests
// ---------------------------------------------------------------------------

func newEmbedGinContext(targetIDParam string, store embedStore, visible bool) (*httptest.ResponseRecorder, *gin.Context) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req, _ := http.NewRequest("GET", "/api/grafana/embed?target_id="+targetIDParam, nil)
	c.Request = req
	// Simulate JWT middleware having set userID and username.
	c.Set(auth.CtxUserID, int64(10))
	c.Set(auth.CtxUsername, "alice")
	c.Set(auth.CtxRole, "user")
	return w, c
}

func TestGrafanaEmbedHandler_MissingGrafanaURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &stubEmbedStore{visible: true}
	handler := grafanaEmbedHandler(store, testJWTSecret, stubCfg(""))

	w, c := newEmbedGinContext("5", store, true)
	handler(c)

	if w.Code != http.StatusNotImplemented {
		t.Errorf("expected 501 when GrafanaURL not configured, got %d", w.Code)
	}
}

func TestGrafanaEmbedHandler_MissingTargetIDIsNetworkWide(t *testing.T) {
	// target_id absent → network-wide embed (target_id=0), no visibility check.
	// The handler must issue the cookie and return 200.
	gin.SetMode(gin.TestMode)
	store := &stubEmbedStore{visible: false} // visibility check must NOT be called
	fakeGrafana := makeFakeGrafanaLogin(t)
	handler := grafanaEmbedHandler(store, testJWTSecret, stubCfg(fakeGrafana.URL))

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/api/grafana/embed", nil)
	c.Set(auth.CtxUserID, int64(10))
	c.Set(auth.CtxUsername, "alice")
	c.Set(auth.CtxRole, "user")
	handler(c)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200 for network-wide embed (no target_id), got %d (body: %s)", w.Code, w.Body.String())
	}
}

func TestGrafanaEmbedHandler_DeniedTarget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &stubEmbedStore{visible: false}
	handler := grafanaEmbedHandler(store, testJWTSecret, stubCfg("http://localhost:3001"))

	w, c := newEmbedGinContext("5", store, false)
	handler(c)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 for denied target, got %d", w.Code)
	}
}

func TestGrafanaEmbedHandler_IssueCookieForVisibleTarget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &stubEmbedStore{visible: true}
	fakeGrafana := makeFakeGrafanaLogin(t)
	handler := grafanaEmbedHandler(store, testJWTSecret, stubCfg(fakeGrafana.URL))

	w, c := newEmbedGinContext("42", store, true)
	handler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (body: %s)", w.Code, w.Body.String())
	}
	// Use the raw Set-Cookie header for attribute checks (HttpOnly, Path).
	var cookieFound bool
	var grafanaSessionFound bool
	for _, h := range w.Header()["Set-Cookie"] {
		if strings.Contains(h, embedCookieName+"=") {
			cookieFound = true
			if !strings.Contains(strings.ToLower(h), "httponly") {
				t.Errorf("expected HttpOnly cookie, got %q", h)
			}
			if !strings.Contains(h, "Path="+embedCookiePath) {
				t.Errorf("expected Path=%s, got %q", embedCookiePath, h)
			}
		}
		if strings.Contains(h, grafanaEmbedSessionCookie+"=sess123") {
			grafanaSessionFound = true
		}
	}
	if !cookieFound {
		t.Errorf("expected %q cookie in response, got headers: %v", embedCookieName, w.Header()["Set-Cookie"])
	}
	if !grafanaSessionFound {
		t.Errorf("expected %q cookie in response, got headers: %v", grafanaEmbedSessionCookie, w.Header()["Set-Cookie"])
	}
}

func TestGrafanaEmbedHandler_TicketCanBeDecoded(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &stubEmbedStore{visible: true}
	fakeGrafana := makeFakeGrafanaLogin(t)
	handler := grafanaEmbedHandler(store, testJWTSecret, stubCfg(fakeGrafana.URL))

	w, c := newEmbedGinContext("42", store, true)
	handler(c)

	// Use w.Result().Cookies() so that Gin's URL-encoding of the cookie value is
	// automatically decoded by the standard library cookie parser.
	var ticketVal string
	for _, ck := range w.Result().Cookies() {
		if ck.Name == embedCookieName {
			ticketVal = ck.Value
			break
		}
	}
	if ticketVal == "" {
		t.Fatal("no embed ticket in response")
	}
	key := embedTicketKey(testJWTSecret)
	username, targetID, err := verifyEmbedTicket(key, ticketVal)
	if err != nil {
		t.Fatalf("verifyEmbedTicket: %v", err)
	}
	if username != "alice" || targetID != 42 {
		t.Errorf("got username=%q targetID=%d, want alice/42", username, targetID)
	}
}

// ---------------------------------------------------------------------------
// grafanaProxyHandler HTTP tests
// ---------------------------------------------------------------------------

// makeFakeGrafana starts a test HTTP server that records the X-Grafana-User
// header and returns the given status code.
func makeFakeGrafana(t *testing.T, statusCode int) (*httptest.Server, *string) {
	t.Helper()
	var received string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get("X-Grafana-User")
		w.WriteHeader(statusCode)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &received
}

func makeValidCookie(username string, targetID int64) *http.Cookie {
	key := embedTicketKey(testJWTSecret)
	expireUnix := time.Now().Add(embedTicketTTL).Unix()
	ticket := signEmbedTicket(key, username, targetID, expireUnix)
	return &http.Cookie{Name: embedCookieName, Value: ticket}
}

func TestGrafanaProxyHandler_NoCookie(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := grafanaProxyHandler(testJWTSecret, stubCfg("http://localhost:3001"))

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/grafana/d/device-insights/x", nil)
	c.Params = gin.Params{{Key: "path", Value: "/d/device-insights/x"}}
	handler(c)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 without cookie, got %d", w.Code)
	}
}

func TestGrafanaProxyHandler_ExpiredTicket(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := grafanaProxyHandler(testJWTSecret, stubCfg("http://localhost:3001"))

	key := embedTicketKey(testJWTSecret)
	pastUnix := time.Now().Add(-time.Minute).Unix()
	expired := signEmbedTicket(key, "alice", 5, pastUnix)
	ck := &http.Cookie{Name: embedCookieName, Value: expired}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/grafana/d/x", nil)
	c.Request.AddCookie(ck)
	c.Params = gin.Params{{Key: "path", Value: "/d/x"}}
	handler(c)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for expired ticket, got %d", w.Code)
	}
}

func TestGrafanaProxyHandler_ForwardsUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fakeProm, receivedUser := makeFakeGrafana(t, http.StatusOK)

	handler := grafanaProxyHandler(testJWTSecret, stubCfg(fakeProm.URL))

	ck := makeValidCookie("alice", 5)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/grafana/d/device-insights/x", nil)
	c.Request.AddCookie(ck)
	c.Params = gin.Params{{Key: "path", Value: "/d/device-insights/x"}}
	handler(c)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200 from proxy, got %d", w.Code)
	}
	if *receivedUser != "alice" {
		t.Errorf("expected X-Grafana-User=alice forwarded, got %q", *receivedUser)
	}
}

func TestGrafanaProxyHandler_StripsBrowserInjectedGrafanaUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fakeProm, receivedUser := makeFakeGrafana(t, http.StatusOK)

	handler := grafanaProxyHandler(testJWTSecret, stubCfg(fakeProm.URL))

	ck := makeValidCookie("alice", 5)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/grafana/d/x", nil)
	c.Request.AddCookie(ck)
	// Attacker tries to inject a different user identity.
	c.Request.Header.Set("X-Grafana-User", "admin")
	c.Params = gin.Params{{Key: "path", Value: "/d/x"}}
	handler(c)

	// The proxy must use the ticket identity, not the browser header.
	if *receivedUser != "alice" {
		t.Errorf("proxy should override browser X-Grafana-User; got %q, want alice", *receivedUser)
	}
}

func TestGrafanaProxyHandler_RewritesEmbedSessionAndStripsDirectGrafanaAuthCookies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var receivedCookies string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedCookies = r.Header.Get("Cookie")
		w.WriteHeader(http.StatusOK)
	}))
	defer fake.Close()

	handler := grafanaProxyHandler(testJWTSecret, stubCfg(fake.URL))
	ck := makeValidCookie("alice", 5)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/grafana/d/x", nil)
	c.Request.AddCookie(ck)
	c.Request.AddCookie(&http.Cookie{Name: "grafana_session", Value: "sess123"})
	c.Request.AddCookie(&http.Cookie{Name: "grafana_session_expiry", Value: "123"})
	c.Request.AddCookie(&http.Cookie{Name: grafanaEmbedSessionCookie, Value: "embed-sess"})
	c.Request.AddCookie(&http.Cookie{Name: grafanaEmbedSessionExpiryCookie, Value: "456"})
	c.Request.AddCookie(&http.Cookie{Name: "login_token", Value: "old-token"})
	c.Request.AddCookie(&http.Cookie{Name: "redirect_to", Value: "/grafana/d/x"})
	c.Request.AddCookie(&http.Cookie{Name: "app_pref", Value: "rtl"})
	c.Params = gin.Params{{Key: "path", Value: "/d/x"}}
	handler(c)

	for _, stripped := range []string{embedCookieName, grafanaEmbedSessionCookie, grafanaEmbedSessionExpiryCookie, "login_token", "redirect_to", "sess123"} {
		if strings.Contains(receivedCookies, stripped) {
			t.Errorf("%s should be stripped from forwarded cookies, got %q", stripped, receivedCookies)
		}
	}
	if !strings.Contains(receivedCookies, "grafana_session=embed-sess") {
		t.Errorf("embed session should be rewritten to Grafana session cookie, got %q", receivedCookies)
	}
	if !strings.Contains(receivedCookies, "grafana_session_expiry=456") {
		t.Errorf("embed session expiry should be rewritten to Grafana expiry cookie, got %q", receivedCookies)
	}
	if !strings.Contains(receivedCookies, "app_pref=rtl") {
		t.Errorf("unrelated cookies should be forwarded, got %q", receivedCookies)
	}
}

func TestGrafanaProxyHandler_RewritesGrafanaAuthSetCookie(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "grafana_session=sess123; Path=/grafana; HttpOnly")
		w.Header().Add("Set-Cookie", "grafana_session_expiry=123; Path=/grafana; HttpOnly")
		w.Header().Add("Set-Cookie", "login_token=old-token; Path=/grafana; HttpOnly")
		w.Header().Add("Set-Cookie", "redirect_to=/grafana/d/x; Path=/grafana")
		w.Header().Add("Set-Cookie", "app_pref=rtl; Path=/grafana")
		w.WriteHeader(http.StatusOK)
	}))
	defer fake.Close()

	handler := grafanaProxyHandler(testJWTSecret, stubCfg(fake.URL))
	ck := makeValidCookie("alice", 5)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/grafana/d/x", nil)
	c.Request.AddCookie(ck)
	c.Params = gin.Params{{Key: "path", Value: "/d/x"}}
	handler(c)

	cookies := strings.Join(w.Result().Header.Values("Set-Cookie"), "\n")
	if !strings.Contains(cookies, grafanaEmbedSessionCookie+"=sess123") {
		t.Errorf("Grafana session cookie should be rewritten for embed isolation, got %q", cookies)
	}
	if !strings.Contains(cookies, grafanaEmbedSessionExpiryCookie+"=123") {
		t.Errorf("Grafana session expiry cookie should be rewritten for embed isolation, got %q", cookies)
	}
	if strings.Contains(cookies, "grafana_session=") || strings.Contains(cookies, "grafana_session_expiry=") {
		t.Errorf("raw Grafana auth cookies should not reach the browser, got %q", cookies)
	}
	if strings.Contains(cookies, "login_token") || strings.Contains(cookies, "redirect_to") {
		t.Errorf("Grafana transient auth cookies should be stripped from response, got %q", cookies)
	}
	if !strings.Contains(cookies, "app_pref=rtl") {
		t.Errorf("unrelated Set-Cookie headers should pass through, got %q", cookies)
	}
}

func TestGrafanaProxyHandler_ReturnsRedirectWithoutFollowing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/grafana/grafana/d/device-insights/device-insights", http.StatusFound)
	}))
	defer fake.Close()

	handler := grafanaProxyHandler(testJWTSecret, stubCfg(fake.URL+"/grafana"))
	ck := makeValidCookie("alice", 5)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/grafana/d/device-insights/device-insights", nil)
	c.Request.AddCookie(ck)
	c.Params = gin.Params{{Key: "path", Value: "/d/device-insights/device-insights"}}
	handler(c)

	if w.Code != http.StatusFound {
		t.Fatalf("expected proxied redirect status 302, got %d", w.Code)
	}
	if got := w.Result().Header.Get("Location"); got != "/grafana/d/device-insights/device-insights" {
		t.Fatalf("location = %q, want collapsed /grafana/d/device-insights/device-insights", got)
	}
}

func TestGrafanaProxyHandler_GrafanaUnreachable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// Use a URL that is guaranteed to fail to connect.
	handler := grafanaProxyHandler(testJWTSecret, stubCfg("http://127.0.0.1:19999"))

	ck := makeValidCookie("alice", 5)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/grafana/d/x", nil)
	c.Request.AddCookie(ck)
	c.Params = gin.Params{{Key: "path", Value: "/d/x"}}
	handler(c)

	if w.Code != http.StatusBadGateway {
		t.Errorf("expected 502 when Grafana unreachable, got %d", w.Code)
	}
	var body map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if !strings.Contains(body["error"], "unreachable") {
		t.Errorf("expected 'unreachable' in error body, got %q", body["error"])
	}
}

func TestGrafanaProxyHandler_NotConfigured(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := grafanaProxyHandler(testJWTSecret, stubCfg(""))

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/grafana/d/x", nil)
	c.Params = gin.Params{{Key: "path", Value: "/d/x"}}
	handler(c)

	if w.Code != http.StatusNotImplemented {
		t.Errorf("expected 501 when GrafanaURL not set, got %d", w.Code)
	}
}

// ---------------------------------------------------------------------------
// RTL embedding: verify there is no direction-specific header interference.
// The test checks that an RTL Accept-Language header passes through unchanged
// so Grafana can serve its default (LTR) UI without corruption.
// ---------------------------------------------------------------------------

func TestGrafanaProxyHandler_RTLEmbedding(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var receivedLang string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedLang = r.Header.Get("Accept-Language")
		w.WriteHeader(http.StatusOK)
	}))
	defer fake.Close()

	handler := grafanaProxyHandler(testJWTSecret, stubCfg(fake.URL))
	ck := makeValidCookie("user-he", 3)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest("GET", "/grafana/d/x", nil)
	c.Request.AddCookie(ck)
	c.Request.Header.Set("Accept-Language", "he-IL,he;q=0.9,en;q=0.8")
	c.Params = gin.Params{{Key: "path", Value: "/d/x"}}
	handler(c)

	// Proxy must forward Accept-Language as-is (RTL users get Grafana's own UI).
	if receivedLang != "he-IL,he;q=0.9,en;q=0.8" {
		t.Errorf("Accept-Language not forwarded correctly, got %q", receivedLang)
	}
}
