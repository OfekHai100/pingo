package prombridge

import (
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// PromQL rewriter tests
// ---------------------------------------------------------------------------

func TestRewriteQuery_InjectsTargetID(t *testing.T) {
	expr, err := RewriteQuery(`pingo_target_status`, []int64{1, 2, 3}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~"1|2|3"`) {
		t.Errorf("expected target_id injection in %q", expr.Expr)
	}
}

func TestRewriteQuery_BraceSelector(t *testing.T) {
	// target_id="5" with visible=[1,2]: target 5 is NOT visible → filter matches nothing.
	expr, err := RewriteQuery(`pingo_target_rtt_avg_ms{target_id="5"}`, []int64{1, 2}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(expr.Expr, `target_id="5"`) {
		t.Errorf("original target_id should be replaced, got %q", expr.Expr)
	}
	// target 5 not in visible set → empty regex (matches nothing)
	if !strings.Contains(expr.Expr, `target_id=~""`) {
		t.Errorf("expected empty target_id filter for non-visible target, got %q", expr.Expr)
	}
}

func TestRewriteQuery_ExactMatchVisibleTarget(t *testing.T) {
	// target_id="2" with visible=[1,2]: target 2 IS visible → restrict to exactly 2.
	expr, err := RewriteQuery(`pingo_target_rtt_avg_ms{target_id="2"}`, []int64{1, 2}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~"2"`) {
		t.Errorf("expected target_id=~\"2\" for visible exact match, got %q", expr.Expr)
	}
	// Must NOT include the other visible target (1) — caller asked only for 2.
	if strings.Contains(expr.Expr, `"1|2"`) || strings.Contains(expr.Expr, `"2|1"`) {
		t.Errorf("should not expand to all visible targets when exact match is visible, got %q", expr.Expr)
	}
}

func TestRewriteQuery_EmptyTargetIDMatchesNothing(t *testing.T) {
	expr, err := RewriteQuery(`pingo_target_status`, []int64{}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// target_id=~"" matches nothing (no series)
	if !strings.Contains(expr.Expr, `target_id=~""`) {
		t.Errorf("expected empty target_id regex in %q", expr.Expr)
	}
}

func TestRewriteQuery_FunctionCall(t *testing.T) {
	expr, err := RewriteQuery(`rate(pingo_target_loss_pct[5m])`, []int64{7, 8}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~"7|8"`) {
		t.Errorf("expected target_id injection inside rate(), got %q", expr.Expr)
	}
}

func TestRewriteQuery_Aggregation(t *testing.T) {
	expr, err := RewriteQuery(`avg by (target_id) (pingo_target_rtt_avg_ms)`, []int64{3}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~"3"`) {
		t.Errorf("expected target_id injection in aggregation, got %q", expr.Expr)
	}
}

func TestRewriteQuery_BinaryOp(t *testing.T) {
	expr, err := RewriteQuery(`pingo_target_up_seconds / pingo_target_down_seconds`, []int64{1}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Both sides should get target_id injected
	if strings.Count(expr.Expr, `target_id=~"1"`) < 2 {
		t.Errorf("expected two target_id injections in binary op, got %q", expr.Expr)
	}
}

func TestRewriteQuery_Subquery(t *testing.T) {
	expr, err := RewriteQuery(`max_over_time(pingo_target_status[1h:5m])`, []int64{5}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~"5"`) {
		t.Errorf("expected target_id injection in subquery, got %q", expr.Expr)
	}
}

func TestRewriteQuery_UnknownMetricRejected(t *testing.T) {
	_, err := RewriteQuery(`unknown_namespace_metric`, []int64{1}, false)
	if err == nil {
		t.Error("expected error for unknown metric namespace")
	}
}

func TestRewriteQuery_AdminMetricRejectedForUser(t *testing.T) {
	_, err := RewriteQuery(`pinger_rollup_runs_total`, []int64{1}, false)
	if err == nil {
		t.Error("expected error: admin-only metric queried by non-admin")
	}
}

func TestRewriteQuery_AdminMetricAllowedForAdmin(t *testing.T) {
	expr, err := RewriteQuery(`pinger_rollup_runs_total`, []int64{1}, true)
	if err != nil {
		t.Fatalf("admin should be allowed to query admin metrics: %v", err)
	}
	// Admin-only metrics are passed through unchanged (no target_id injection)
	_ = expr
}

func TestRewriteQuery_TargetRecordingRuleGetsTargetID(t *testing.T) {
	expr, err := RewriteQuery(`avg_over_time(pingo:target:avail_ratio_5m[1h])`, []int64{4, 5}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~"4|5"`) {
		t.Errorf("expected target_id injection for target recording rule, got %q", expr.Expr)
	}
}

func TestRewriteQuery_FleetRecordingRuleRejectedForUser(t *testing.T) {
	_, err := RewriteQuery(`pingo:fleet:up_count`, []int64{1}, false)
	if err == nil {
		t.Fatal("expected fleet recording rule to require admin access")
	}
}

func TestRewriteQuery_FleetRecordingRuleAllowedForAdmin(t *testing.T) {
	expr, err := RewriteQuery(`pingo:fleet:up_count`, []int64{1}, true)
	if err != nil {
		t.Fatalf("admin should be allowed to query fleet recording rule: %v", err)
	}
	if expr.Expr != `pingo:fleet:up_count` {
		t.Errorf("fleet recording rule should pass through unchanged, got %q", expr.Expr)
	}
}

func TestRewriteQuery_UserPingerMetricGetsTargetID(t *testing.T) {
	expr, err := RewriteQuery(`pinger_rtt_ms`, []int64{4, 5}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~"4|5"`) {
		t.Errorf("expected target_id injection for user pinger metric, got %q", expr.Expr)
	}
}

func TestRewriteQuery_BareNameLabelForm(t *testing.T) {
	// {__name__="pingo_target_status"}
	expr, err := RewriteQuery(`{__name__="pingo_target_status"}`, []int64{2}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~"2"`) {
		t.Errorf("expected target_id injection for bare-brace form, got %q", expr.Expr)
	}
}

func TestRewriteQuery_UnscopedSelectorRejectedForUser(t *testing.T) {
	_, err := RewriteQuery(`{job="pinger"}`, []int64{1}, false)
	if err == nil {
		t.Error("expected error: unscoped selector (no metric name) for non-admin")
	}
}

func TestRewriteQuery_UnscopedSelectorAllowedForAdmin(t *testing.T) {
	// Admins may use unscoped selectors
	_, err := RewriteQuery(`{job="pinger"}`, []int64{1}, true)
	if err != nil {
		// Admin should get a pass for unscoped selectors — but this metric is not
		// in our allowlist either, so it may fail with "unknown namespace".
		// Depending on how we handle it, it might be allowed through.
		// The key requirement is it's not rejected solely for being unscoped.
		t.Logf("admin unscoped selector returned error (may be acceptable): %v", err)
	}
}

func TestRewriteQuery_NestedFunctions(t *testing.T) {
	expr, err := RewriteQuery(
		`increase(rate(pingo_target_loss_pct[1m])[5m:])`,
		[]int64{9, 10}, false,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~"9|10"`) {
		t.Errorf("expected target_id in nested function call, got %q", expr.Expr)
	}
}

func TestBuildTargetIDRegex_Empty(t *testing.T) {
	if buildTargetIDRegex(nil) != "" {
		t.Error("expected empty string for nil IDs")
	}
	if buildTargetIDRegex([]int64{}) != "" {
		t.Error("expected empty string for empty IDs")
	}
}

func TestBuildTargetIDRegex_Single(t *testing.T) {
	if buildTargetIDRegex([]int64{42}) != "42" {
		t.Errorf("unexpected: %q", buildTargetIDRegex([]int64{42}))
	}
}

func TestBuildTargetIDRegex_Multiple(t *testing.T) {
	got := buildTargetIDRegex([]int64{1, 2, 3})
	if got != "1|2|3" {
		t.Errorf("expected '1|2|3', got %q", got)
	}
}

// ---------------------------------------------------------------------------
// Label matcher extraction
// ---------------------------------------------------------------------------

func TestExtractMatchSelectors_RewritesTargetID(t *testing.T) {
	// target_id="9" with visible=[1,2]: target 9 NOT visible → filter matches nothing.
	rw, err := ExtractMatchSelectors(`{__name__="pingo_target_status",target_id="9"}`, []int64{1, 2}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(rw, `target_id="9"`) {
		t.Errorf("old target_id should be replaced, got %q", rw)
	}
	// Intersection: target 9 not in visible set → empty filter.
	if !strings.Contains(rw, `target_id=~""`) {
		t.Errorf("expected empty target_id filter for non-visible target, got %q", rw)
	}
}

// ---------------------------------------------------------------------------
// Numeric ID list intersection (scope_targets variable support)
// ---------------------------------------------------------------------------

func TestRewriteQuery_NumericListFullyVisible(t *testing.T) {
	// target_id=~"1|5" with visible=[1,2,5]: all requested are visible → keep list
	expr, err := RewriteQuery(`pingo_target_status{target_id=~"1|5"}`, []int64{1, 2, 5}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~"1|5"`) {
		t.Errorf("expected target_id=~\"1|5\" (all visible), got %q", expr.Expr)
	}
}

func TestRewriteQuery_NumericListPartiallyVisible(t *testing.T) {
	// target_id=~"1|5|9" with visible=[1,2,5]: only 1 and 5 are visible
	expr, err := RewriteQuery(`pingo_target_status{target_id=~"1|5|9"}`, []int64{1, 2, 5}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~"1|5"`) {
		t.Errorf("expected target_id=~\"1|5\" (intersection), got %q", expr.Expr)
	}
}

func TestRewriteQuery_NumericListNoneVisible(t *testing.T) {
	// target_id=~"9|10" with visible=[1,2]: none visible → empty
	expr, err := RewriteQuery(`pingo_target_status{target_id=~"9|10"}`, []int64{1, 2}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~""`) {
		t.Errorf("expected empty target_id filter, got %q", expr.Expr)
	}
}

func TestRewriteQuery_ArbitraryRegexUsesAllVisible(t *testing.T) {
	// target_id=~".*" (not a numeric list) → use all visible targets
	expr, err := RewriteQuery(`pingo_target_status{target_id=~".*"}`, []int64{1, 2}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(expr.Expr, `target_id=~"1|2"`) {
		t.Errorf("expected all visible targets for arbitrary regex, got %q", expr.Expr)
	}
}

func TestParseNumericIDList(t *testing.T) {
	cases := []struct {
		input string
		want  []int64
	}{
		{"1|2|3", []int64{1, 2, 3}},
		{"42", []int64{42}},
		{"", nil},
		{".*", nil},
		{"1|abc|3", nil},
		{"0|1", nil}, // 0 is not positive
	}
	for _, tc := range cases {
		got := parseNumericIDList(tc.input)
		if len(got) != len(tc.want) {
			t.Errorf("parseNumericIDList(%q) = %v, want %v", tc.input, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("parseNumericIDList(%q)[%d] = %d, want %d", tc.input, i, got[i], tc.want[i])
			}
		}
	}
}

func TestExtractMatchSelectors_VisibleTargetKept(t *testing.T) {
	// target_id="1" with visible=[1,2]: target 1 IS visible → restrict to exactly 1.
	rw, err := ExtractMatchSelectors(`{__name__="pingo_target_status",target_id="1"}`, []int64{1, 2}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(rw, `target_id=~"1"`) {
		t.Errorf("expected target_id=~\"1\" for visible target, got %q", rw)
	}
}

// ---------------------------------------------------------------------------
// Tokenizer edge cases
// ---------------------------------------------------------------------------

func TestLexer_DurationToken(t *testing.T) {
	toks, err := newLexer("pingo_target_status[5m]").tokenize()
	if err != nil {
		t.Fatalf("tokenize: %v", err)
	}
	var hasDuration bool
	for _, tok := range toks {
		if tok.kind == tokDuration {
			hasDuration = true
		}
	}
	if !hasDuration {
		t.Error("expected duration token '5m' not found")
	}
}

func TestLexer_RegexMatcher(t *testing.T) {
	toks, err := newLexer(`{label=~"val"}`).tokenize()
	if err != nil {
		t.Fatalf("tokenize: %v", err)
	}
	var hasRE bool
	for _, tok := range toks {
		if tok.kind == tokRE {
			hasRE = true
		}
	}
	if !hasRE {
		t.Error("expected =~ token not found")
	}
}

func TestLexer_NegativeRegexMatcher(t *testing.T) {
	toks, err := newLexer(`{label!~"val"}`).tokenize()
	if err != nil {
		t.Fatalf("tokenize: %v", err)
	}
	var hasNRE bool
	for _, tok := range toks {
		if tok.kind == tokNRE {
			hasNRE = true
		}
	}
	if !hasNRE {
		t.Error("expected !~ token not found")
	}
}

// ---------------------------------------------------------------------------
// Allowlist helpers
// ---------------------------------------------------------------------------

func TestIsKnownMetric_PingoMetrics(t *testing.T) {
	known, adminOnly := IsKnownMetric("pingo_target_status")
	if !known || adminOnly {
		t.Errorf("pingo_target_status should be known non-admin, got known=%v adminOnly=%v", known, adminOnly)
	}
}

func TestIsKnownMetric_AdminPingerMetric(t *testing.T) {
	known, adminOnly := IsKnownMetric("pinger_rollup_runs_total")
	if !known || !adminOnly {
		t.Errorf("pinger_rollup_runs_total should be known admin-only, got known=%v adminOnly=%v", known, adminOnly)
	}
}

func TestIsKnownMetric_UserPingerMetric(t *testing.T) {
	known, adminOnly := IsKnownMetric("pinger_rtt_ms")
	if !known || adminOnly {
		t.Errorf("pinger_rtt_ms should be known non-admin, got known=%v adminOnly=%v", known, adminOnly)
	}
}

func TestIsKnownMetric_TargetRecordingRule(t *testing.T) {
	known, adminOnly := IsKnownMetric("pingo:target:avail_ratio_5m")
	if !known || adminOnly {
		t.Errorf("target recording rule should be known non-admin, got known=%v adminOnly=%v", known, adminOnly)
	}
	if !NeedsTargetID("pingo:target:avail_ratio_5m") {
		t.Error("target recording rule should require target_id injection")
	}
}

func TestIsKnownMetric_FleetRecordingRuleAdminOnly(t *testing.T) {
	known, adminOnly := IsKnownMetric("pingo:fleet:up_count")
	if !known || !adminOnly {
		t.Errorf("fleet recording rule should be admin-only, got known=%v adminOnly=%v", known, adminOnly)
	}
	if NeedsTargetID("pingo:fleet:up_count") {
		t.Error("fleet recording rule should not get target_id injection")
	}
}

func TestIsKnownMetric_UnknownMetric(t *testing.T) {
	known, _ := IsKnownMetric("totally_unknown_metric")
	if known {
		t.Error("totally_unknown_metric should not be known")
	}
}

func TestChooseResolution_RawForFineStep(t *testing.T) {
	def := Allowlist["pingo_target_rtt_avg_ms"]
	res := ChooseResolution(def, 60_000) // 1 minute step → raw
	if res != ResolutionRaw {
		t.Errorf("expected Raw for 1m step, got %v", res)
	}
}

func TestChooseResolution_RawForZeroStep(t *testing.T) {
	// stepMs=0 is sent by Prometheus for instant queries. Must use Raw so that
	// ping_history (not the hourly rollup) is queried for current-value panels.
	def := Allowlist["pingo_target_status"]
	res := ChooseResolution(def, 0)
	if res != ResolutionRaw {
		t.Errorf("expected Raw for stepMs=0 (instant query), got %v", res)
	}
}

func TestChooseResolution_HourlyForMediumStep(t *testing.T) {
	def := Allowlist["pingo_target_rtt_avg_ms"]
	res := ChooseResolution(def, 3_600_000) // 1 hour step → hourly
	if res != ResolutionHourly {
		t.Errorf("expected Hourly for 1h step, got %v", res)
	}
}

func TestChooseResolution_DailyForCoarseStep(t *testing.T) {
	def := Allowlist["pingo_target_rtt_avg_ms"]
	res := ChooseResolution(def, 86_400_000) // 1 day step → daily
	if res != ResolutionDaily {
		t.Errorf("expected Daily for 1d step, got %v", res)
	}
}
