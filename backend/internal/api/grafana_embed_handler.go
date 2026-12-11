package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/config"
)

const (
	embedTicketTTL  = 24 * time.Hour
	embedCookieName = "embed_ticket"
	embedCookiePath = "/grafana"

	grafanaEmbedSessionCookie       = "grafana_embed_session"
	grafanaEmbedSessionExpiryCookie = "grafana_embed_session_expiry"
	grafanaEmbedRememberCookie      = "grafana_embed_remember"
)

// embedStore is the subset of db.Store needed for embed ticket issuance.
type embedStore interface {
	HasVisibleDeviceForTarget(ctx context.Context, targetID, userID int64, isAdmin bool) (bool, error)
}

// embedTicketKey derives a per-deployment HMAC key from the JWT secret so embed
// tickets use a different signing key than JWT tokens.
func embedTicketKey(jwtSecret []byte) []byte {
	h := hmac.New(sha256.New, jwtSecret)
	h.Write([]byte("grafana-embed-ticket-v1"))
	return h.Sum(nil)
}

// signEmbedTicket creates a cookie value signed with HMAC-SHA256.
// Format: base64url(username).targetID.expireUnix.base64url(HMAC)
// Uses '.' as separator: all fields are base64url or decimal digits, neither of
// which contains '.', and '.' is not percent-encoded by http.SetCookie/url.QueryEscape.
func signEmbedTicket(key []byte, username string, targetID, expireUnix int64) string {
	userB64 := base64.RawURLEncoding.EncodeToString([]byte(username))
	msg := fmt.Sprintf("%s.%d.%d", userB64, targetID, expireUnix)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msg))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return msg + "." + sig
}

// verifyEmbedTicket validates a signed embed ticket.
// Returns (username, targetID, nil) on success; non-nil error on any failure.
func verifyEmbedTicket(key []byte, ticket string) (string, int64, error) {
	// Format: base64url_username.targetID.expireUnix.base64url_sig
	// Split from the right to isolate the sig (base64url, no '.').
	lastDot := strings.LastIndex(ticket, ".")
	if lastDot < 0 {
		return "", 0, fmt.Errorf("embed: malformed ticket")
	}
	msg := ticket[:lastDot]
	sigStr := ticket[lastDot+1:]

	sig, err := base64.RawURLEncoding.DecodeString(sigStr)
	if err != nil {
		return "", 0, fmt.Errorf("embed: invalid sig encoding")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msg))
	if !hmac.Equal(mac.Sum(nil), sig) {
		return "", 0, fmt.Errorf("embed: invalid ticket signature")
	}

	// msg = base64url_username.targetID.expireUnix
	parts := strings.SplitN(msg, ".", 3)
	if len(parts) != 3 {
		return "", 0, fmt.Errorf("embed: malformed ticket message")
	}
	userBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", 0, fmt.Errorf("embed: invalid username encoding")
	}
	targetID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return "", 0, fmt.Errorf("embed: invalid target_id in ticket")
	}
	expireUnix, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		return "", 0, fmt.Errorf("embed: invalid expiry in ticket")
	}
	if time.Now().Unix() > expireUnix {
		return "", 0, fmt.Errorf("embed: ticket expired")
	}
	return string(userBytes), targetID, nil
}

func cookieName(cookieHeaderPart string) string {
	part := strings.TrimSpace(cookieHeaderPart)
	if part == "" {
		return ""
	}
	if idx := strings.Index(part, "="); idx >= 0 {
		return strings.TrimSpace(part[:idx])
	}
	return part
}

func grafanaEmbedCookieUpstreamName(name string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case grafanaEmbedSessionCookie:
		return "grafana_session", true
	case grafanaEmbedSessionExpiryCookie:
		return "grafana_session_expiry", true
	case grafanaEmbedRememberCookie:
		return "grafana_remember", true
	default:
		return "", false
	}
}

func grafanaUpstreamCookieEmbedName(name string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "grafana_session":
		return grafanaEmbedSessionCookie, true
	case "grafana_session_expiry":
		return grafanaEmbedSessionExpiryCookie, true
	case "grafana_remember":
		return grafanaEmbedRememberCookie, true
	default:
		return "", false
	}
}

func shouldStripBrowserCookieFromGrafanaProxy(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case embedCookieName,
		"grafana_session",
		"grafana_session_expiry",
		"grafana_remember",
		"login_token",
		"redirect_to":
		return true
	default:
		return false
	}
}

func shouldStripGrafanaSetCookie(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "login_token", "redirect_to":
		return true
	default:
		return false
	}
}

func rewriteCookieForGrafanaUpstream(part string) (string, bool) {
	part = strings.TrimSpace(part)
	if part == "" {
		return "", false
	}
	name := cookieName(part)
	if upstreamName, ok := grafanaEmbedCookieUpstreamName(name); ok {
		if idx := strings.Index(part, "="); idx >= 0 {
			return upstreamName + part[idx:], true
		}
		return upstreamName, true
	}
	if shouldStripBrowserCookieFromGrafanaProxy(name) {
		return "", false
	}
	return part, true
}

func rewriteSetCookieFromGrafana(v string) (string, bool) {
	name := cookieName(v)
	if embedName, ok := grafanaUpstreamCookieEmbedName(name); ok {
		if idx := strings.Index(v, "="); idx >= 0 {
			return embedName + v[idx:], true
		}
		return embedName, true
	}
	if shouldStripGrafanaSetCookie(name) {
		return "", false
	}
	return v, true
}

func grafanaLoginSessionCookies(ctx context.Context, grafanaURL, username string) ([]string, error) {
	upstream, err := url.Parse(grafanaURL)
	if err != nil {
		return nil, fmt.Errorf("bad grafana URL configuration: %w", err)
	}
	upstream.Path = strings.TrimRight(upstream.Path, "/") + "/login"
	upstream.RawQuery = ""

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, upstream.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to build Grafana login request: %w", err)
	}
	req.Header.Set("X-Grafana-User", username)

	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Grafana login request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Grafana login returned %d", resp.StatusCode)
	}

	var cookies []string
	for _, v := range resp.Header.Values("Set-Cookie") {
		if rewritten, ok := rewriteSetCookieFromGrafana(v); ok {
			cookies = append(cookies, rewritten)
		}
	}
	return cookies, nil
}

// grafanaEmbedHandler handles GET /api/grafana/embed?target_id=X.
// Requires JWT auth (registered in the authed group). Verifies that the caller
// can access the requested target, then issues a short-lived HttpOnly embed
// ticket cookie scoped to /grafana so the browser can authenticate the
// subsequent /grafana/* proxy requests without exposing credentials to JS.
// It also primes Grafana's auth-proxy login-token session cookie so Grafana's
// frontend can successfully call /api/user/auth-tokens/rotate inside the iframe.
func grafanaEmbedHandler(store embedStore, jwtSecret []byte, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		if cfg.Prometheus.GrafanaURL == "" {
			c.JSON(http.StatusNotImplemented, gin.H{"error": "grafana integration not configured"})
			return
		}

		username := auth.GetUsername(c)
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		tidStr := c.Query("target_id")
		var targetID int64
		if tidStr != "" {
			var err error
			targetID, err = strconv.ParseInt(tidStr, 10, 64)
			if err != nil || targetID < 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid target_id"})
				return
			}
		}
		// targetID == 0 means "network-wide view" (no specific target): skip the
		// per-target visibility check. The Prometheus proxy enforces per-user data
		// access, so the embed ticket is safe to issue for any authenticated user.
		if targetID > 0 {
			visible, err := store.HasVisibleDeviceForTarget(c.Request.Context(), targetID, userID, isAdmin)
			if err != nil {
				log.Printf("grafanaEmbed: HasVisibleDeviceForTarget target=%d user=%d: %v", targetID, userID, err)
				c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify access"})
				return
			}
			if !visible {
				c.JSON(http.StatusForbidden, gin.H{"error": "target not accessible"})
				return
			}
		}

		key := embedTicketKey(jwtSecret)
		expireUnix := time.Now().Add(embedTicketTTL).Unix()
		ticket := signEmbedTicket(key, username, targetID, expireUnix)

		// Secure flag only when the connection is already HTTPS.
		secure := c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https"
		c.SetCookie(
			embedCookieName,
			ticket,
			int(embedTicketTTL.Seconds()),
			embedCookiePath,
			"", // domain empty = current host
			secure,
			true, // HttpOnly - JS cannot read this cookie
		)
		loginCookies, err := grafanaLoginSessionCookies(c.Request.Context(), cfg.Prometheus.GrafanaURL, username)
		if err != nil {
			log.Printf("grafanaEmbed: login session bootstrap failed: %v", err)
		}
		for _, cookie := range loginCookies {
			c.Writer.Header().Add("Set-Cookie", cookie)
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// grafanaProxyHandler handles GET|POST|… /grafana/*path.
// Validates the HttpOnly embed ticket cookie, then forwards the request to the
// configured Grafana instance, injecting X-Grafana-User so Grafana's auth-proxy
// module can authenticate the session. Grafana must never be reachable directly
// from the browser — this handler is the sole trusted gateway.
func grafanaProxyHandler(jwtSecret []byte, cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		grafanaURL := cfg.Prometheus.GrafanaURL
		if grafanaURL == "" {
			c.JSON(http.StatusNotImplemented, gin.H{"error": "grafana proxy not configured"})
			return
		}

		ticket, err := c.Cookie(embedCookieName)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing embed ticket - call /api/grafana/embed first"})
			return
		}
		key := embedTicketKey(jwtSecret)
		username, _, err := verifyEmbedTicket(key, ticket)
		if err != nil {
			log.Printf("grafanaProxy: invalid embed ticket: %v", err)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired embed ticket"})
			return
		}

		// Build upstream URL.
		path := c.Param("path")
		upstream, err := url.Parse(grafanaURL)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "bad grafana URL configuration"})
			return
		}
		upstream.Path = strings.TrimRight(upstream.Path, "/") + path
		upstream.RawQuery = c.Request.URL.RawQuery

		req, err := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, upstream.String(), c.Request.Body)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to build upstream request"})
			return
		}

		// Forward all headers except Cookie (rebuilt below) and any incoming
		// X-Grafana-User (preventing browser spoofing).
		for k, vals := range c.Request.Header {
			kl := strings.ToLower(k)
			if kl == "cookie" || kl == "x-grafana-user" {
				continue
			}
			req.Header[k] = vals
		}

		// Rebuild Cookie without the embed ticket or direct Grafana auth cookies.
		// Browser cookies are host-scoped, not port-scoped, so direct admin access
		// at localhost:3001 can leak grafana_session into localhost:5173/grafana.
		// The embedded Grafana session is preserved under a proxy-only cookie name
		// and rewritten back to Grafana's expected name only for upstream requests.
		var cookieParts []string
		for _, line := range c.Request.Header["Cookie"] {
			for _, part := range strings.Split(line, ";") {
				if rewritten, ok := rewriteCookieForGrafanaUpstream(part); ok {
					cookieParts = append(cookieParts, rewritten)
				}
			}
		}
		if len(cookieParts) > 0 {
			req.Header.Set("Cookie", strings.Join(cookieParts, "; "))
		}

		// Inject auth-proxy identity — Grafana trusts this from our IP only.
		req.Header.Set("X-Grafana-User", username)

		client := &http.Client{
			Timeout: 60 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		resp, err := client.Do(req)
		if err != nil {
			log.Printf("grafanaProxy: upstream %s error: %v", upstream, err)
			c.JSON(http.StatusBadGateway, gin.H{"error": "grafana unreachable"})
			return
		}
		defer resp.Body.Close()

		// Derive the sub-path prefix from the configured grafana_url (e.g. "/grafana").
		// upstream.Path is already extended with the request path, so re-parse the
		// base URL to get only the configured prefix.
		subPath := ""
		if base, err2 := url.Parse(grafanaURL); err2 == nil {
			subPath = strings.TrimRight(base.Path, "/")
		}

		c.Status(resp.StatusCode)
		for k, vals := range resp.Header {
			kl := strings.ToLower(k)
			for _, v := range vals {
				if kl == "set-cookie" {
					var ok bool
					v, ok = rewriteSetCookieFromGrafana(v)
					if !ok {
						continue
					}
				}
				if kl == "location" && subPath != "" {
					v = collapseGrafanaSubPath(v, subPath)
				}
				c.Writer.Header().Add(k, v)
			}
		}
		_, _ = io.Copy(c.Writer, resp.Body)
	}
}

// collapseGrafanaSubPath removes repeated occurrences of subPath from a
// redirect Location value.  When Grafana's React app handles a failed
// auth-token rotation, it builds the login URL as appSubUrl + currentPath,
// but currentPath already starts with appSubUrl.  Each cycle appends one
// more copy, so /grafana/grafana/grafana/.../d/foo grows unboundedly.
// This function collapses any run of the prefix down to a single one before
// the browser sees the header, breaking the growth loop.
func collapseGrafanaSubPath(loc, subPath string) string {
	doubled := subPath + subPath
	if !strings.Contains(loc, doubled) {
		return loc
	}
	for strings.Contains(loc, doubled) {
		loc = strings.ReplaceAll(loc, doubled, subPath)
	}
	return loc
}
