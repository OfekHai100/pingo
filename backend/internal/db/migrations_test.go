package db

import (
	"strings"
	"testing"
)

// mustReadMigration reads a migration file from the embedded FS or fails the test.
func mustReadMigration(t *testing.T, name string) string {
	t.Helper()
	data, err := migrationsFS.ReadFile("migrations/" + name)
	if err != nil {
		t.Fatalf("migrationsFS.ReadFile(%q): %v", name, err)
	}
	return string(data)
}

func assertContains(t *testing.T, migration, needle string) {
	t.Helper()
	if !strings.Contains(migration, needle) {
		t.Errorf("migration does not contain expected token %q", needle)
	}
}

// TestMigration017PingHistoryEvidence verifies that migration 017 adds the
// nullable evidence columns to ping_history with a quality check constraint.
func TestMigration017PingHistoryEvidence(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "017_ping_history_evidence.sql")

	for _, token := range []string{
		"ping_history",
		"quality",
		"reason_code",
		"threshold_version",
		"eff_loss_pct",
		"eff_bad_loss_pct",
		"eff_jitter_ms",
		"eff_bad_jitter_ms",
		"eff_success_pct",
		"ping_history_quality_check",
		"'GOOD'",
		"'DEGRADED'",
		"'BAD'",
	} {
		assertContains(t, sql, token)
	}
}

// TestMigration018AnalyticsRollupTables verifies that migration 018 creates
// target_hourly_rollup and adds versioned columns to target_daily_rollup while
// leaving the legacy columns untouched.
func TestMigration018AnalyticsRollupTables(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "018_analytics_rollup_tables.sql")

	// target_hourly_rollup must be created with required columns.
	for _, token := range []string{
		"CREATE TABLE IF NOT EXISTS target_hourly_rollup",
		"target_id",
		"hour",
		"aggregation_version",
		"status_up_seconds",
		"status_flickering_seconds",
		"status_down_seconds",
		"status_unknown_seconds",
		"quality_good_seconds",
		"quality_degraded_seconds",
		"quality_bad_seconds",
		"observed_seconds",
		"no_data_seconds",
		"coverage_ratio",
		"sample_count",
		"first_sample_at",
		"last_sample_at",
		"avg_latency_ms",
		"p50_latency_ms",
		"p95_latency_ms",
		"max_latency_ms",
		"avg_loss_pct",
		"max_loss_pct",
		"avg_jitter_ms",
		"max_jitter_ms",
		"breach_count",
		"breach_seconds",
		"idx_hourly_rollup_target_hour",
	} {
		assertContains(t, sql, token)
	}

	// target_daily_rollup must gain versioned columns via ALTER TABLE.
	for _, token := range []string{
		"ALTER TABLE target_daily_rollup",
		"p50_latency_ms",
		"p95_latency_ms",
		"incident_count",
		"longest_incident_seconds",
	} {
		assertContains(t, sql, token)
	}

	// Legacy columns must NOT be dropped or renamed in this migration.
	for _, forbidden := range []string{
		"DROP COLUMN",
		"RENAME COLUMN",
	} {
		if strings.Contains(sql, forbidden) {
			t.Errorf("migration 018 must not contain %q (legacy column preservation)", forbidden)
		}
	}
}

// TestMigration019IncidentsDimensions verifies that migration 019 creates the
// incidents and device_dimension_history tables with the required columns and
// indexes, and that target_id / device_id are stored without foreign keys.
func TestMigration019IncidentsDimensions(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "019_incidents_dimensions.sql")

	for _, token := range []string{
		"CREATE TABLE IF NOT EXISTS incidents",
		"started_at",
		"ended_at",
		"duration_seconds",
		"'DOWN'",
		"'FLICKERING'",
		"idx_incidents_target_range",
		"CREATE TABLE IF NOT EXISTS device_dimension_history",
		"device_id",
		"valid_from",
		"valid_until",
		"device_name",
		"panel_name",
		"dashboard_name",
		"is_critical",
		"is_muted",
		"idx_dim_history_target_range",
		"idx_dim_history_device_range",
	} {
		assertContains(t, sql, token)
	}

	// Neither table should have FK references — analytics must survive device/target deletion.
	for _, forbidden := range []string{
		"REFERENCES targets",
		"REFERENCES devices",
	} {
		if strings.Contains(sql, forbidden) {
			t.Errorf("migration 019 must not contain %q (no cascade-delete on analytics)", forbidden)
		}
	}
}

// TestMigration020DeviceDimensionBackfill verifies that migration 020 inserts
// one initial row per device and is idempotent (WHERE NOT EXISTS guard).
func TestMigration020DeviceDimensionBackfill(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "020_device_dimension_backfill.sql")

	for _, token := range []string{
		"INSERT INTO device_dimension_history",
		"device_id",
		"valid_from",
		"device_name",
		"panel_name",
		"dashboard_name",
		"'-infinity'::timestamptz",
		"WHERE NOT EXISTS",
	} {
		assertContains(t, sql, token)
	}
}

// TestMigration021IncidentWorkflow verifies that migration 021 adds the
// technician-owned workflow columns to the incidents table.
func TestMigration021IncidentWorkflow(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "021_incident_workflow.sql")

	for _, token := range []string{
		"ALTER TABLE incidents",
		"acknowledged_at",
		"acknowledged_by",
		"notes",
		"resolution",
		"confirmed_cause",
		"updated_at",
		"updated_by",
		"TIMESTAMPTZ",
		"BIGINT",
		"TEXT",
	} {
		assertContains(t, sql, token)
	}
}

// TestMigration022ReportJobTables verifies that migration 022 creates the
// report_jobs, report_artifacts, and report_dimension_snapshots tables with
// the required columns, constraints, and indexes.
func TestMigration022ReportJobTables(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "022_report_job_tables.sql")

	// report_jobs must be created with all required columns.
	for _, token := range []string{
		"CREATE TABLE IF NOT EXISTS report_jobs",
		"id",
		"UUID",
		"gen_random_uuid()",
		"title",
		"type",
		"scope",
		"JSONB",
		"period_start",
		"period_end",
		"TIMESTAMPTZ",
		"timezone",
		"partial",
		"BOOLEAN",
		"status",
		"report_jobs_status_check",
		"'queued'",
		"'running'",
		"'complete'",
		"'partial'",
		"'failed'",
		"'cancelled'",
		"progress",
		"cancel_requested",
		"analysis",
		"coverage",
		"generator_version",
		"error_code",
		"error_message",
		"requester_id",
		"BIGINT",
		"owner_id",
		"claimed_by",
		"created_at",
		"updated_at",
		"claimed_at",
		"started_at",
		"completed_at",
		"idx_report_jobs_queued",
		"idx_report_jobs_owner_created",
		"idx_report_jobs_running_updated",
	} {
		assertContains(t, sql, token)
	}

	// report_artifacts must be created with CASCADE on job deletion.
	for _, token := range []string{
		"CREATE TABLE IF NOT EXISTS report_artifacts",
		"job_id",
		"REFERENCES report_jobs(id) ON DELETE CASCADE",
		"format",
		"storage_key",
		"size_bytes",
		"checksum",
		"idx_report_artifacts_job",
	} {
		assertContains(t, sql, token)
	}

	// report_dimension_snapshots must be created without FK constraints on
	// target_id / device_id (analytics must survive device/target deletion).
	for _, token := range []string{
		"CREATE TABLE IF NOT EXISTS report_dimension_snapshots",
		"target_id",
		"device_id",
		"device_name",
		"panel_name",
		"dashboard_name",
		"user_id",
		"snapshot_at",
		"idx_report_dim_snapshots_job",
		"idx_report_dim_snapshots_target",
	} {
		assertContains(t, sql, token)
	}

	// target_id / device_id in report_dimension_snapshots must not be FKs.
	for _, forbidden := range []string{
		"REFERENCES targets",
		"REFERENCES devices",
	} {
		if strings.Contains(sql, forbidden) {
			t.Errorf("migration 022 must not contain %q (no cascade-delete on analytics)", forbidden)
		}
	}
}

func TestMigration023ReportSchedules(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "023_report_schedules.sql")

	for _, token := range []string{
		"CREATE TABLE IF NOT EXISTS report_schedules",
		"id",
		"UUID",
		"gen_random_uuid()",
		"title",
		"type",
		"scope",
		"JSONB",
		"timezone",
		"recur_period",
		"partial",
		"BOOLEAN",
		"include_comparison",
		"include_baseline",
		"include_raw_samples",
		"critical_only",
		"exclude_muted",
		"recipients",
		"paused",
		"next_run_at",
		"TIMESTAMPTZ",
		"last_run_at",
		"last_job_id",
		"last_error_code",
		"last_error_msg",
		"owner_id",
		"BIGINT",
		"created_at",
		"updated_at",
		"REFERENCES report_jobs(id) ON DELETE SET NULL",
		"report_schedules_due_idx",
		"report_schedules_owner_idx",
	} {
		assertContains(t, sql, token)
	}
}

func TestMigration024ReportRetention(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "024_report_retention.sql")

	for _, token := range []string{
		"ALTER TABLE report_jobs",
		"ADD COLUMN IF NOT EXISTS retain_until",
		"TIMESTAMPTZ",
		"report_jobs_retention_idx",
		"status NOT IN",
		"'queued'",
		"'running'",
	} {
		assertContains(t, sql, token)
	}
}

func TestMigration027RemovesUnusedPingHistoryPrimaryKey(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "027_ping_history_remove_unused_primary_key.sql")

	for _, token := range []string{
		"ALTER TABLE ping_history",
		"DROP CONSTRAINT IF EXISTS ping_history_pkey",
	} {
		assertContains(t, sql, token)
	}
}

func TestMigration028EnforcesCaseInsensitiveDashboardAndPanelNames(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "028_dashboard_panel_name_uniqueness.sql")

	for _, token := range []string{
		"CREATE UNIQUE INDEX IF NOT EXISTS ux_dashboards_user_lower_name",
		"ON dashboards (user_id, lower(name))",
		"CREATE UNIQUE INDEX IF NOT EXISTS ux_panels_dashboard_lower_name",
		"ON panels (dashboard_id, lower(name))",
	} {
		assertContains(t, sql, token)
	}
}

func TestMigration029DropsUnusedPingHistoryID(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "029_ping_history_drop_unused_id.sql")

	for _, token := range []string{
		"ALTER TABLE ping_history",
		"DROP COLUMN IF EXISTS id",
		"DROP SEQUENCE IF EXISTS ping_history_id_seq",
	} {
		assertContains(t, sql, token)
	}
}

func TestMigration030DashboardSnapshotIndexes(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "030_dashboard_snapshot_indexes.sql")

	for _, token := range []string{
		"idx_dim_history_dashboard_user_range",
		"device_dimension_history",
		"user_id",
		"dashboard_name",
		"valid_from",
		"valid_until",
	} {
		assertContains(t, sql, token)
	}
}

func TestMigration031DeviceDimensionSortOrder(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "031_device_dimension_sort_order.sql")

	for _, token := range []string{
		"ALTER TABLE device_dimension_history",
		"ADD COLUMN IF NOT EXISTS sort_order INTEGER",
		"UPDATE device_dimension_history dh",
		"SET sort_order = d.sort_order",
		"FROM devices d",
	} {
		assertContains(t, sql, token)
	}
}

func TestMigration032DashboardSnapshotDimensions(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "032_dashboard_snapshot_dimensions.sql")

	for _, token := range []string{
		"ALTER TABLE device_dimension_history",
		"ADD COLUMN IF NOT EXISTS panel_id BIGINT",
		"ADD COLUMN IF NOT EXISTS dashboard_id BIGINT",
		"ADD COLUMN IF NOT EXISTS target_ip TEXT",
		"ADD COLUMN IF NOT EXISTS panel_sort_order INTEGER",
		"CREATE TABLE IF NOT EXISTS panel_dimension_history",
		"idx_panel_dim_history_panel_range",
		"idx_panel_dim_history_dashboard_range",
		"INSERT INTO panel_dimension_history",
	} {
		assertContains(t, sql, token)
	}
}

func TestMigration033ReportJobOptionsAndCoverage(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "033_report_job_options_and_coverage.sql")

	for _, token := range []string{
		"ALTER TABLE report_jobs",
		"include_comparison",
		"include_baseline",
		"include_raw_samples",
		"critical_only",
		"exclude_muted",
		"coverage = analysis->'coverage_summary'",
		"status = 'complete'",
		"analysis->>'period_class' = 'complete'",
	} {
		assertContains(t, sql, token)
	}
}

// TestMigration054ThresholdVersions verifies migration 054 creates
// threshold_versions (plain CREATE, no IF NOT EXISTS — a numbered run-once
// migration should fail loudly on drift, not silently no-op), the integrity
// precheck that aborts on a version→multiple-tuples collision, the backfill
// INSERT with COALESCE-as-zero reconstruction, and Step 1's compaction
// marker/attempt tables (versioned by schema_version).
func TestMigration054ThresholdVersions(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "054_threshold_versions.sql")

	for _, token := range []string{
		"CREATE TABLE threshold_versions",
		"version           INTEGER PRIMARY KEY",
		"eff_loss_pct      REAL NOT NULL",
		"eff_bad_loss_pct  REAL NOT NULL",
		"eff_jitter_ms     REAL NOT NULL",
		"eff_bad_jitter_ms REAL NOT NULL",
		"eff_success_pct   REAL NOT NULL",
		"first_seen_at     TIMESTAMPTZ NOT NULL",
		"RAISE EXCEPTION 'threshold_version hash collision",
		"HAVING count(DISTINCT (COALESCE(eff_loss_pct,0), COALESCE(eff_bad_loss_pct,0),",
		"INSERT INTO threshold_versions",
		"GROUP BY threshold_version",
		"CREATE TABLE ping_history_compactions",
		"partition_name TEXT NOT NULL",
		"schema_version INTEGER NOT NULL",
		"PRIMARY KEY (partition_name, schema_version)",
		"CREATE TABLE ping_history_compaction_attempts",
		"consecutive_failures INTEGER NOT NULL",
		"blocked_at           TIMESTAMPTZ",
	} {
		assertContains(t, sql, token)
	}

	// Deliberately no IF NOT EXISTS / ON CONFLICT on the CREATE TABLE
	// statements — soft clauses would conceal a partially applied or
	// incompatible schema instead of failing loudly on this run-once migration.
	for _, forbidden := range []string{
		"CREATE TABLE IF NOT EXISTS threshold_versions",
		"CREATE TABLE IF NOT EXISTS ping_history_compactions",
		"CREATE TABLE IF NOT EXISTS ping_history_compaction_attempts",
	} {
		if strings.Contains(sql, forbidden) {
			t.Errorf("migration 054 must not contain %q (plain run-once CREATE, no soft clause)", forbidden)
		}
	}
}

// TestMigration055DropsEffColumns verifies migration 055 drops the 5 eff_*
// columns from ping_history with IF EXISTS (idempotent re-run safety for a
// metadata-only ALTER, distinct from 054's deliberately non-idempotent CREATE).
func TestMigration055DropsEffColumns(t *testing.T) {
	t.Parallel()
	sql := mustReadMigration(t, "055_ping_history_drop_eff_columns.sql")

	for _, token := range []string{
		"ALTER TABLE ping_history",
		"DROP COLUMN IF EXISTS eff_loss_pct",
		"DROP COLUMN IF EXISTS eff_bad_loss_pct",
		"DROP COLUMN IF EXISTS eff_jitter_ms",
		"DROP COLUMN IF EXISTS eff_bad_jitter_ms",
		"DROP COLUMN IF EXISTS eff_success_pct",
	} {
		assertContains(t, sql, token)
	}
}

// TestAllMigrationsReadable verifies that every .sql file in the embedded
// migrations directory is non-empty and readable — a cheap smoke-check that
// the go:embed glob is working correctly.
func TestAllMigrationsReadable(t *testing.T) {
	t.Parallel()

	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		t.Fatalf("migrationsFS.ReadDir: %v", err)
	}

	if len(entries) == 0 {
		t.Fatal("no migration files found in embedded FS")
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		data, err := migrationsFS.ReadFile("migrations/" + entry.Name())
		if err != nil {
			t.Errorf("ReadFile(%q): %v", entry.Name(), err)
			continue
		}
		if len(strings.TrimSpace(string(data))) == 0 {
			t.Errorf("migration %q is empty", entry.Name())
		}
	}
}
