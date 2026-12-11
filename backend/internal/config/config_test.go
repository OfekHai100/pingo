package config

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestMustLoadStoresRollupLocation(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	path := writeConfigForTest(t, "Asia/Jerusalem")
	cfg := MustLoad(path)

	if cfg.Rollup.Location == nil {
		t.Fatal("expected rollup location to be loaded")
	}
	if got := cfg.Rollup.Location.String(); got != "Asia/Jerusalem" {
		t.Fatalf("rollup location = %q, want Asia/Jerusalem", got)
	}
}

func TestMustLoadDefaultsServerToLoopback(t *testing.T) {
	t.Setenv("PINGER_SERVER_ADDR", "")
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	cfg := MustLoad(writeConfigForTest(t, "Asia/Jerusalem"))

	if cfg.Server.Addr != "127.0.0.1:8080" {
		t.Fatalf("server addr = %q, want loopback-only default", cfg.Server.Addr)
	}
}

func TestMustLoadUsesServerAddrEnvironmentOverride(t *testing.T) {
	t.Setenv("PINGER_SERVER_ADDR", ":8080")
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	cfg := MustLoad(writeConfigForTest(t, "Asia/Jerusalem"))

	if cfg.Server.Addr != ":8080" {
		t.Fatalf("server addr = %q, want environment override", cfg.Server.Addr)
	}
}

func TestMustLoadPanicsOnInvalidRollupTimezone(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	path := writeConfigForTest(t, "Invalid/Timezone")
	expectMustLoadPanic(t, path, "invalid rollup timezone")
}

func TestMustLoadPanicsOnInvalidPingInterval(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
ping:
  interval_seconds: -1
rollup:
  timezone: "Asia/Jerusalem"
`)
	expectMustLoadPanic(t, path, "invalid ping interval")
}

func TestMustLoadPanicsOnEmptyJWTSecret(t *testing.T) {
	t.Setenv("PINGER_JWT_SECRET", "")
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	path := writeConfigTextForTest(t, `server:
  jwt_secret: ""
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
rollup:
  timezone: "Asia/Jerusalem"
`)
	expectMustLoadPanic(t, path, "empty jwt secret")
}

func TestMustLoadAppliesPingThresholdDefaultsAndLegacyWindowSize(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
ping:
  window_size: 7
rollup:
  timezone: "Asia/Jerusalem"
`)
	cfg := MustLoad(path)

	if cfg.Ping.Thresholds.WindowSize != 7 {
		t.Fatalf("threshold window_size = %d, want legacy window_size 7", cfg.Ping.Thresholds.WindowSize)
	}
	if cfg.Ping.WindowSize != 7 {
		t.Fatalf("legacy window_size mirror = %d, want 7", cfg.Ping.WindowSize)
	}
	if cfg.Ping.Thresholds.LossPct != 10 {
		t.Fatalf("loss_pct = %v, want 10", cfg.Ping.Thresholds.LossPct)
	}
	if cfg.Ping.Thresholds.JitterMs != 100 {
		t.Fatalf("jitter_ms = %v, want 100", cfg.Ping.Thresholds.JitterMs)
	}
}

func TestMustLoadUsesNestedThresholdWindowSizeOverLegacy(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
ping:
  window_size: 7
  thresholds:
    window_size: 20
rollup:
  timezone: "Asia/Jerusalem"
`)
	cfg := MustLoad(path)

	if cfg.Ping.Thresholds.WindowSize != 20 {
		t.Fatalf("threshold window_size = %d, want 20", cfg.Ping.Thresholds.WindowSize)
	}
	if cfg.Ping.WindowSize != 20 {
		t.Fatalf("legacy window_size mirror = %d, want 20", cfg.Ping.WindowSize)
	}
}

func TestMustLoadAdaptiveDefaultsDisabled(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	cfg := MustLoad(writeConfigForTest(t, "Asia/Jerusalem"))
	a := cfg.Ping.Adaptive
	if a.Enabled {
		t.Fatal("adaptive intervals must be disabled by default")
	}
	if a.TargetBusyFraction != 0.40 || a.SpawnOverheadMs == nil || *a.SpawnOverheadMs != 25 {
		t.Fatalf("unexpected adaptive defaults: %+v", a)
	}
	if cfg.Rollup.PingHistoryRetentionDays != 30 {
		t.Fatalf("default ping history retention = %d, want 30", cfg.Rollup.PingHistoryRetentionDays)
	}
	if cfg.Rollup.PingHistoryEstimatedRowBytes != 200 {
		t.Fatalf(
			"default ping history row estimate = %d, want 200",
			cfg.Rollup.PingHistoryEstimatedRowBytes,
		)
	}
	if cfg.Rollup.PingHistoryMinRetentionDays != 7 {
		t.Fatalf(
			"default minimum ping history retention = %d, want 7",
			cfg.Rollup.PingHistoryMinRetentionDays,
		)
	}
	if cfg.Rollup.PingHistoryDownThinAfterHours != 24 {
		t.Fatalf(
			"default down-thin-after hours = %d, want 24",
			cfg.Rollup.PingHistoryDownThinAfterHours,
		)
	}
	if cfg.Rollup.AppDataBudgetGB != 0 {
		t.Fatalf("default app data budget = %d, want disabled", cfg.Rollup.AppDataBudgetGB)
	}
}

func TestMustLoadRejectsStorageReserveAtOrAboveBudget(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
rollup:
  timezone: "Asia/Jerusalem"
  app_data_budget_gb: 8
  non_history_reserve_gb: 8
`)
	expectMustLoadPanic(t, path, "invalid storage budget")
}

func TestMustLoadAdaptiveAllowsExplicitZeroSpawnOverhead(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
ping:
  adaptive:
    enabled: true
    spawn_overhead_ms: 0
rollup:
  timezone: "Asia/Jerusalem"
`)
	cfg := MustLoad(path)
	if cfg.Ping.Adaptive.SpawnOverheadMs == nil || *cfg.Ping.Adaptive.SpawnOverheadMs != 0 {
		t.Fatalf("spawn_overhead_ms = %v, want explicit zero", cfg.Ping.Adaptive.SpawnOverheadMs)
	}
}

func TestMustLoadRejectsInvalidAdaptiveBounds(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
ping:
  adaptive:
    up_min_seconds: 60
    up_max_seconds: 30
rollup:
  timezone: "Asia/Jerusalem"
`)
	expectMustLoadPanic(t, path, "invalid adaptive bounds")
}

func TestMustLoadPanicsOnInvalidPingOverrideIP(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")

	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
ping:
  overrides:
    "not-an-ip": { jitter_ms: 200 }
rollup:
  timezone: "Asia/Jerusalem"
`)
	expectMustLoadPanic(t, path, "invalid ping override ip")
}

func TestMustLoadAppliesAlertsCallbackURLEnv(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	t.Setenv("PINGER_ALERTS_CALLBACK_URL", "https://alerts.example.test/status")

	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
rollup:
  timezone: "Asia/Jerusalem"
alerts:
  callback_url: ""
`)
	cfg := MustLoad(path)

	if cfg.Alerts.CallbackURL != "https://alerts.example.test/status" {
		t.Fatalf("alerts callback url = %q, want env override", cfg.Alerts.CallbackURL)
	}
}

func TestMustLoadAppliesPrometheusIntegrationEnv(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	t.Setenv("PINGER_PROMETHEUS_URL", "http://prometheus.example.test:9090")
	t.Setenv("PINGER_GRAFANA_URL", "http://grafana.example.test:3000/grafana")
	t.Setenv("PINGER_GRAFANA_KEY", "grafana-secret")
	t.Setenv("PINGER_PROMETHEUS_REMOTE_READ_TOKEN", "remote-secret")

	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
prometheus:
  enable: true
  path: "/metrics"
  url: "http://127.0.0.1:9090"
  grafana_url: ""
  grafana_key: ""
  remote_read_token: ""
rollup:
  timezone: "Asia/Jerusalem"
`)
	cfg := MustLoad(path)

	if cfg.Prometheus.URL != "http://prometheus.example.test:9090" {
		t.Fatalf("prometheus url = %q", cfg.Prometheus.URL)
	}
	if cfg.Prometheus.GrafanaURL != "http://grafana.example.test:3000/grafana" {
		t.Fatalf("grafana url = %q", cfg.Prometheus.GrafanaURL)
	}
	if cfg.Prometheus.GrafanaKey != "grafana-secret" {
		t.Fatalf("grafana key = %q", cfg.Prometheus.GrafanaKey)
	}
	if cfg.Prometheus.RemoteReadToken != "remote-secret" {
		t.Fatalf("remote read token = %q", cfg.Prometheus.RemoteReadToken)
	}
}

func TestMustLoadUsesGrafanaServiceKeyFallbackEnv(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	t.Setenv("PINGER_GRAFANA_KEY", "")
	t.Setenv("GRAFANA_SERVICE_KEY", "shared-grafana-secret")

	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
rollup:
  timezone: "Asia/Jerusalem"
`)
	cfg := MustLoad(path)

	if cfg.Prometheus.GrafanaKey != "shared-grafana-secret" {
		t.Fatalf("grafana key = %q, want shared-grafana-secret", cfg.Prometheus.GrafanaKey)
	}
}

func writeConfigForTest(t *testing.T, timezone string) string {
	t.Helper()

	return writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
rollup:
  timezone: "`+timezone+`"
`)
}

func writeConfigTextForTest(t *testing.T, text string) string {
	t.Helper()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func expectMustLoadPanic(t *testing.T, path, label string) {
	t.Helper()

	defer func() {
		if recover() == nil {
			t.Fatalf("expected MustLoad to panic on %s", label)
		}
	}()

	_ = MustLoad(path)
}

// ── CapQualityByStatus resolution ────────────────────────────────────────────

func TestEffectiveCapQualityByStatusNilDefaultsTrue(t *testing.T) {
	t.Parallel()
	th := PingThresholds{} // CapQualityByStatus is nil — omitted
	if !th.EffectiveCapQualityByStatus() {
		t.Error("nil (omitted) should default to true")
	}
}

func TestEffectiveCapQualityByStatusExplicitTrue(t *testing.T) {
	t.Parallel()
	v := true
	th := PingThresholds{CapQualityByStatus: &v}
	if !th.EffectiveCapQualityByStatus() {
		t.Error("explicit true should return true")
	}
}

func TestEffectiveCapQualityByStatusExplicitFalse(t *testing.T) {
	t.Parallel()
	v := false
	th := PingThresholds{CapQualityByStatus: &v}
	if th.EffectiveCapQualityByStatus() {
		t.Error("explicit false should return false, got true")
	}
}

// ── WithOverride ──────────────────────────────────────────────────────────────

func TestWithOverrideCapQualityByStatusFalseOverridesTrue(t *testing.T) {
	t.Parallel()
	trueVal, falseVal := true, false
	result := PingThresholds{CapQualityByStatus: &trueVal}.
		WithOverride(PingThresholdOverride{CapQualityByStatus: &falseVal})
	if result.EffectiveCapQualityByStatus() {
		t.Error("override false should produce effective false")
	}
}

func TestWithOverrideCapQualityByStatusTrueOverridesFalse(t *testing.T) {
	t.Parallel()
	falseVal, trueVal := false, true
	result := PingThresholds{CapQualityByStatus: &falseVal}.
		WithOverride(PingThresholdOverride{CapQualityByStatus: &trueVal})
	if !result.EffectiveCapQualityByStatus() {
		t.Error("override true should produce effective true")
	}
}

func TestWithOverrideCapQualityByStatusAbsentPreservesBase(t *testing.T) {
	t.Parallel()
	trueVal := true
	result := PingThresholds{CapQualityByStatus: &trueVal}.
		WithOverride(PingThresholdOverride{})
	if !result.EffectiveCapQualityByStatus() {
		t.Error("absent per-target override should preserve base value")
	}
}

func TestWithOverrideCapQualityByStatusAbsentNilPreservesDefault(t *testing.T) {
	t.Parallel()
	// nil base + absent override → still defaults to true
	result := PingThresholds{}.WithOverride(PingThresholdOverride{})
	if !result.EffectiveCapQualityByStatus() {
		t.Error("nil base with absent override should still default to true")
	}
}

// ── YAML decoding ─────────────────────────────────────────────────────────────

func TestYAMLCapQualityByStatusOmittedDecodesNil(t *testing.T) {
	t.Parallel()
	var th PingThresholds
	if err := yaml.Unmarshal([]byte(`loss_pct: 10`), &th); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if th.CapQualityByStatus != nil {
		t.Errorf("omitted key should decode as nil, got *%v", *th.CapQualityByStatus)
	}
	if !th.EffectiveCapQualityByStatus() {
		t.Error("nil after decode should still default to true")
	}
}

func TestYAMLCapQualityByStatusExplicitFalseDecodes(t *testing.T) {
	t.Parallel()
	var th PingThresholds
	if err := yaml.Unmarshal([]byte(`cap_quality_by_status: false`), &th); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if th.CapQualityByStatus == nil {
		t.Fatal("explicit false should decode as non-nil pointer")
	}
	if *th.CapQualityByStatus {
		t.Error("decoded value should be false")
	}
	if th.EffectiveCapQualityByStatus() {
		t.Error("effective value for explicit false should be false")
	}
}

func TestYAMLCapQualityByStatusExplicitTrueDecodes(t *testing.T) {
	t.Parallel()
	var th PingThresholds
	if err := yaml.Unmarshal([]byte(`cap_quality_by_status: true`), &th); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if th.CapQualityByStatus == nil || !*th.CapQualityByStatus {
		t.Error("explicit true should decode as non-nil *true")
	}
}

// TestMustLoadOmittedCapQualityDefaultsTrue verifies end-to-end that a config
// file without cap_quality_by_status resolves to the intended default of true.
func TestMustLoadOmittedCapQualityDefaultsTrue(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
rollup:
  timezone: "Asia/Jerusalem"
`)
	cfg := MustLoad(path)
	if !cfg.Ping.Thresholds.EffectiveCapQualityByStatus() {
		t.Error("omitted cap_quality_by_status should default to true end-to-end")
	}
}

// TestMustLoadExplicitFalseCapQualityPreserved verifies that an explicit false
// survives MustLoad without being coerced to the default.
func TestMustLoadExplicitFalseCapQualityPreserved(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
ping:
  thresholds:
    cap_quality_by_status: false
rollup:
  timezone: "Asia/Jerusalem"
`)
	cfg := MustLoad(path)
	if cfg.Ping.Thresholds.EffectiveCapQualityByStatus() {
		t.Error("explicit false in YAML should not be coerced to true")
	}
}

// ── Hard-DOWN thresholds: nil (unset) vs explicit 0 (disabled) ────────────────
//
// DownAfterConsecutiveFailures/DownAfterNoSuccessSeconds are *int, mirroring
// CapQualityByStatus, so that an explicit 0 in YAML (documented as "disable
// this hard-DOWN criterion") is distinguishable from an omitted key (apply
// the default of 3 / 30).

func TestEffectiveDownAfterConsecutiveFailuresNilResolvesZero(t *testing.T) {
	t.Parallel()
	th := PingThresholds{} // DownAfterConsecutiveFailures is nil — never defaulted
	if got := th.EffectiveDownAfterConsecutiveFailures(); got != 0 {
		t.Errorf("nil should resolve to 0, got %d", got)
	}
}

func TestEffectiveDownAfterConsecutiveFailuresExplicitZero(t *testing.T) {
	t.Parallel()
	zero := 0
	th := PingThresholds{DownAfterConsecutiveFailures: &zero}
	if got := th.EffectiveDownAfterConsecutiveFailures(); got != 0 {
		t.Errorf("explicit 0 should resolve to 0, got %d", got)
	}
}

func TestEffectiveDownAfterNoSuccessSecondsNilResolvesZero(t *testing.T) {
	t.Parallel()
	th := PingThresholds{}
	if got := th.EffectiveDownAfterNoSuccessSeconds(); got != 0 {
		t.Errorf("nil should resolve to 0, got %d", got)
	}
}

func TestEffectiveDownAfterNoSuccessSecondsExplicitZero(t *testing.T) {
	t.Parallel()
	zero := 0
	th := PingThresholds{DownAfterNoSuccessSeconds: &zero}
	if got := th.EffectiveDownAfterNoSuccessSeconds(); got != 0 {
		t.Errorf("explicit 0 should resolve to 0, got %d", got)
	}
}

func TestWithOverrideDownAfterNoSuccessSecondsExplicitZeroDisables(t *testing.T) {
	t.Parallel()
	base30, override0 := 30, 0
	result := PingThresholds{DownAfterNoSuccessSeconds: &base30}.
		WithOverride(PingThresholdOverride{DownAfterNoSuccessSeconds: &override0})
	if got := result.EffectiveDownAfterNoSuccessSeconds(); got != 0 {
		t.Errorf("per-target override of explicit 0 should disable the timeout, got %d", got)
	}
}

func TestWithOverrideDownAfterNoSuccessSecondsAbsentPreservesBase(t *testing.T) {
	t.Parallel()
	base30 := 30
	result := PingThresholds{DownAfterNoSuccessSeconds: &base30}.
		WithOverride(PingThresholdOverride{})
	if got := result.EffectiveDownAfterNoSuccessSeconds(); got != 30 {
		t.Errorf("absent per-target override should preserve base value, got %d", got)
	}
}

func TestYAMLDownAfterNoSuccessSecondsOmittedDecodesNil(t *testing.T) {
	t.Parallel()
	var th PingThresholds
	if err := yaml.Unmarshal([]byte(`loss_pct: 10`), &th); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if th.DownAfterNoSuccessSeconds != nil {
		t.Errorf("omitted key should decode as nil, got *%d", *th.DownAfterNoSuccessSeconds)
	}
}

func TestYAMLDownAfterNoSuccessSecondsExplicitZeroDecodes(t *testing.T) {
	t.Parallel()
	var th PingThresholds
	if err := yaml.Unmarshal([]byte(`down_after_no_success_seconds: 0`), &th); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if th.DownAfterNoSuccessSeconds == nil {
		t.Fatal("explicit 0 should decode as a non-nil pointer, not be dropped as a zero value")
	}
	if *th.DownAfterNoSuccessSeconds != 0 {
		t.Errorf("decoded value should be 0, got %d", *th.DownAfterNoSuccessSeconds)
	}
}

// TestMustLoadOmittedHardDownThresholdsDefaultToThreeAndThirty verifies the
// end-to-end default path is unchanged: an omitted key still yields 3 / 30.
func TestMustLoadOmittedHardDownThresholdsDefaultToThreeAndThirty(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
rollup:
  timezone: "Asia/Jerusalem"
`)
	cfg := MustLoad(path)
	if got := cfg.Ping.Thresholds.EffectiveDownAfterConsecutiveFailures(); got != 3 {
		t.Errorf("omitted down_after_consecutive_failures should default to 3, got %d", got)
	}
	if got := cfg.Ping.Thresholds.EffectiveDownAfterNoSuccessSeconds(); got != 30 {
		t.Errorf("omitted down_after_no_success_seconds should default to 30, got %d", got)
	}
}

// TestMustLoadExplicitZeroHardDownThresholdsPreserved is the end-to-end
// regression test for the documented "set both to 0 to disable hard DOWN
// detection" behavior (see sched/state.go Thresholds doc comment). Before the
// *int change, applyPingThresholdDefaults treated explicit 0 identically to
// "unset" and silently forced 3 / 30, so this config had no observable effect
// — contradicting its own documentation.
func TestMustLoadExplicitZeroHardDownThresholdsPreserved(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
ping:
  thresholds:
    down_after_consecutive_failures: 0
    down_after_no_success_seconds: 0
rollup:
  timezone: "Asia/Jerusalem"
`)
	cfg := MustLoad(path)
	if got := cfg.Ping.Thresholds.EffectiveDownAfterConsecutiveFailures(); got != 0 {
		t.Errorf("explicit down_after_consecutive_failures=0 should be preserved, got %d (was coerced to default)", got)
	}
	if got := cfg.Ping.Thresholds.EffectiveDownAfterNoSuccessSeconds(); got != 0 {
		t.Errorf("explicit down_after_no_success_seconds=0 should be preserved, got %d (was coerced to default)", got)
	}
}

// ── envInt ──────────────────────────────────────────────────────────────────

func TestEnvIntReturnsZeroWhenUnset(t *testing.T) {
	if got := envInt("PINGER_TEST_ENV_INT_DOES_NOT_EXIST"); got != 0 {
		t.Errorf("envInt for an unset variable = %d, want 0", got)
	}
}

func TestEnvIntParsesValidInteger(t *testing.T) {
	t.Setenv("PINGER_TEST_ENV_INT_VALID", "42")
	if got := envInt("PINGER_TEST_ENV_INT_VALID"); got != 42 {
		t.Errorf("envInt = %d, want 42", got)
	}
}

// TestEnvIntLogsWarningOnMalformedValue is the regression test: a typo like
// PINGER_DB_MAX_CONNS=1O0 must not silently fall back to the YAML/default
// value with no trace of the mistake. envInt must log a warning naming the
// variable and its malformed value, while still returning 0 so the existing
// fallback-to-configured-value behavior at every call site is unchanged.
func TestEnvIntLogsWarningOnMalformedValue(t *testing.T) {
	t.Setenv("PINGER_TEST_ENV_INT_MALFORMED", "1O0")

	var buf bytes.Buffer
	orig := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(orig) })

	got := envInt("PINGER_TEST_ENV_INT_MALFORMED")
	if got != 0 {
		t.Errorf("envInt for a malformed value = %d, want 0 (fallback must be preserved)", got)
	}

	logged := buf.String()
	if !strings.Contains(logged, "PINGER_TEST_ENV_INT_MALFORMED") || !strings.Contains(logged, "1O0") {
		t.Errorf("expected a warning naming the variable and its malformed value, got: %q", logged)
	}
}

// ── report.enabled resolution ────────────────────────────────────────────────

func TestReportEffectiveEnabledOmittedTrue(t *testing.T) {
	t.Parallel()
	var r ReportConfig
	if !r.EffectiveEnabled() {
		t.Error("omitted report.enabled should resolve to enabled (true)")
	}
}

func TestReportEffectiveEnabledExplicitFalse(t *testing.T) {
	t.Parallel()
	v := false
	r := ReportConfig{Enabled: &v}
	if r.EffectiveEnabled() {
		t.Error("explicit report.enabled=false should resolve to disabled")
	}
}

func TestReportEffectiveEnabledExplicitTrue(t *testing.T) {
	t.Parallel()
	v := true
	r := ReportConfig{Enabled: &v}
	if !r.EffectiveEnabled() {
		t.Error("explicit report.enabled=true should resolve to enabled")
	}
}

// ── parseDockerMemSizeMB ──────────────────────────────────────────────────────

func TestParseDockerMemSizeMB(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw    string
		wantMB int
		wantOK bool
	}{
		{"1536m", 1536, true},
		{"1.5g", 1536, true},
		{"768m", 768, true},
		{"2g", 2048, true},
		{"1073741824b", 1024, true},
		{"1073741824", 1024, true}, // bare number = bytes, per docker semantics
		{"1k", 0, true},            // rounds down to 0 MB; valid parse, tiny value
		{"", 0, false},
		{"garbage", 0, false},
		{"-5m", 0, false},
		{"0m", 0, false},
	}
	for _, tc := range cases {
		mb, ok := parseDockerMemSizeMB(tc.raw)
		if ok != tc.wantOK {
			t.Errorf("parseDockerMemSizeMB(%q) ok = %v, want %v", tc.raw, ok, tc.wantOK)
			continue
		}
		if ok && mb != tc.wantMB {
			t.Errorf("parseDockerMemSizeMB(%q) = %dMB, want %dMB", tc.raw, mb, tc.wantMB)
		}
	}
}

// ── WorkMemBudgetMB ────────────────────────────────────────────────────────────

func TestWorkMemBudgetMB(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name               string
		postgresMemLimitMB int
		workerCount        int
		want               int
	}{
		{"compose default", 1536, 2, (1536 - 256) / (2 * 4)},
		{"k8s 512Mi limit", 512, 2, (512 - 256) / (2 * 4)},
		{"single worker", 768, 1, (768 - 256) / (1 * 4)},
		{"zero worker count floors to 1", 768, 0, (768 - 256) / (1 * 4)},
	}
	for _, tc := range cases {
		if got := WorkMemBudgetMB(tc.postgresMemLimitMB, tc.workerCount); got != tc.want {
			t.Errorf("%s: WorkMemBudgetMB(%d, %d) = %d, want %d", tc.name, tc.postgresMemLimitMB, tc.workerCount, got, tc.want)
		}
	}
}

// ── end-to-end work_mem budget derivation via MustLoad ───────────────────────

func TestMustLoadPostgresMemLimitEnvOverridesYAML(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	t.Setenv("POSTGRES_MEM_LIMIT", "1536m")
	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
  postgres_mem_limit_mb: 999
rollup:
  timezone: "Asia/Jerusalem"
`)
	cfg := MustLoad(path)
	if cfg.DB.PostgresMemLimitMB != 1536 {
		t.Errorf("POSTGRES_MEM_LIMIT env should override db.postgres_mem_limit_mb yaml value: got %d, want 1536", cfg.DB.PostgresMemLimitMB)
	}
}

func TestMustLoadPostgresMemLimitFallsBackToYAMLWhenEnvUnset(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	t.Setenv("POSTGRES_MEM_LIMIT", "")
	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
  postgres_mem_limit_mb: 900
rollup:
  timezone: "Asia/Jerusalem"
`)
	cfg := MustLoad(path)
	if cfg.DB.PostgresMemLimitMB != 900 {
		t.Errorf("expected yaml db.postgres_mem_limit_mb=900 to be used, got %d", cfg.DB.PostgresMemLimitMB)
	}
}

func TestMustLoadPostgresMemLimitDefaultsTo512(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	t.Setenv("POSTGRES_MEM_LIMIT", "")
	cfg := MustLoad(writeConfigForTest(t, "Asia/Jerusalem"))
	if cfg.DB.PostgresMemLimitMB != 512 {
		t.Errorf("expected conservative 512MB default, got %d", cfg.DB.PostgresMemLimitMB)
	}
}

func TestMustLoadWorkMemAutoDerivesFromBudgetCappedAt64(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	t.Setenv("POSTGRES_MEM_LIMIT", "")
	// budget = (2048-256)/(2*4) = 224, auto should cap at 64.
	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
  postgres_mem_limit_mb: 2048
rollup:
  timezone: "Asia/Jerusalem"
report:
  worker_count: 2
`)
	cfg := MustLoad(path)
	if cfg.Report.WorkMemMB != 64 {
		t.Errorf("auto work_mem_mb should cap at 64, got %d", cfg.Report.WorkMemMB)
	}
}

func TestMustLoadWorkMemAutoDerivesFromBudgetBelow64(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	t.Setenv("POSTGRES_MEM_LIMIT", "")
	// k8s-like: budget = (512-256)/(2*4) = 32.
	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
  postgres_mem_limit_mb: 512
rollup:
  timezone: "Asia/Jerusalem"
report:
  worker_count: 2
`)
	cfg := MustLoad(path)
	if cfg.Report.WorkMemMB != 32 {
		t.Errorf("auto work_mem_mb should equal the derived budget when below 64, got %d", cfg.Report.WorkMemMB)
	}
}

func TestMustLoadWorkMemExplicitWithinBudgetSurvives(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	t.Setenv("POSTGRES_MEM_LIMIT", "")
	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
  postgres_mem_limit_mb: 2048
rollup:
  timezone: "Asia/Jerusalem"
report:
  worker_count: 2
  work_mem_mb: 100
`)
	cfg := MustLoad(path)
	if cfg.Report.WorkMemMB != 100 {
		t.Errorf("explicit work_mem_mb within budget should survive unchanged, got %d", cfg.Report.WorkMemMB)
	}
}

func TestMustLoadWorkMemExplicitExceedingBudgetPanics(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	t.Setenv("POSTGRES_MEM_LIMIT", "")
	// budget = (512-256)/(2*4) = 32; 200 exceeds it.
	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
  postgres_mem_limit_mb: 512
rollup:
  timezone: "Asia/Jerusalem"
report:
  worker_count: 2
  work_mem_mb: 200
`)
	expectMustLoadPanic(t, path, "work_mem_mb exceeding derived budget")
}

func TestMustLoadWorkMemBudgetBelow16Panics(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	t.Setenv("POSTGRES_MEM_LIMIT", "")
	// budget = (512-256)/(8*4) = 8, below the 16MB supported minimum.
	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
  postgres_mem_limit_mb: 512
rollup:
  timezone: "Asia/Jerusalem"
report:
  worker_count: 8
`)
	expectMustLoadPanic(t, path, "work_mem budget below 16MB minimum")
}

func TestMustLoadReportDisabledSkipsWorkMemBudgetValidation(t *testing.T) {
	t.Setenv("PINGER_ROLLUP_TIMEZONE", "")
	t.Setenv("POSTGRES_MEM_LIMIT", "")
	// Same budget-starving worker_count as the panic test above, but
	// report.enabled=false must skip derivation/validation entirely.
	path := writeConfigTextForTest(t, `server:
  jwt_secret: "test-secret"
db:
  dsn: "postgres://user:pass@localhost:5432/testdb?sslmode=disable"
  postgres_mem_limit_mb: 512
rollup:
  timezone: "Asia/Jerusalem"
report:
  enabled: false
  worker_count: 8
`)
	cfg := MustLoad(path)
	if cfg.Report.EffectiveEnabled() {
		t.Fatal("expected report.enabled=false to be preserved")
	}
	if cfg.Report.WorkMemMB != 0 {
		t.Errorf("disabled report subsystem should leave work_mem_mb untouched (0), got %d", cfg.Report.WorkMemMB)
	}
}
