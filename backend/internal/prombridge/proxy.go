package prombridge

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const proxyTimeout = 30 * time.Second

// ProxyConfig holds configuration for the Grafana→Prometheus query proxy.
type ProxyConfig struct {
	// PrometheusURL is the upstream Prometheus address (e.g. http://prometheus:9090).
	PrometheusURL string
	// GrafanaServiceKey is the shared secret Grafana must supply in the
	// X-Grafana-Service-Key header. Empty means authentication is disabled
	// (use only in isolated networks).
	GrafanaServiceKey string
}

// ProxyHandlers returns Gin handlers for the Grafana-facing Prometheus API proxy.
// All routes are registered under a common prefix (e.g. /api/grafana/prometheus).
// The caller registers them with the appropriate auth middleware.
func ProxyHandlers(store Store, cfg ProxyConfig) map[string]gin.HandlerFunc {
	p := &proxy{store: store, cfg: cfg}
	return map[string]gin.HandlerFunc{
		"query":           p.handleQuery,
		"query_range":     p.handleQueryRange,
		"query_exemplars": p.handleQueryExemplars,
		"series":          p.handleSeries,
		"labels":          p.handleLabels,
		"label_values":    p.handleLabelValues,
		"metadata":        p.handleMetadata,
	}
}

type proxy struct {
	store Store
	cfg   ProxyConfig
}

// authenticate validates the Grafana service key and returns (userLogin, isAdmin, ok).
// When GrafanaServiceKey is empty, all service-key checks are skipped.
func (p *proxy) authenticate(c *gin.Context) (userLogin string, isAdmin bool, ok bool) {
	if p.cfg.GrafanaServiceKey != "" {
		key := c.GetHeader("X-Grafana-Service-Key")
		if key != p.cfg.GrafanaServiceKey {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid grafana service key"})
			return "", false, false
		}
	}

	userLogin = c.GetHeader("X-Grafana-User")
	if userLogin == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing X-Grafana-User header"})
		return "", false, false
	}

	// X-Grafana-Role header is set by Grafana auth proxy for the user's org role.
	role := strings.ToLower(c.GetHeader("X-Grafana-Role"))
	isAdmin = role == "admin"
	return userLogin, isAdmin, true
}

// resolveTargets resolves the caller's visible target IDs from the database
// using the login name from the X-Grafana-User header and the isAdmin flag
// derived from the authenticate call. The returned admin flag includes the
// database role lookup when Grafana did not provide X-Grafana-Role.
func (p *proxy) resolveTargets(ctx context.Context, c *gin.Context, userLogin string, isAdmin bool) ([]int64, bool, bool) {
	ctx2, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var uid int64
	if !isAdmin {
		var role string
		var err error
		uid, role, err = p.store.GetUserByLogin(ctx2, userLogin)
		if err != nil {
			log.Printf("prombridge proxy: user lookup for %q: %v", userLogin, err)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "user not found"})
			return nil, false, false
		}
		isAdmin = role == "admin"
	}

	ids, err := p.store.GetVisibleTargetIDs(ctx2, uid, isAdmin)
	if err != nil {
		log.Printf("prombridge proxy: resolve targets for user %q (uid=%d): %v", userLogin, uid, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve targets"})
		return nil, false, false
	}
	return ids, isAdmin, true
}

// handleQuery handles GET/POST /api/v1/query.
func (p *proxy) handleQuery(c *gin.Context) {
	userLogin, isAdmin, ok := p.authenticate(c)
	if !ok {
		return
	}
	targetIDs, isAdmin, ok := p.resolveTargets(c.Request.Context(), c, userLogin, isAdmin)
	if !ok {
		return
	}

	query := c.Query("query")
	if query == "" {
		query, _ = c.GetPostForm("query")
	}
	if query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing query parameter"})
		return
	}

	rewritten, err := RewriteQuery(query, targetIDs, isAdmin)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("query authorization error: %v", err)})
		return
	}

	p.forwardToPrometheus(c, rewritten.Expr, "query")
}

// handleQueryRange handles GET/POST /api/v1/query_range.
func (p *proxy) handleQueryRange(c *gin.Context) {
	userLogin, isAdmin, ok := p.authenticate(c)
	if !ok {
		return
	}
	targetIDs, isAdmin, ok := p.resolveTargets(c.Request.Context(), c, userLogin, isAdmin)
	if !ok {
		return
	}

	query := c.Query("query")
	if query == "" {
		query, _ = c.GetPostForm("query")
	}
	if query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing query parameter"})
		return
	}

	rewritten, err := RewriteQuery(query, targetIDs, isAdmin)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("query authorization error: %v", err)})
		return
	}

	p.forwardToPrometheus(c, rewritten.Expr, "query_range")
}

// handleQueryExemplars handles POST /api/v1/query_exemplars.
func (p *proxy) handleQueryExemplars(c *gin.Context) {
	userLogin, isAdmin, ok := p.authenticate(c)
	if !ok {
		return
	}
	targetIDs, isAdmin, ok := p.resolveTargets(c.Request.Context(), c, userLogin, isAdmin)
	if !ok {
		return
	}

	query := c.Query("query")
	if query == "" {
		query, _ = c.GetPostForm("query")
	}
	if query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing query parameter"})
		return
	}

	rewritten, err := RewriteQuery(query, targetIDs, isAdmin)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("query authorization error: %v", err)})
		return
	}

	p.forwardToPrometheus(c, rewritten.Expr, "query_exemplars")
}

// handleSeries handles GET /api/v1/series.
func (p *proxy) handleSeries(c *gin.Context) {
	userLogin, isAdmin, ok := p.authenticate(c)
	if !ok {
		return
	}
	targetIDs, isAdmin, ok := p.resolveTargets(c.Request.Context(), c, userLogin, isAdmin)
	if !ok {
		return
	}

	matchers := c.QueryArray("match[]")
	if len(matchers) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing match[] parameter"})
		return
	}

	rewritten := make([]string, 0, len(matchers))
	for _, m := range matchers {
		rw, err := ExtractMatchSelectors(m, targetIDs, isAdmin)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("match[] authorization: %v", err)})
			return
		}
		rewritten = append(rewritten, rw)
	}

	p.forwardMatchersToPrometheus(c, rewritten, "series")
}

// handleLabels handles GET /api/v1/labels.
func (p *proxy) handleLabels(c *gin.Context) {
	userLogin, isAdmin, ok := p.authenticate(c)
	if !ok {
		return
	}
	targetIDs, isAdmin, ok := p.resolveTargets(c.Request.Context(), c, userLogin, isAdmin)
	if !ok {
		return
	}

	matchers := c.QueryArray("match[]")
	if len(matchers) == 0 {
		// No matchers: inject a default pingo_ filter to scope the response
		matchers = []string{`{target_id=~""}`}
	}

	rewritten := make([]string, 0, len(matchers))
	for _, m := range matchers {
		rw, err := ExtractMatchSelectors(m, targetIDs, isAdmin)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("match[] authorization: %v", err)})
			return
		}
		rewritten = append(rewritten, rw)
	}

	p.forwardMatchersToPrometheus(c, rewritten, "labels")
}

// handleLabelValues handles GET /api/v1/label/:name/values.
func (p *proxy) handleLabelValues(c *gin.Context) {
	userLogin, isAdmin, ok := p.authenticate(c)
	if !ok {
		return
	}
	targetIDs, isAdmin, ok := p.resolveTargets(c.Request.Context(), c, userLogin, isAdmin)
	if !ok {
		return
	}

	labelName := c.Param("name")
	if labelName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing label name"})
		return
	}

	// Reject attempts to enumerate device/dashboard labels that are not target-scoped.
	forbidden := map[string]bool{"device_name": true, "dashboard_name": true, "panel_name": true}
	if forbidden[labelName] {
		c.JSON(http.StatusForbidden, gin.H{"error": fmt.Sprintf("label %q is not discoverable", labelName)})
		return
	}

	matchers := c.QueryArray("match[]")
	if len(matchers) == 0 {
		// Default scope: require at least a target_id restriction.
		matchers = []string{fmt.Sprintf(`{target_id=~"%s"}`, buildTargetIDRegex(targetIDs))}
	}

	rewritten := make([]string, 0, len(matchers))
	for _, m := range matchers {
		rw, err := ExtractMatchSelectors(m, targetIDs, isAdmin)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("match[] authorization: %v", err)})
			return
		}
		rewritten = append(rewritten, rw)
	}

	p.forwardLabelValuesToPrometheus(c, labelName, rewritten)
}

// handleMetadata handles GET /api/v1/metadata.
func (p *proxy) handleMetadata(c *gin.Context) {
	userLogin, isAdmin, ok := p.authenticate(c)
	if !ok {
		return
	}
	_, isAdmin, ok = p.resolveTargets(c.Request.Context(), c, userLogin, isAdmin)
	if !ok {
		return
	}

	metric := c.Query("metric")
	if metric != "" {
		known, adminOnly := IsKnownMetric(metric)
		if !known {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("unknown metric %q", metric)})
			return
		}
		if adminOnly && !isAdmin {
			c.JSON(http.StatusForbidden, gin.H{"error": fmt.Sprintf("metric %q requires admin access", metric)})
			return
		}
	} else if !isAdmin {
		// Non-admin without specific metric: scope to pingo_ namespace
		metric = "pingo_"
	}

	p.forwardMetadataToPrometheus(c, metric)
}

// ---------------------------------------------------------------------------
// HTTP forwarding helpers
// ---------------------------------------------------------------------------

func (p *proxy) forwardToPrometheus(c *gin.Context, rewrittenQuery string, endpoint string) {
	upstreamURL, err := url.Parse(p.cfg.PrometheusURL)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "bad prometheus URL"})
		return
	}
	upstreamURL.Path = strings.TrimRight(upstreamURL.Path, "/") + "/api/v1/" + endpoint

	// Grafana's Prometheus datasource defaults to POST for query/query_range,
	// carrying start/end/step/timeout etc. as a form-encoded body rather than in
	// the URL query string. Ensure the body is parsed here (idempotent — safe
	// even if a handler already called GetPostForm, and a no-op for GET) rather
	// than relying on caller ordering, so these parameters are never silently
	// dropped depending on which branch a handler happened to take.
	_ = c.Request.ParseForm()

	// Copy all original query + POST-form parameters except "query"/"match[]"
	// (query is rewritten below; match[] is rewritten by the matcher-forwarding
	// path, not this one). POST-form values win on key collision since they're
	// the authoritative body of a POST request.
	params := url.Values{}
	for k, vs := range c.Request.URL.Query() {
		if k == "query" || k == "match[]" {
			continue
		}
		params[k] = vs
	}
	for k, vs := range c.Request.PostForm {
		if k == "query" || k == "match[]" {
			continue
		}
		params[k] = vs
	}
	params.Set("query", rewrittenQuery)
	upstreamURL.RawQuery = params.Encode()

	p.doProxy(c, upstreamURL.String(), http.MethodGet, nil)
}

func (p *proxy) forwardMatchersToPrometheus(c *gin.Context, matchers []string, endpoint string) {
	upstreamURL, err := url.Parse(p.cfg.PrometheusURL)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "bad prometheus URL"})
		return
	}
	upstreamURL.Path = strings.TrimRight(upstreamURL.Path, "/") + "/api/v1/" + endpoint

	params := url.Values{}
	for k, vs := range c.Request.URL.Query() {
		if k == "match[]" {
			continue
		}
		params[k] = vs
	}
	for _, m := range matchers {
		params.Add("match[]", m)
	}
	upstreamURL.RawQuery = params.Encode()

	p.doProxy(c, upstreamURL.String(), http.MethodGet, nil)
}

func (p *proxy) forwardLabelValuesToPrometheus(c *gin.Context, labelName string, matchers []string) {
	upstreamURL, err := url.Parse(p.cfg.PrometheusURL)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "bad prometheus URL"})
		return
	}
	upstreamURL.Path = strings.TrimRight(upstreamURL.Path, "/") + "/api/v1/label/" + url.PathEscape(labelName) + "/values"

	params := url.Values{}
	for k, vs := range c.Request.URL.Query() {
		if k == "match[]" {
			continue
		}
		params[k] = vs
	}
	for _, m := range matchers {
		params.Add("match[]", m)
	}
	upstreamURL.RawQuery = params.Encode()

	p.doProxy(c, upstreamURL.String(), http.MethodGet, nil)
}

func (p *proxy) forwardMetadataToPrometheus(c *gin.Context, metric string) {
	upstreamURL, err := url.Parse(p.cfg.PrometheusURL)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "bad prometheus URL"})
		return
	}
	upstreamURL.Path = strings.TrimRight(upstreamURL.Path, "/") + "/api/v1/metadata"

	params := url.Values{}
	for k, vs := range c.Request.URL.Query() {
		if k == "metric" {
			continue
		}
		params[k] = vs
	}
	if metric != "" {
		params.Set("metric", metric)
	}
	upstreamURL.RawQuery = params.Encode()

	p.doProxy(c, upstreamURL.String(), http.MethodGet, nil)
}

func (p *proxy) doProxy(c *gin.Context, targetURL string, method string, body io.Reader) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), proxyTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, targetURL, body)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "build upstream request: " + err.Error()})
		return
	}
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: proxyTimeout}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("prombridge proxy: upstream %s error: %v", targetURL, err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "upstream prometheus unreachable"})
		return
	}
	defer resp.Body.Close()

	// Stream response back to Grafana
	c.Status(resp.StatusCode)
	for key, vals := range resp.Header {
		for _, v := range vals {
			c.Header(key, v)
		}
	}
	_, _ = io.Copy(c.Writer, resp.Body)
}
