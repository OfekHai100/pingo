-- mem-reduction-plan.md Step 4: normalize the 5 near-constant eff_* threshold
-- columns out of ping_history into a lookup table keyed by threshold_version.
-- Also carries Step 1's partition-compaction marker/attempt tables so both
-- ship in the same release (compaction must never run against a
-- pre-normalization partition — see the ordering constraint in the plan).
--
-- Plain CREATE/INSERT, deliberately no IF NOT EXISTS / ON CONFLICT: these are
-- numbered run-once migrations; soft clauses would conceal a partially
-- applied or incompatible schema instead of failing loudly.

CREATE TABLE threshold_versions (
  version           INTEGER PRIMARY KEY,   -- Thresholds.VersionHash() (sched/state.go:863)
  eff_loss_pct      REAL NOT NULL,
  eff_bad_loss_pct  REAL NOT NULL,
  eff_jitter_ms     REAL NOT NULL,
  eff_bad_jitter_ms REAL NOT NULL,
  eff_success_pct   REAL NOT NULL,
  first_seen_at     TIMESTAMPTZ NOT NULL    -- earliest checked_at observed with this version
);

-- Integrity precheck: abort if any version maps to more than one distinct tuple.
DO $$
DECLARE bad int;
BEGIN
  SELECT count(*) INTO bad FROM (
    SELECT threshold_version
    FROM ping_history
    WHERE threshold_version IS NOT NULL
    GROUP BY threshold_version
    HAVING count(DISTINCT (COALESCE(eff_loss_pct,0), COALESCE(eff_bad_loss_pct,0),
                           COALESCE(eff_jitter_ms,0), COALESCE(eff_bad_jitter_ms,0),
                           COALESCE(eff_success_pct,0))) > 1) x;
  IF bad > 0 THEN
    RAISE EXCEPTION 'threshold_version hash collision: % version(s) map to multiple threshold tuples', bad;
  END IF;
END $$;

INSERT INTO threshold_versions (version, eff_loss_pct, eff_bad_loss_pct, eff_jitter_ms,
                                eff_bad_jitter_ms, eff_success_pct, first_seen_at)
SELECT threshold_version,
       COALESCE(min(eff_loss_pct),0), COALESCE(min(eff_bad_loss_pct),0), COALESCE(min(eff_jitter_ms),0),
       COALESCE(min(eff_bad_jitter_ms),0), COALESCE(min(eff_success_pct),0),
       min(checked_at)
FROM ping_history WHERE threshold_version IS NOT NULL
GROUP BY threshold_version;

-- Step 1: nightly partition-compaction bookkeeping. schema_version is a
-- compile-time epoch constant (application-side) bumped whenever a future
-- row-shrinking schema change (e.g. migration 055's column drop) requires
-- one recompaction of already-compacted partitions; it is part of the
-- primary key on both tables so a block/marker under one epoch never
-- silently vetoes recompaction under a later one.

CREATE TABLE ping_history_compactions (
  partition_name TEXT NOT NULL,
  schema_version INTEGER NOT NULL,
  compacted_at   TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (partition_name, schema_version)
);

CREATE TABLE ping_history_compaction_attempts (
  partition_name       TEXT NOT NULL,
  schema_version       INTEGER NOT NULL,
  consecutive_failures INTEGER NOT NULL,
  last_error           TEXT,
  last_attempt_at      TIMESTAMPTZ NOT NULL,
  blocked_at           TIMESTAMPTZ,
  PRIMARY KEY (partition_name, schema_version)
);
