package config

import (
	"fmt"
	"log"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"gopkg.in/yaml.v3"
)

type Config struct {
	Server      ServerConfig      `yaml:"server" validate:"required"`
	DB          DBConfig          `yaml:"db" validate:"required"`
	Ping        PingConfig        `yaml:"ping" validate:"required"`
	Prometheus  PromConfig        `yaml:"prometheus" validate:"required"`
	Rollup      RollupConfig      `yaml:"rollup" validate:"required"`
	Alerts      AlertsConfig      `yaml:"alerts"`
	Report      ReportConfig      `yaml:"report"`
	Resource    ResourceConfig    `yaml:"resource"`
	Logs        LogsConfig        `yaml:"logs"`
	HostNetwork HostNetworkConfig `yaml:"host_network"`

	// FallbackTargets is probed by the scheduler only when Postgres is
	// unreachable at boot and no on-disk target cache exists (see
	// DBConfig.TargetsCachePath). Ignored entirely once a real target list
	// is available.
	FallbackTargets []FallbackTargetConfig `yaml:"fallback_targets" validate:"dive"`

	// FilePath is the path from which this config was loaded. Not marshalled.
	FilePath string `yaml:"-"`

	// DockerComposeEnvPath is the path to the .env file read by docker-compose.
	// When set, the admin storage page can display and update Docker volume
	// host paths (PGDATA_HOST_PATH, PROMDATA_HOST_PATH, GRAFANADATA_HOST_PATH).
	// Relative to the config file directory. Example: "../deploy/.env"
	DockerComposeEnvPath string `yaml:"docker_compose_env_path"`
}

// ResourceConfig governs host-adaptive self-tuning: when enabled, a background
// governor sizes worker concurrency, GOMEMLIMIT, GOMAXPROCS, burst, and the
// storage budget to a share of the machine's disk/RAM/CPU. Off by default; when
// on, the static ping.workers / rollup.app_data_budget_gb act as ceilings.
// See docs/resource-auto-tuning-plan.md.
type ResourceConfig struct {
	Enabled             bool               `yaml:"enabled"`
	DataPath            string             `yaml:"data_path"`
	PollIntervalSeconds int                `yaml:"poll_interval_seconds" validate:"gte=0"`
	Disk                ResourceDiskConfig `yaml:"disk"`
	RAM                 ResourceRAMConfig  `yaml:"ram"`
	CPU                 ResourceCPUConfig  `yaml:"cpu"`
	DB                  ResourceDBConfig   `yaml:"db"`
	Floors              ResourceFloors     `yaml:"floors"`
	MinViable           ResourceMinViable  `yaml:"min_viable"`
}

type ResourceDiskConfig struct {
	ShareOfTotal     float64 `yaml:"share_of_total" validate:"gte=0,lte=1"`
	ShareOfAvailable float64 `yaml:"share_of_available" validate:"gte=0,lte=1"`
	MarginGB         int     `yaml:"margin_gb" validate:"gte=0"`
	FloorMB          int     `yaml:"floor_mb" validate:"gte=0"`
}

type ResourceRAMConfig struct {
	ShareOfTotal       float64 `yaml:"share_of_total" validate:"gte=0,lte=1"`
	ShareOfAvailable   float64 `yaml:"share_of_available" validate:"gte=0,lte=1"`
	MarginMB           int     `yaml:"margin_mb" validate:"gte=0"`
	CapMB              int     `yaml:"cap_mb" validate:"gte=1"`
	GomemlimitFraction float64 `yaml:"gomemlimit_fraction" validate:"gte=0,lte=1"`
	PerWorkerMB        int     `yaml:"per_worker_mb" validate:"gte=1"`
	WorkerRAMShare     float64 `yaml:"worker_ram_share" validate:"gte=0,lte=1"`
	CriticalMarginMB   int     `yaml:"critical_margin_mb" validate:"gte=0"`
}

type ResourceCPUConfig struct {
	WorkersPerCPU      int     `yaml:"workers_per_cpu" validate:"gte=1"`
	GomaxprocsFraction float64 `yaml:"gomaxprocs_fraction" validate:"gte=0,lte=1"`
}

// ResourceDBConfig tunes the host-derived DB connection pool sizing. The pool is
// sized once at boot (pgx pools cannot be resized after construction); db.max_conns
// is the ceiling and these knobs shape how the effective size scales with the host.
type ResourceDBConfig struct {
	ConnsPerCPU  int     `yaml:"conns_per_cpu" validate:"gte=1"`
	ConnFloor    int     `yaml:"conn_floor" validate:"gte=1"`
	PerConnMB    int     `yaml:"per_conn_mb" validate:"gte=1"`
	ConnRAMShare float64 `yaml:"conn_ram_share" validate:"gte=0,lte=1"`
}

type ResourceFloors struct {
	Workers      int `yaml:"workers" validate:"gte=1"`
	GomemlimitMB int `yaml:"gomemlimit_mb" validate:"gte=1"`
	Burst        int `yaml:"burst" validate:"gte=1"`
}

type ResourceMinViable struct {
	AvailableRAMMB int `yaml:"available_ram_mb" validate:"gte=0"`
	FreeDiskMB     int `yaml:"free_disk_mb" validate:"gte=0"`
}

// ReportConfig controls the async report-job worker pool, artifact storage,
// recurring schedules, retention, and delivery.
type ReportConfig struct {
	// Enabled gates the entire report subsystem: the worker pool, the
	// schedule runner, and the report-create/rerun API. nil (omitted from
	// YAML) means enabled — see EffectiveEnabled. Explicit false stops the
	// worker pool and schedule runner from starting and makes the
	// report-create/rerun API return an explicit "reports disabled" error;
	// already-queued jobs simply remain pending. This is the enable/disable
	// switch — WorkerCount below no longer doubles as one (see its comment).
	Enabled *bool `yaml:"enabled"`
	// WorkerCount is the number of concurrent report workers. An omitted or
	// explicit 0 both default to 2 (applyDefaults cannot tell them apart);
	// use report.enabled=false to disable the subsystem entirely instead of
	// relying on worker_count==0.
	WorkerCount int `yaml:"worker_count"`
	// StoragePath is the directory where artifact files are written.
	// Defaults to "../report-artifacts" (outside the source tree) when empty.
	StoragePath string `yaml:"storage_path"`
	// RetentionDays is how many days completed report artifacts are retained.
	// 0 means keep forever (no automated deletion).  Default 30.
	RetentionDays int `yaml:"retention_days"`
	// AvailabilityTargetPct is the availability goal (percent) each address is
	// judged against in reports (pass/fail). 0 falls back to 99.
	AvailabilityTargetPct float64 `yaml:"availability_target_pct"`
	// WorkMemMB is the per-report-transaction Postgres work_mem budget (SET
	// LOCAL), replacing the old connection-level SET work_mem='2GB'. 0 (the
	// default) means auto: min(WorkMemBudgetMB(...), 64). An explicit value
	// must be in [16,256] and must not exceed the derived budget — MustLoad
	// hard-fails config load otherwise. See WorkMemBudgetMB.
	WorkMemMB int `yaml:"work_mem_mb" validate:"omitempty,gte=16,lte=256"`
	// Delivery holds optional notification adapter settings.
	// Adapters are disabled when their fields are empty; credentials are
	// never written to logs.
	Delivery DeliveryConfig `yaml:"delivery"`
}

// EffectiveEnabled resolves the report subsystem's enable/disable switch.
// nil (omitted from YAML) means enabled; only an explicit false disables it.
func (r ReportConfig) EffectiveEnabled() bool {
	if r.Enabled == nil {
		return true
	}
	return *r.Enabled
}

// DeliveryConfig holds optional delivery adapter settings for scheduled reports.
// All credential fields are intentionally excluded from log output.
type DeliveryConfig struct {
	// WebhookURL is the endpoint to POST a job-completion notification to.
	// Disabled when empty.
	WebhookURL string `yaml:"webhook_url"`
}

type ServerConfig struct {
	Addr          string `yaml:"addr" validate:"required"`
	JWTSecret     string `yaml:"jwt_secret" validate:"required"`
	WSWriteBuffer int    `yaml:"ws_write_buffer" validate:"gte=1"`
	WSReadBuffer  int    `yaml:"ws_read_buffer" validate:"gte=1"`
}

type DBConfig struct {
	DSN                      string `yaml:"dsn" validate:"required"`
	MaxConns                 int    `yaml:"max_conns" validate:"gte=1,lte=4096"`
	MinConns                 int    `yaml:"min_conns" validate:"gte=0,ltefield=MaxConns"`
	MaxConnLifetimeMinutes   int    `yaml:"max_conn_lifetime_minutes" validate:"gte=1"`
	MaxConnIdleTimeMinutes   int    `yaml:"max_conn_idle_time_minutes" validate:"gte=1"`
	HealthCheckPeriodMinutes int    `yaml:"health_check_period_minutes" validate:"gte=1"`
	// PostgresMemLimitMB is the memory ceiling of the Postgres server this
	// backend talks to, in MB. It is the single source of truth for the
	// report.work_mem_mb budget derivation (see WorkMemBudgetMB). Resolution
	// order at load time: the POSTGRES_MEM_LIMIT env var (the same docker
	// size string, e.g. "1536m"/"1.5g", that deploy/postgres-mem-limit.ps1
	// exports for the compose Postgres container) takes precedence over this
	// YAML value, which takes precedence over a conservative 512 default.
	// On Kubernetes this is pinned in backend.yaml next to postgres.yaml's
	// memory limit (parity-checklist pair). On Windows prod, Postgres is a
	// native install with no cgroup — set this to match whatever the host's
	// Postgres is actually tuned for.
	PostgresMemLimitMB int `yaml:"postgres_mem_limit_mb" validate:"gte=1"`

	// ── Partition-compaction disk-space gate (mem-reduction-plan.md Step 1) ──
	// VolumeCapacityGB is the deploy-sized capacity of the volume/PVC backing
	// pgdata — the *inner* bound the gate's arithmetic checks against (compose/
	// Windows: sized to the host budget; k8s: the PVC size). 0 disables the
	// arithmetic gate (and therefore compaction — see the "neither configured"
	// rule in the plan).
	VolumeCapacityGB int `yaml:"volume_capacity_gb" validate:"gte=0"`
	// HostFreeSpacePath is the drive/directory holding the Docker VHDX or
	// pgdata bind mount, measured live via GetDiskFreeSpaceEx immediately
	// before each partition compaction (compose/Windows only — the *outer*,
	// real-time bound; the VHDX can grow during the rewrite). Empty disables
	// this live check (and therefore compaction on this target).
	HostFreeSpacePath string `yaml:"host_free_space_path"`
	// VolumeStatURL is the k8s-only equivalent of HostFreeSpacePath: the
	// separate volstat Deployment's URL (mounts the PVC read-only so its
	// failure can never affect PostgreSQL availability). Empty disables the
	// live check (and therefore compaction) on k8s.
	VolumeStatURL string `yaml:"volume_stat_url" validate:"omitempty,url"`
	// TempFileLimitMB mirrors the deployed Postgres server's temp_file_limit
	// (MB) — set via -c temp_file_limit on the compose/k8s Postgres
	// container, not read from Postgres itself. Used only to size the
	// partition-compaction disk-space gate's Required headroom
	// (report.worker_count × this — a report's temp files can appear mid-
	// rewrite and would otherwise be invisible to the gate's arithmetic). 0
	// omits this margin term.
	TempFileLimitMB int `yaml:"temp_file_limit_mb" validate:"gte=0"`

	// ── Degraded-mode target fallback (Postgres unreachable at boot) ──
	// TargetsCachePath is where the last successfully-fetched target list is
	// mirrored to disk, so a fresh boot with no DB connection still has a
	// recent target list to probe. Empty disables the on-disk cache
	// entirely (e.g. when no writable/persistent volume is available) —
	// FallbackTargets below is then the only degraded-mode source.
	TargetsCachePath string `yaml:"targets_cache_path"`
}

// FallbackTargetConfig is one statically-configured target used only when
// Postgres is unreachable and no on-disk target cache exists (see
// DBConfig.TargetsCachePath and Config.FallbackTargets). It has no Name
// field beyond logging purposes — device naming/grouping is a
// dashboard/panel concept that only exists in Postgres.
type FallbackTargetConfig struct {
	IP   string `yaml:"ip" validate:"required,ip"`
	Name string `yaml:"name"`
}

type PingConfig struct {
	IntervalSeconds           int                              `yaml:"interval_seconds" validate:"gte=1,lte=86400"`
	IntervalUpSeconds         int                              `yaml:"interval_up_seconds" validate:"gte=0,lte=86400"`
	IntervalFlickeringSeconds int                              `yaml:"interval_flickering_seconds" validate:"gte=0,lte=86400"`
	IntervalDownMinSeconds    int                              `yaml:"interval_down_min_seconds" validate:"gte=0,lte=86400"`
	IntervalDownMaxSeconds    int                              `yaml:"interval_down_max_seconds" validate:"gte=0,lte=86400"`
	Adaptive                  AdaptiveConfig                   `yaml:"adaptive"`
	TimeoutMs                 int                              `yaml:"timeout_ms" validate:"gte=1,lte=60000"`
	Burst                     int                              `yaml:"burst" validate:"gte=1,lte=100"`
	BurstDown                 int                              `yaml:"burst_down" validate:"gte=0,lte=100"`
	Workers                   int                              `yaml:"workers" validate:"gte=1,lte=10000"`
	Per24RateLimit            int                              `yaml:"per24_rate_limit" validate:"gte=1,lte=10000"`
	WindowSize                int                              `yaml:"window_size" validate:"omitempty,gte=1,lte=1000"` // legacy; ping.thresholds.window_size wins when set
	Thresholds                PingThresholds                   `yaml:"thresholds"`
	Overrides                 map[string]PingThresholdOverride `yaml:"overrides" validate:"dive,keys,ip,endkeys"`
	// IcmpNative is the mem-reduction-plan.md Step 7 kill switch: nil
	// (omitted) or true uses native IcmpSendEcho for IPv4-literal targets
	// (with an exec ping.exe fallback + circuit breaker); explicit false
	// forces exec-only, bypassing the native path and its breaker entirely.
	IcmpNative *bool `yaml:"icmp_native"`
}

// EffectiveICMPNative resolves the native-ICMP kill switch. nil (omitted)
// defaults to true (native enabled); only an explicit false disables it.
func (p PingConfig) EffectiveICMPNative() bool {
	if p.IcmpNative == nil {
		return true
	}
	return *p.IcmpNative
}

type AdaptiveConfig struct {
	Enabled               bool     `yaml:"enabled"`
	TargetBusyFraction    float64  `yaml:"target_busy_fraction" validate:"gt=0,lte=1"`
	SpawnOverheadMs       *float64 `yaml:"spawn_overhead_ms" validate:"required,gte=0,lte=60000"`
	UpRTTEstimateMs       *float64 `yaml:"up_rtt_estimate_ms" validate:"required,gte=0,lte=60000"`
	FlickTimeoutFraction  *float64 `yaml:"flick_timeout_fraction" validate:"required,gte=0,lte=1"`
	FlickFleetFraction    *float64 `yaml:"flick_fleet_fraction" validate:"required,gte=0,lte=1"`
	MaxSpawnRate          float64  `yaml:"max_spawn_rate" validate:"gt=0"`
	UpMinSeconds          int      `yaml:"up_min_seconds" validate:"gte=1,lte=86400"`
	UpMaxSeconds          int      `yaml:"up_max_seconds" validate:"gte=1,lte=86400"`
	FlickMinSeconds       int      `yaml:"flick_min_seconds" validate:"gte=1,lte=86400"`
	DownMinFloorSeconds   int      `yaml:"down_min_floor_seconds" validate:"gte=1,lte=86400"`
	DownMaxFloorSeconds   int      `yaml:"down_max_floor_seconds" validate:"gte=1,lte=86400"`
	DownMaxCeilingSeconds int      `yaml:"down_max_ceiling_seconds" validate:"gte=1,lte=86400"`
}

type EffectiveIntervals struct {
	UpSec      int `json:"up_seconds"`
	FlickSec   int `json:"flickering_seconds"`
	DownMinSec int `json:"down_min_seconds"`
	DownMaxSec int `json:"down_max_seconds"`
}

type AdaptiveCeilings struct {
	Up         bool `json:"up"`
	Flickering bool `json:"flickering"`
	Down       bool `json:"down"`
}

type PingThresholds struct {
	LossPct               float64 `yaml:"loss_pct" validate:"gt=0,lte=100"`
	BadLossPct            float64 `yaml:"bad_loss_pct" validate:"gt=0,lte=100"`
	JitterMs              float64 `yaml:"jitter_ms" validate:"gt=0"`
	BadJitterMs           float64 `yaml:"bad_jitter_ms" validate:"gt=0"`
	SuccessPct            float64 `yaml:"success_pct" validate:"gt=0,lte=100"`
	LatencyDriftPct       float64 `yaml:"latency_drift_pct" validate:"gt=0"`
	BadLatencyDriftPct    float64 `yaml:"bad_latency_drift_pct" validate:"gt=0"`
	WindowSize            int     `yaml:"window_size" validate:"gte=1,lte=1000"`
	StreakUpToFlick       int     `yaml:"streak_up_to_flick" validate:"gte=1,lte=1000"`
	StreakFlickToUp       int     `yaml:"streak_flick_to_up" validate:"gte=1,lte=1000"`
	StreakFlickToDown     int     `yaml:"streak_flick_to_down" validate:"gte=1,lte=1000"`
	StreakDownToFlick     int     `yaml:"streak_down_to_flick" validate:"gte=1,lte=1000"`
	QualityDegradeStreak  int     `yaml:"quality_degrade_streak" validate:"gte=1,lte=1000"`
	QualityRecoveryStreak int     `yaml:"quality_recovery_streak" validate:"gte=1,lte=1000"`
	// Hard DOWN detection — independent of the sliding window.
	// A device in UP or FLICKERING moves directly to DOWN when
	// either criterion is met. Pointers so that an explicit 0 (disable this
	// criterion) is distinguishable from "not set in YAML" (apply the
	// default of 3 / 30) — see applyPingThresholdDefaults.
	DownAfterConsecutiveFailures *int `yaml:"down_after_consecutive_failures" validate:"omitempty,gte=0,lte=1000"`
	DownAfterNoSuccessSeconds    *int `yaml:"down_after_no_success_seconds" validate:"omitempty,gte=0"`
	// CapQualityByStatus makes the displayed quality reflect status:
	// DOWN always shows BAD, FLICKERING shows at most DEGRADED.
	// Omitting the field defaults to true; set false to disable.
	CapQualityByStatus *bool `yaml:"cap_quality_by_status"`

	// FlickToUpProbes: consecutive clean probe cycles before FLICKERING → UP (0 → default 3).
	FlickToUpProbes int `yaml:"flick_to_up_probes" validate:"gte=0,lte=1000"`
}

type PingThresholdOverride struct {
	LossPct                      *float64 `yaml:"loss_pct" validate:"omitempty,gt=0,lte=100"`
	BadLossPct                   *float64 `yaml:"bad_loss_pct" validate:"omitempty,gt=0,lte=100"`
	JitterMs                     *float64 `yaml:"jitter_ms" validate:"omitempty,gt=0"`
	BadJitterMs                  *float64 `yaml:"bad_jitter_ms" validate:"omitempty,gt=0"`
	SuccessPct                   *float64 `yaml:"success_pct" validate:"omitempty,gt=0,lte=100"`
	LatencyDriftPct              *float64 `yaml:"latency_drift_pct" validate:"omitempty,gt=0"`
	BadLatencyDriftPct           *float64 `yaml:"bad_latency_drift_pct" validate:"omitempty,gt=0"`
	WindowSize                   *int     `yaml:"window_size" validate:"omitempty,gte=1,lte=1000"`
	StreakUpToFlick              *int     `yaml:"streak_up_to_flick" validate:"omitempty,gte=1,lte=1000"`
	StreakFlickToUp              *int     `yaml:"streak_flick_to_up" validate:"omitempty,gte=1,lte=1000"`
	StreakFlickToDown            *int     `yaml:"streak_flick_to_down" validate:"omitempty,gte=1,lte=1000"`
	StreakDownToFlick            *int     `yaml:"streak_down_to_flick" validate:"omitempty,gte=1,lte=1000"`
	QualityDegradeStreak         *int     `yaml:"quality_degrade_streak" validate:"omitempty,gte=1,lte=1000"`
	QualityRecoveryStreak        *int     `yaml:"quality_recovery_streak" validate:"omitempty,gte=1,lte=1000"`
	DownAfterConsecutiveFailures *int     `yaml:"down_after_consecutive_failures" validate:"omitempty,gte=0,lte=1000"`
	DownAfterNoSuccessSeconds    *int     `yaml:"down_after_no_success_seconds" validate:"omitempty,gte=0"`
	CapQualityByStatus           *bool    `yaml:"cap_quality_by_status"`
	FlickToUpProbes              *int     `yaml:"flick_to_up_probes" validate:"omitempty,gte=0,lte=1000"`
}

type PromConfig struct {
	Enable bool   `yaml:"enable"`
	Path   string `yaml:"path" validate:"required,startswith=/"`
	// URL is the upstream Prometheus address used by the Grafana query proxy
	// and remote-read bridge forwarding. Defaults to http://127.0.0.1:9090.
	// Formerly rollup.prom_url; moved here because it is a Prometheus
	// integration setting, not a rollup setting.
	URL string `yaml:"url" validate:"omitempty,url"`
	// GrafanaKey is the shared secret Grafana must send in X-Grafana-Service-Key
	// when using the permission-aware query proxy. Leave empty to disable
	// service-key validation (for isolated/dev environments only).
	GrafanaKey string `yaml:"grafana_key"`
	// RemoteReadToken is the static bearer token Prometheus must send when calling
	// the /api/internal/remote-read bridge. Leave empty to allow unauthenticated
	// bridge access (dev/isolated-network only).
	RemoteReadToken string `yaml:"remote_read_token"`
	// GrafanaURL is the internal Grafana address used by the backend embed proxy.
	// Example: http://localhost:3001. Leave empty to disable the embed proxy.
	GrafanaURL string `yaml:"grafana_url"`
}

type RollupConfig struct {
	Enable                       bool   `yaml:"enable"`
	RunAt                        string `yaml:"run_at" validate:"required,clock_time"`
	Timezone                     string `yaml:"timezone" validate:"required,timezone"`
	PingHistoryRetentionDays     int    `yaml:"ping_history_retention_days" validate:"gte=1"`
	AppDataBudgetGB              int    `yaml:"app_data_budget_gb" validate:"gte=0"`
	NonHistoryReserveGB          int    `yaml:"non_history_reserve_gb" validate:"gte=0"`
	PingHistoryEstimatedRowBytes int    `yaml:"ping_history_estimated_row_bytes" validate:"gte=1"`
	PingHistoryMinRetentionDays  int    `yaml:"ping_history_min_retention_days" validate:"gte=1"`
	// PingHistoryHardFloorDays is the absolute lowest retention the budget guard
	// will apply when even the soft minimum cannot fit. Drives the most
	// aggressive weekly-partition drop. Must be <= ping_history_min_retention_days.
	PingHistoryHardFloorDays int `yaml:"ping_history_hard_floor_days" validate:"gte=1"`
	// PingHistoryPauseThresholdPct is the share of the raw-history byte budget at
	// which the scheduler pauses ping_history inserts (Prometheus and live status
	// continue). Provides the hard byte-budget guarantee that weekly partition
	// granularity cannot. Writes resume once usage falls a margin below this.
	PingHistoryPauseThresholdPct int `yaml:"ping_history_pause_threshold_pct" validate:"gte=1,lte=100"`
	// PingHistoryDownThinAfterHours controls how aggressively the nightly job
	// collapses sustained-DOWN raw samples. Samples older than this many hours are
	// thinned to ~one DOWN row per target per hour (UP/FLICKERING untouched). This
	// caps the runaway growth of permanently-down targets without losing analytic
	// fidelity: the hourly rollup already records per-hour DOWN time and incident
	// boundaries live in the logs table. Gated by Enable; 0 falls back to 24.
	PingHistoryDownThinAfterHours int `yaml:"ping_history_down_thin_after_hours" validate:"gte=1"`
	// PingHistoryThinAfterHours is the age past which ALL status samples are
	// collapsed to PingHistoryThinBucketMinutes-minute buckets by the nightly job.
	// Hourly rollup tables preserve analytic accuracy beyond this window.
	// Gated by Enable; 0 falls back to 168 (7 days).
	PingHistoryThinAfterHours int `yaml:"ping_history_thin_after_hours" validate:"gte=1"`
	// PingHistoryThinBucketMinutes is the bucket width for the second thinning
	// pass (all statuses). One sample per target per bucket is kept. Default 5.
	PingHistoryThinBucketMinutes int `yaml:"ping_history_thin_bucket_minutes" validate:"gte=1"`
	// CompactionsPerNight caps how many aged ping_history partitions the
	// nightly job VACUUM FULLs in one run (mem-reduction-plan.md Step 1).
	// Default 1 — raise once real WAL/duration numbers exist from dev.
	CompactionsPerNight int            `yaml:"compactions_per_night" validate:"gte=0"`
	Location            *time.Location `yaml:"-"`
}

// AlertsConfig holds the vendor/IT-configured, file-based alert channel.
// Chat and email alert channels are admin-editable at runtime instead (see
// internal/alerts.NotificationSettings, persisted via internal/db's
// alert_notification_settings table), since those are meant to be set up
// self-service by the customer through the UI, not by editing config.yaml.
type AlertsConfig struct {
	CallbackURL string `yaml:"callback_url" validate:"omitempty,url"`
}

// LogsConfig governs the logs-table retention worker (mem-reduction-plan.md
// Step 6), bounding the regrowth Step 0's one-time VACUUM FULL reclaims.
type LogsConfig struct {
	// StatusChangeRetentionDays is how long 'status_change' rows are kept.
	// 0 means keep forever (no automated deletion). User decision: 180.
	StatusChangeRetentionDays int `yaml:"status_change_retention_days" validate:"gte=0"`
	// AuditRetentionDays is how long all other (non-status_change) rows are
	// kept. 0 means keep forever. User decision: 90.
	AuditRetentionDays int `yaml:"audit_retention_days" validate:"gte=0"`
}

// HostNetworkConfig governs the host-network-disconnection monitor
// (internal/hostnet): it distinguishes the monitoring host itself losing its
// default-gateway/domain connectivity from a genuine "all devices down"
// infrastructure outage. Windows-only (raw OS routing-table/domain-join
// APIs) — a no-op on other deployment targets (k8s/Docker) regardless of
// this config. The gateway/domain-controller addresses are probed with the
// same ping.burst/ping.timeout_ms/ping.thresholds every real device uses
// (see hostnet.Monitor.probeSynthetic) — there is deliberately no separate
// timeout/threshold knob here to keep them from drifting out of sync with
// production device behavior.
type HostNetworkConfig struct {
	// Enabled: nil (omitted from YAML) means enabled — see EffectiveEnabled.
	// Explicit false opts out.
	Enabled                *bool `yaml:"enabled"`
	PollIntervalSeconds    int   `yaml:"poll_interval_seconds" validate:"gte=1,lte=3600"`
	FailureStreakThreshold int   `yaml:"failure_streak_threshold" validate:"gte=1,lte=100"`
	// DomainCheckEnabled additionally checks Active Directory domain
	// controller reachability on domain-joined hosts. No-op on
	// workgroup-joined hosts regardless of this setting (there is no
	// controller to check).
	DomainCheckEnabled bool `yaml:"domain_check_enabled"`
}

// EffectiveEnabled resolves the host-network monitor's enable/disable
// switch. nil (omitted from YAML) means enabled; only an explicit false
// disables it.
func (h HostNetworkConfig) EffectiveEnabled() bool {
	if h.Enabled == nil {
		return true
	}
	return *h.Enabled
}

func (base PingThresholds) WithOverride(override PingThresholdOverride) PingThresholds {
	if override.LossPct != nil {
		base.LossPct = *override.LossPct
	}
	if override.BadLossPct != nil {
		base.BadLossPct = *override.BadLossPct
	}
	if override.JitterMs != nil {
		base.JitterMs = *override.JitterMs
	}
	if override.BadJitterMs != nil {
		base.BadJitterMs = *override.BadJitterMs
	}
	if override.SuccessPct != nil {
		base.SuccessPct = *override.SuccessPct
	}
	if override.LatencyDriftPct != nil {
		base.LatencyDriftPct = *override.LatencyDriftPct
	}
	if override.BadLatencyDriftPct != nil {
		base.BadLatencyDriftPct = *override.BadLatencyDriftPct
	}
	if override.WindowSize != nil {
		base.WindowSize = *override.WindowSize
	}
	if override.StreakUpToFlick != nil {
		base.StreakUpToFlick = *override.StreakUpToFlick
	}
	if override.StreakFlickToUp != nil {
		base.StreakFlickToUp = *override.StreakFlickToUp
	}
	if override.StreakFlickToDown != nil {
		base.StreakFlickToDown = *override.StreakFlickToDown
	}
	if override.StreakDownToFlick != nil {
		base.StreakDownToFlick = *override.StreakDownToFlick
	}
	if override.QualityDegradeStreak != nil {
		base.QualityDegradeStreak = *override.QualityDegradeStreak
	}
	if override.QualityRecoveryStreak != nil {
		base.QualityRecoveryStreak = *override.QualityRecoveryStreak
	}
	if override.DownAfterConsecutiveFailures != nil {
		base.DownAfterConsecutiveFailures = override.DownAfterConsecutiveFailures
	}
	if override.DownAfterNoSuccessSeconds != nil {
		base.DownAfterNoSuccessSeconds = override.DownAfterNoSuccessSeconds
	}
	if override.CapQualityByStatus != nil {
		base.CapQualityByStatus = override.CapQualityByStatus
	}
	if override.FlickToUpProbes != nil {
		base.FlickToUpProbes = *override.FlickToUpProbes
	}
	return base
}

// EffectiveCapQualityByStatus returns the resolved policy value.
// When cap_quality_by_status is omitted from YAML the pointer is nil and the
// method returns the default: true.  An explicit false is preserved.
func (t PingThresholds) EffectiveCapQualityByStatus() bool {
	if t.CapQualityByStatus == nil {
		return true
	}
	return *t.CapQualityByStatus
}

// EffectiveDownAfterConsecutiveFailures resolves the pointer set by
// applyPingThresholdDefaults (default 3) or an explicit per-IP override
// (including an explicit 0, which disables this hard-DOWN criterion). Nil is
// only possible for a PingThresholds built without going through defaults
// (e.g. directly in a test); it resolves to 0 (disabled), matching the
// pre-pointer zero-value behavior.
func (t PingThresholds) EffectiveDownAfterConsecutiveFailures() int {
	if t.DownAfterConsecutiveFailures == nil {
		return 0
	}
	return *t.DownAfterConsecutiveFailures
}

// EffectiveDownAfterNoSuccessSeconds resolves the pointer set by
// applyPingThresholdDefaults (default 30) or an explicit per-IP override
// (including an explicit 0, which disables this hard-DOWN criterion). Nil is
// only possible for a PingThresholds built without going through defaults
// (e.g. directly in a test); it resolves to 0 (disabled), matching the
// pre-pointer zero-value behavior.
func (t PingThresholds) EffectiveDownAfterNoSuccessSeconds() int {
	if t.DownAfterNoSuccessSeconds == nil {
		return 0
	}
	return *t.DownAfterNoSuccessSeconds
}

func MustLoad(path string) *Config {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(fmt.Sprintf("config: failed to read %s: %v", path, err))
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		panic(fmt.Sprintf("config: failed to parse %s: %v", path, err))
	}

	// Apply environment variable overrides
	if addr := os.Getenv("PINGER_SERVER_ADDR"); addr != "" {
		cfg.Server.Addr = addr
	}
	if dsn := os.Getenv("PINGER_DB_DSN"); dsn != "" {
		cfg.DB.DSN = dsn
	}
	if maxConns := envInt("PINGER_DB_MAX_CONNS"); maxConns > 0 {
		cfg.DB.MaxConns = maxConns
	}
	if minConns := envInt("PINGER_DB_MIN_CONNS"); minConns > 0 {
		cfg.DB.MinConns = minConns
	}
	if lifetime := envInt("PINGER_DB_MAX_CONN_LIFETIME_MINUTES"); lifetime > 0 {
		cfg.DB.MaxConnLifetimeMinutes = lifetime
	}
	if idle := envInt("PINGER_DB_MAX_CONN_IDLE_TIME_MINUTES"); idle > 0 {
		cfg.DB.MaxConnIdleTimeMinutes = idle
	}
	if health := envInt("PINGER_DB_HEALTH_CHECK_PERIOD_MINUTES"); health > 0 {
		cfg.DB.HealthCheckPeriodMinutes = health
	}
	if timezone := os.Getenv("PINGER_ROLLUP_TIMEZONE"); timezone != "" {
		cfg.Rollup.Timezone = timezone
	}
	if retentionDays := envInt("PINGER_PING_HISTORY_RETENTION_DAYS"); retentionDays > 0 {
		cfg.Rollup.PingHistoryRetentionDays = retentionDays
	}
	if budgetGB := envInt("PINGER_APP_DATA_BUDGET_GB"); budgetGB > 0 {
		cfg.Rollup.AppDataBudgetGB = budgetGB
	}
	if reserveGB := envInt("PINGER_NON_HISTORY_RESERVE_GB"); reserveGB > 0 {
		cfg.Rollup.NonHistoryReserveGB = reserveGB
	}
	if rowBytes := envInt("PINGER_PING_HISTORY_ESTIMATED_ROW_BYTES"); rowBytes > 0 {
		cfg.Rollup.PingHistoryEstimatedRowBytes = rowBytes
	}
	if minDays := envInt("PINGER_PING_HISTORY_MIN_RETENTION_DAYS"); minDays > 0 {
		cfg.Rollup.PingHistoryMinRetentionDays = minDays
	}
	if hardFloor := envInt("PINGER_PING_HISTORY_HARD_FLOOR_DAYS"); hardFloor > 0 {
		cfg.Rollup.PingHistoryHardFloorDays = hardFloor
	}
	if v := os.Getenv("PINGER_RESOURCE_ENABLED"); v != "" {
		cfg.Resource.Enabled = v == "1" || v == "true" || v == "TRUE"
	}
	if v := os.Getenv("PINGER_RESOURCE_DATA_PATH"); v != "" {
		cfg.Resource.DataPath = v
	}
	if pausePct := envInt("PINGER_PING_HISTORY_PAUSE_THRESHOLD_PCT"); pausePct > 0 {
		cfg.Rollup.PingHistoryPauseThresholdPct = pausePct
	}
	if secret := os.Getenv("PINGER_JWT_SECRET"); secret != "" {
		cfg.Server.JWTSecret = secret
	}
	if callbackURL := os.Getenv("PINGER_ALERTS_CALLBACK_URL"); callbackURL != "" {
		cfg.Alerts.CallbackURL = callbackURL
	}
	if promURL := os.Getenv("PINGER_PROMETHEUS_URL"); promURL != "" {
		cfg.Prometheus.URL = promURL
	}
	if grafanaURL := os.Getenv("PINGER_GRAFANA_URL"); grafanaURL != "" {
		cfg.Prometheus.GrafanaURL = grafanaURL
	}
	if grafanaKey := firstNonEmptyEnv("PINGER_GRAFANA_KEY", "GRAFANA_SERVICE_KEY"); grafanaKey != "" {
		cfg.Prometheus.GrafanaKey = grafanaKey
	}
	if remoteReadToken := firstNonEmptyEnv("PINGER_PROMETHEUS_REMOTE_READ_TOKEN", "PROMETHEUS_REMOTE_READ_TOKEN"); remoteReadToken != "" {
		cfg.Prometheus.RemoteReadToken = remoteReadToken
	}
	// POSTGRES_MEM_LIMIT is the same docker size string (e.g. "1536m", "1.5g")
	// that deploy/postgres-mem-limit.ps1 exports for the compose Postgres
	// container's mem_limit — reading it here keeps the work_mem budget in
	// sync with the container's real limit instead of a hand-copied number.
	if raw := os.Getenv("POSTGRES_MEM_LIMIT"); raw != "" {
		if mb, ok := parseDockerMemSizeMB(raw); ok {
			cfg.DB.PostgresMemLimitMB = mb
		} else {
			log.Printf("config: warning: POSTGRES_MEM_LIMIT=%q is not a valid docker size string (e.g. \"1536m\", \"1.5g\"); ignoring it and using db.postgres_mem_limit_mb/default instead", raw)
		}
	}

	// Set defaults
	if cfg.Server.Addr == "" {
		cfg.Server.Addr = "127.0.0.1:8080"
	}
	if cfg.Ping.IntervalSeconds == 0 {
		cfg.Ping.IntervalSeconds = 10
	}
	if cfg.Ping.TimeoutMs == 0 {
		cfg.Ping.TimeoutMs = 1200
	}
	if cfg.Ping.Burst == 0 {
		cfg.Ping.Burst = 3
	}
	if cfg.Ping.Workers == 0 {
		cfg.Ping.Workers = 256
	}
	if cfg.Ping.Per24RateLimit == 0 {
		cfg.Ping.Per24RateLimit = 64
	}
	applyPingThresholdDefaults(&cfg.Ping)
	if cfg.DB.MaxConns == 0 {
		cfg.DB.MaxConns = clampInt(cfg.Ping.Workers/4, 32, 128)
	}
	if cfg.DB.MinConns == 0 {
		cfg.DB.MinConns = clampInt(cfg.DB.MaxConns/4, 4, 16)
	}
	if cfg.DB.MinConns > cfg.DB.MaxConns {
		cfg.DB.MinConns = cfg.DB.MaxConns
	}
	if cfg.DB.MaxConnLifetimeMinutes == 0 {
		cfg.DB.MaxConnLifetimeMinutes = 30
	}
	if cfg.DB.MaxConnIdleTimeMinutes == 0 {
		cfg.DB.MaxConnIdleTimeMinutes = 5
	}
	if cfg.DB.HealthCheckPeriodMinutes == 0 {
		cfg.DB.HealthCheckPeriodMinutes = 1
	}
	if cfg.DB.PostgresMemLimitMB == 0 {
		cfg.DB.PostgresMemLimitMB = 512
	}
	if cfg.Prometheus.Path == "" {
		cfg.Prometheus.Path = "/metrics"
	}
	// mem-reduction-plan.md Step 5: with WriteBufferPool (ws/ws.go), buffers
	// are shared and checked out only during an active write, so these no
	// longer need to be sized as if permanently held per idle connection.
	// gorilla fragments messages larger than the write buffer across
	// frames — no truncation for large correlated_outage payloads.
	if cfg.Server.WSWriteBuffer == 0 {
		cfg.Server.WSWriteBuffer = 32768
	}
	if cfg.Server.WSReadBuffer == 0 {
		cfg.Server.WSReadBuffer = 4096
	}
	if cfg.Prometheus.URL == "" {
		cfg.Prometheus.URL = "http://127.0.0.1:9090"
	}
	if cfg.Rollup.RunAt == "" {
		cfg.Rollup.RunAt = "02:10"
	}
	if cfg.Rollup.Timezone == "" {
		cfg.Rollup.Timezone = "Asia/Jerusalem"
	}
	if cfg.Rollup.PingHistoryRetentionDays == 0 {
		cfg.Rollup.PingHistoryRetentionDays = 30
	}
	if cfg.Rollup.PingHistoryEstimatedRowBytes == 0 {
		cfg.Rollup.PingHistoryEstimatedRowBytes = 200
	}
	if cfg.Rollup.PingHistoryMinRetentionDays == 0 {
		cfg.Rollup.PingHistoryMinRetentionDays = 7
	}
	if cfg.Rollup.PingHistoryHardFloorDays == 0 {
		cfg.Rollup.PingHistoryHardFloorDays = 1
	}
	if cfg.Rollup.PingHistoryPauseThresholdPct == 0 {
		cfg.Rollup.PingHistoryPauseThresholdPct = 95
	}
	if cfg.Rollup.PingHistoryDownThinAfterHours == 0 {
		cfg.Rollup.PingHistoryDownThinAfterHours = 24
	}
	if cfg.Rollup.PingHistoryThinAfterHours == 0 {
		cfg.Rollup.PingHistoryThinAfterHours = 168
	}
	if cfg.Rollup.PingHistoryThinBucketMinutes == 0 {
		cfg.Rollup.PingHistoryThinBucketMinutes = 5
	}
	if cfg.Rollup.CompactionsPerNight == 0 {
		cfg.Rollup.CompactionsPerNight = 1
	}
	if cfg.Report.WorkerCount == 0 {
		cfg.Report.WorkerCount = 2
	}
	if cfg.Report.StoragePath == "" {
		cfg.Report.StoragePath = "../report-artifacts"
	}
	if cfg.Report.RetentionDays == 0 {
		cfg.Report.RetentionDays = 30
	}
	if cfg.Report.AvailabilityTargetPct <= 0 {
		cfg.Report.AvailabilityTargetPct = 99
	}
	// work_mem budget derivation/validation is skipped entirely when the
	// report subsystem is disabled — no report query ever runs, so there is
	// nothing to budget and no risk of dividing by zero worker_count.
	if cfg.Report.EffectiveEnabled() {
		budget := WorkMemBudgetMB(cfg.DB.PostgresMemLimitMB, cfg.Report.WorkerCount)
		if budget < 16 {
			panic(fmt.Sprintf(
				"config: report.work_mem_mb budget derives to %dMB (below the 16MB supported minimum) "+
					"from db.postgres_mem_limit_mb=%dMB and report.worker_count=%d; "+
					"lower report.worker_count or raise db.postgres_mem_limit_mb (or the POSTGRES_MEM_LIMIT env var)",
				budget, cfg.DB.PostgresMemLimitMB, cfg.Report.WorkerCount,
			))
		}
		if cfg.Report.WorkMemMB == 0 {
			cfg.Report.WorkMemMB = minInt(budget, 64)
		} else if cfg.Report.WorkMemMB > budget {
			panic(fmt.Sprintf(
				"config: report.work_mem_mb=%d exceeds the derived budget of %dMB "+
					"(from db.postgres_mem_limit_mb=%dMB and report.worker_count=%d)",
				cfg.Report.WorkMemMB, budget, cfg.DB.PostgresMemLimitMB, cfg.Report.WorkerCount,
			))
		}
	}
	applyResourceDefaults(&cfg.Resource)
	applyHostNetworkDefaults(&cfg.HostNetwork)

	if err := validateConfig(&cfg); err != nil {
		panic(fmt.Sprintf("config: validation failed: %v", err))
	}
	rollupLocation, err := time.LoadLocation(cfg.Rollup.Timezone)
	if err != nil {
		panic(fmt.Sprintf("config: invalid rollup.timezone %q: %v", cfg.Rollup.Timezone, err))
	}
	cfg.Rollup.Location = rollupLocation
	cfg.FilePath = path

	return &cfg
}

// applyResourceDefaults fills every resource-governor field with a sensible
// default (even when the governor is disabled) so validation always passes.
func applyResourceDefaults(r *ResourceConfig) {
	if r.PollIntervalSeconds == 0 {
		r.PollIntervalSeconds = 60
	}
	if r.Disk.ShareOfTotal == 0 {
		r.Disk.ShareOfTotal = 0.60
	}
	if r.Disk.ShareOfAvailable == 0 {
		r.Disk.ShareOfAvailable = 0.80
	}
	if r.Disk.MarginGB == 0 {
		r.Disk.MarginGB = 5
	}
	if r.Disk.FloorMB == 0 {
		r.Disk.FloorMB = 512
	}
	if r.RAM.ShareOfTotal == 0 {
		r.RAM.ShareOfTotal = 0.50
	}
	if r.RAM.ShareOfAvailable == 0 {
		r.RAM.ShareOfAvailable = 0.80
	}
	if r.RAM.MarginMB == 0 {
		r.RAM.MarginMB = 512
	}
	if r.RAM.CapMB == 0 {
		r.RAM.CapMB = 4096
	}
	if r.RAM.GomemlimitFraction == 0 {
		r.RAM.GomemlimitFraction = 0.85
	}
	if r.RAM.PerWorkerMB == 0 {
		r.RAM.PerWorkerMB = 8
	}
	if r.RAM.WorkerRAMShare == 0 {
		r.RAM.WorkerRAMShare = 0.30
	}
	if r.RAM.CriticalMarginMB == 0 {
		r.RAM.CriticalMarginMB = 256
	}
	if r.CPU.WorkersPerCPU == 0 {
		r.CPU.WorkersPerCPU = 32
	}
	if r.CPU.GomaxprocsFraction == 0 {
		r.CPU.GomaxprocsFraction = 1.0
	}
	if r.DB.ConnsPerCPU == 0 {
		r.DB.ConnsPerCPU = 2
	}
	if r.DB.ConnFloor == 0 {
		r.DB.ConnFloor = 4
	}
	if r.DB.PerConnMB == 0 {
		r.DB.PerConnMB = 12
	}
	if r.DB.ConnRAMShare == 0 {
		r.DB.ConnRAMShare = 0.25
	}
	if r.Floors.Workers == 0 {
		r.Floors.Workers = 1
	}
	if r.Floors.GomemlimitMB == 0 {
		r.Floors.GomemlimitMB = 64
	}
	if r.Floors.Burst == 0 {
		r.Floors.Burst = 1
	}
	if r.MinViable.AvailableRAMMB == 0 {
		r.MinViable.AvailableRAMMB = 96
	}
	if r.MinViable.FreeDiskMB == 0 {
		r.MinViable.FreeDiskMB = 256
	}
}

// applyHostNetworkDefaults fills every host-network field with a sensible
// default (even when disabled) so validation always passes.
func applyHostNetworkDefaults(h *HostNetworkConfig) {
	if h.PollIntervalSeconds == 0 {
		h.PollIntervalSeconds = 30
	}
	if h.FailureStreakThreshold == 0 {
		h.FailureStreakThreshold = 3
	}
}

func validateConfig(cfg *Config) error {
	validate := validator.New()
	if err := validate.RegisterValidation("timezone", validateTimezone); err != nil {
		return err
	}
	if err := validate.RegisterValidation("clock_time", validateClockTime); err != nil {
		return err
	}
	if err := validate.Struct(cfg); err != nil {
		return err
	}
	a := cfg.Ping.Adaptive
	switch {
	case a.UpMinSeconds > a.UpMaxSeconds:
		return fmt.Errorf("ping.adaptive.up_min_seconds must be <= up_max_seconds")
	case a.FlickMinSeconds > a.UpMaxSeconds:
		return fmt.Errorf("ping.adaptive.flick_min_seconds must be <= up_max_seconds")
	case a.DownMinFloorSeconds > a.DownMaxFloorSeconds:
		return fmt.Errorf("ping.adaptive.down_min_floor_seconds must be <= down_max_floor_seconds")
	case a.DownMaxFloorSeconds > a.DownMaxCeilingSeconds:
		return fmt.Errorf("ping.adaptive.down_max_floor_seconds must be <= down_max_ceiling_seconds")
	case cfg.Rollup.PingHistoryMinRetentionDays > cfg.Rollup.PingHistoryRetentionDays:
		return fmt.Errorf("rollup.ping_history_min_retention_days must be <= ping_history_retention_days")
	case cfg.Rollup.PingHistoryHardFloorDays > cfg.Rollup.PingHistoryMinRetentionDays:
		return fmt.Errorf("rollup.ping_history_hard_floor_days must be <= ping_history_min_retention_days")
	case cfg.Rollup.AppDataBudgetGB > 0 &&
		cfg.Rollup.NonHistoryReserveGB >= cfg.Rollup.AppDataBudgetGB:
		return fmt.Errorf("rollup.non_history_reserve_gb must be less than app_data_budget_gb")
	}
	return nil
}

func validateTimezone(fl validator.FieldLevel) bool {
	_, err := time.LoadLocation(fl.Field().String())
	return err == nil
}

func validateClockTime(fl validator.FieldLevel) bool {
	_, err := time.Parse("15:04", fl.Field().String())
	return err == nil
}

func applyPingThresholdDefaults(ping *PingConfig) {
	legacyWindowSize := ping.WindowSize
	if legacyWindowSize == 0 {
		legacyWindowSize = 10
	}

	if ping.Thresholds.LossPct == 0 {
		ping.Thresholds.LossPct = 10
	}
	if ping.Thresholds.BadLossPct == 0 {
		ping.Thresholds.BadLossPct = 50
	}
	if ping.Thresholds.JitterMs == 0 {
		ping.Thresholds.JitterMs = 100
	}
	if ping.Thresholds.BadJitterMs == 0 {
		ping.Thresholds.BadJitterMs = 250
	}
	if ping.Thresholds.SuccessPct == 0 {
		ping.Thresholds.SuccessPct = 80
	}
	if ping.Thresholds.LatencyDriftPct == 0 {
		ping.Thresholds.LatencyDriftPct = 100
	}
	if ping.Thresholds.BadLatencyDriftPct == 0 {
		ping.Thresholds.BadLatencyDriftPct = 300
	}
	if ping.Thresholds.WindowSize == 0 {
		ping.Thresholds.WindowSize = legacyWindowSize
	}
	if ping.Thresholds.StreakUpToFlick == 0 {
		ping.Thresholds.StreakUpToFlick = 3
	}
	if ping.Thresholds.StreakFlickToUp == 0 {
		ping.Thresholds.StreakFlickToUp = 3
	}
	if ping.Thresholds.StreakFlickToDown == 0 {
		ping.Thresholds.StreakFlickToDown = 1
	}
	if ping.Thresholds.StreakDownToFlick == 0 {
		ping.Thresholds.StreakDownToFlick = 2
	}
	if ping.Thresholds.QualityDegradeStreak == 0 {
		ping.Thresholds.QualityDegradeStreak = ping.Thresholds.StreakUpToFlick
	}
	if ping.Thresholds.QualityRecoveryStreak == 0 {
		ping.Thresholds.QualityRecoveryStreak = ping.Thresholds.StreakFlickToUp
	}
	if ping.Thresholds.DownAfterConsecutiveFailures == nil {
		v := 3
		ping.Thresholds.DownAfterConsecutiveFailures = &v
	}
	if ping.Thresholds.DownAfterNoSuccessSeconds == nil {
		v := 30
		ping.Thresholds.DownAfterNoSuccessSeconds = &v
	}
	if ping.Thresholds.FlickToUpProbes == 0 {
		ping.Thresholds.FlickToUpProbes = 3
	}
	// Adaptive probe intervals.  Derive from IntervalSeconds when not explicitly set.
	if ping.IntervalUpSeconds == 0 {
		ping.IntervalUpSeconds = ping.IntervalSeconds
	}
	if ping.IntervalFlickeringSeconds == 0 {
		v := ping.IntervalSeconds / 2
		if v < 1 {
			v = 1
		}
		ping.IntervalFlickeringSeconds = v
	}
	if ping.IntervalDownMinSeconds == 0 {
		v := int(float64(ping.IntervalSeconds) * 0.8)
		if v < 5 {
			v = 5
		}
		ping.IntervalDownMinSeconds = v
	}
	if ping.IntervalDownMaxSeconds == 0 {
		ping.IntervalDownMaxSeconds = ping.IntervalSeconds
	}
	if ping.BurstDown == 0 {
		ping.BurstDown = 1
	}
	applyAdaptiveDefaults(&ping.Adaptive)

	ping.WindowSize = ping.Thresholds.WindowSize
}

func applyAdaptiveDefaults(adaptive *AdaptiveConfig) {
	if adaptive.TargetBusyFraction == 0 {
		adaptive.TargetBusyFraction = 0.40
	}
	if adaptive.SpawnOverheadMs == nil {
		adaptive.SpawnOverheadMs = float64Ptr(25)
	}
	if adaptive.UpRTTEstimateMs == nil {
		adaptive.UpRTTEstimateMs = float64Ptr(20)
	}
	if adaptive.FlickTimeoutFraction == nil {
		adaptive.FlickTimeoutFraction = float64Ptr(0.5)
	}
	if adaptive.FlickFleetFraction == nil {
		adaptive.FlickFleetFraction = float64Ptr(0.15)
	}
	if adaptive.MaxSpawnRate == 0 {
		adaptive.MaxSpawnRate = 400
	}
	if adaptive.UpMinSeconds == 0 {
		adaptive.UpMinSeconds = 20
	}
	if adaptive.UpMaxSeconds == 0 {
		adaptive.UpMaxSeconds = 120
	}
	if adaptive.FlickMinSeconds == 0 {
		adaptive.FlickMinSeconds = 10
	}
	if adaptive.DownMinFloorSeconds == 0 {
		adaptive.DownMinFloorSeconds = 10
	}
	if adaptive.DownMaxFloorSeconds == 0 {
		adaptive.DownMaxFloorSeconds = 60
	}
	if adaptive.DownMaxCeilingSeconds == 0 {
		adaptive.DownMaxCeilingSeconds = 600
	}
}

func StaticEffectiveIntervals(p PingConfig) EffectiveIntervals {
	return EffectiveIntervals{
		UpSec:      p.IntervalUpSeconds,
		FlickSec:   p.IntervalFlickeringSeconds,
		DownMinSec: p.IntervalDownMinSeconds,
		DownMaxSec: p.IntervalDownMaxSeconds,
	}
}

func ComputeAdaptiveIntervals(n int, p PingConfig) EffectiveIntervals {
	if n < 0 {
		n = 0
	}
	applyAdaptiveDefaults(&p.Adaptive)

	workers := p.Workers
	if workers <= 0 {
		workers = 256
	}
	timeoutMs := p.TimeoutMs
	if timeoutMs <= 0 {
		timeoutMs = 1200
	}
	burst := p.Burst
	if burst <= 0 {
		burst = 3
	}
	burstDown := p.BurstDown
	if burstDown <= 0 {
		burstDown = 1
	}

	a := p.Adaptive
	budget := a.TargetBusyFraction * float64(workers)
	timeoutSec := float64(timeoutMs) / 1000
	spawnSec := *a.SpawnOverheadMs / 1000
	upRTTSec := *a.UpRTTEstimateMs / 1000
	costDown := float64(burstDown) * (timeoutSec + spawnSec)
	costUp := float64(burst) * (upRTTSec + spawnSec)
	costFlick := float64(burst) * (*a.FlickTimeoutFraction*timeoutSec + spawnSec)

	meanDown := math.Max(
		float64(a.DownMinFloorSeconds)/0.4,
		float64(n)*costDown/budget,
	)
	downMin := clampInt(
		int(math.Ceil(0.4*meanDown)),
		a.DownMinFloorSeconds,
		a.DownMaxCeilingSeconds,
	)
	downMax := clampInt(
		int(math.Ceil(1.6*meanDown)),
		a.DownMaxFloorSeconds,
		a.DownMaxCeilingSeconds,
	)
	if downMax < downMin {
		downMax = downMin
	}

	rawUp := math.Max(
		math.Max(float64(n)*costUp/budget, float64(n*burst)/a.MaxSpawnRate),
		float64(a.UpMinSeconds),
	)
	up := clampInt(int(math.Ceil(rawUp)), a.UpMinSeconds, a.UpMaxSeconds)

	rawFlick := math.Max(
		*a.FlickFleetFraction*float64(n)*costFlick/(0.5*budget),
		float64(a.FlickMinSeconds),
	)
	flick := clampInt(int(math.Ceil(rawFlick)), a.FlickMinSeconds, up)

	return EffectiveIntervals{
		UpSec:      up,
		FlickSec:   flick,
		DownMinSec: downMin,
		DownMaxSec: downMax,
	}
}

func ComputeAdaptiveCeilings(n int, p PingConfig, effective EffectiveIntervals) AdaptiveCeilings {
	if n <= 0 {
		return AdaptiveCeilings{}
	}
	applyAdaptiveDefaults(&p.Adaptive)

	workers := defaultInt(p.Workers, 256)
	timeoutMs := defaultInt(p.TimeoutMs, 1200)
	burst := defaultInt(p.Burst, 3)
	burstDown := defaultInt(p.BurstDown, 1)
	a := p.Adaptive
	budget := a.TargetBusyFraction * float64(workers)
	timeoutSec := float64(timeoutMs) / 1000
	spawnSec := *a.SpawnOverheadMs / 1000
	costDown := float64(burstDown) * (timeoutSec + spawnSec)
	costUp := float64(burst) * (*a.UpRTTEstimateMs/1000 + spawnSec)
	costFlick := float64(burst) * (*a.FlickTimeoutFraction*timeoutSec + spawnSec)

	rawUp := math.Max(
		math.Max(float64(n)*costUp/budget, float64(n*burst)/a.MaxSpawnRate),
		float64(a.UpMinSeconds),
	)
	rawFlick := math.Max(
		*a.FlickFleetFraction*float64(n)*costFlick/(0.5*budget),
		float64(a.FlickMinSeconds),
	)
	meanDown := (float64(effective.DownMinSec) + float64(effective.DownMaxSec)) / 2

	return AdaptiveCeilings{
		Up:         rawUp > float64(a.UpMaxSeconds),
		Flickering: rawFlick > float64(effective.UpSec),
		Down:       meanDown > 0 && float64(n)*costDown/meanDown > budget+1e-9,
	}
}

func EstimateAdaptiveBusyWorkers(
	upCount, flickeringCount, downCount int,
	p PingConfig,
	effective EffectiveIntervals,
) float64 {
	applyAdaptiveDefaults(&p.Adaptive)
	timeoutMs := defaultInt(p.TimeoutMs, 1200)
	burst := defaultInt(p.Burst, 3)
	burstDown := defaultInt(p.BurstDown, 1)
	a := p.Adaptive

	timeoutSec := float64(timeoutMs) / 1000
	spawnSec := *a.SpawnOverheadMs / 1000
	costUp := float64(burst) * (*a.UpRTTEstimateMs/1000 + spawnSec)
	costFlick := float64(burst) * (*a.FlickTimeoutFraction*timeoutSec + spawnSec)
	costDown := float64(burstDown) * (timeoutSec + spawnSec)
	meanDown := (float64(effective.DownMinSec) + float64(effective.DownMaxSec)) / 2

	busy := 0.0
	if effective.UpSec > 0 {
		busy += float64(upCount) * costUp / float64(effective.UpSec)
	}
	if effective.FlickSec > 0 {
		busy += float64(flickeringCount) * costFlick / float64(effective.FlickSec)
	}
	if meanDown > 0 {
		busy += float64(downCount) * costDown / meanDown
	}
	return busy
}

// ThresholdWarnings returns human-readable warnings about the current threshold
// configuration. Warnings do not prevent startup but should be logged.
func ThresholdWarnings(t PingThresholds, intervalSeconds int) []string {
	var warnings []string

	downAfterConsecutiveFailures := t.EffectiveDownAfterConsecutiveFailures()
	downAfterNoSuccessSeconds := t.EffectiveDownAfterNoSuccessSeconds()

	if t.WindowSize < 5 {
		warnings = append(warnings, fmt.Sprintf(
			"ping.thresholds.window_size=%d is very small; with a sliding (overlapping) window "+
				"a single failed probe cycle contaminates up to %d consecutive window evaluations, "+
				"which can satisfy a streak of %d and cause false FLICKERING transitions. "+
				"Use window_size: 10 for production.",
			t.WindowSize, t.WindowSize, t.StreakUpToFlick,
		))
	}

	if downAfterConsecutiveFailures == 0 && downAfterNoSuccessSeconds == 0 {
		warnings = append(warnings, "no hard DOWN detection configured "+
			"(down_after_consecutive_failures=0 and down_after_no_success_seconds=0); "+
			"a device that goes silent may stay in FLICKERING for a long time before moving to DOWN")
	}

	if t.LossPct >= t.BadLossPct {
		warnings = append(warnings, fmt.Sprintf(
			"ping.thresholds.loss_pct (%.0f) >= bad_loss_pct (%.0f); "+
				"DEGRADED quality threshold must be lower than BAD threshold",
			t.LossPct, t.BadLossPct,
		))
	}

	if t.SuccessPct > 100 || t.SuccessPct <= 0 {
		warnings = append(warnings, fmt.Sprintf(
			"ping.thresholds.success_pct=%.0f is outside the valid range (0,100]",
			t.SuccessPct,
		))
	}

	if t.WindowSize > 0 && intervalSeconds > 0 {
		singlePingSuccessRate := float64(t.WindowSize-1) / float64(t.WindowSize) * 100
		if singlePingSuccessRate < t.SuccessPct {
			warnings = append(warnings, fmt.Sprintf(
				"with window_size=%d, a single failed probe cycle yields %.1f%% success rate, "+
					"which is below success_pct=%.0f%%; one isolated failure will create a bad window. "+
					"Increase window_size or lower success_pct to avoid false positives.",
				t.WindowSize, singlePingSuccessRate, t.SuccessPct,
			))
		}
	}

	if downAfterNoSuccessSeconds > 0 && intervalSeconds > 0 && downAfterNoSuccessSeconds <= intervalSeconds {
		warnings = append(warnings, fmt.Sprintf(
			"ping.thresholds.down_after_no_success_seconds=%d <= the effective UP probe interval (%ds); "+
				"a single lost probe burst can already be \"no success for >= %ds\" on its first occurrence, "+
				"bypassing sliding-window hysteresis. The scheduler floors this at 2x the effective UP interval "+
				"(%ds) at evaluation time, so detection latency is higher than configured — "+
				"raise down_after_no_success_seconds or lower the UP interval to make the configured value authoritative.",
			downAfterNoSuccessSeconds, intervalSeconds, downAfterNoSuccessSeconds, 2*intervalSeconds,
		))
	}

	return warnings
}

// envInt reads an integer override from the named environment variable. An
// unset variable is silently treated as "no override" (returns 0, callers
// keep the YAML/default value), but a variable that IS set to a malformed
// value (e.g. a typo like "1O0") is logged so it doesn't silently fall back
// with no trace of the mistake.
func envInt(name string) int {
	raw := os.Getenv(name)
	if raw == "" {
		return 0
	}

	value, err := strconv.Atoi(raw)
	if err != nil {
		log.Printf("config: warning: environment variable %s=%q is not a valid integer; ignoring it and using the configured/default value", name, raw)
		return 0
	}
	return value
}

func firstNonEmptyEnv(names ...string) string {
	for _, name := range names {
		if value := os.Getenv(name); value != "" {
			return value
		}
	}
	return ""
}

// WorkMemBudgetMB derives the per-worker Postgres work_mem budget from the
// server's memory limit. The x4 multiplier is a conservative allowance for
// sort/hash nodes times (1 + parallel workers); report transactions also set
// max_parallel_workers_per_gather=0 to keep this multiplier honest. The 256MB
// subtraction reserves shared_buffers (128MB default) plus connection/backend
// overhead.
func WorkMemBudgetMB(postgresMemLimitMB, workerCount int) int {
	if workerCount <= 0 {
		workerCount = 1
	}
	return (postgresMemLimitMB - 256) / (workerCount * 4)
}

// parseDockerMemSizeMB parses a docker-style memory size string (e.g.
// "1536m", "1.5g", "1073741824b") into whole megabytes. Returns ok=false for
// anything it cannot confidently parse — callers must not guess on failure.
func parseDockerMemSizeMB(raw string) (mb int, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	unit := s[len(s)-1:]
	var multiplier float64
	numPart := s
	switch strings.ToLower(unit) {
	case "b":
		multiplier = 1.0 / (1024 * 1024)
		numPart = s[:len(s)-1]
	case "k":
		multiplier = 1.0 / 1024
		numPart = s[:len(s)-1]
	case "m":
		multiplier = 1
		numPart = s[:len(s)-1]
	case "g":
		multiplier = 1024
		numPart = s[:len(s)-1]
	default:
		// No unit suffix: docker treats a bare number as bytes.
		multiplier = 1.0 / (1024 * 1024)
	}
	value, err := strconv.ParseFloat(numPart, 64)
	if err != nil || value <= 0 {
		return 0, false
	}
	return int(value * multiplier), true
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func clampInt(value, minValue, maxValue int) int {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}

func defaultInt(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}

func float64Ptr(value float64) *float64 {
	return &value
}
