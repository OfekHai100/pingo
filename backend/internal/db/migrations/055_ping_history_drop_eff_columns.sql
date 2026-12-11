-- mem-reduction-plan.md Step 4: drop the 5 eff_* threshold columns from
-- ping_history now that migration 054 has normalized them into
-- threshold_versions. Metadata-only on the partitioned parent (cascades to
-- every partition, no table rewrite) — space is realized as each partition
-- is compacted or ages out (see rollup partition-compaction job).
--
-- ORDERING CONSTRAINT: this migration must never be applied to a database
-- where any pre-Step-4 binary might still be running (it still COPYs and
-- SELECTs these columns and would fail against the post-drop schema).
-- Migrations run in-process at binary startup before serving, so a
-- stop-then-start (verified, not best-effort) deploy on Windows/compose, or
-- `strategy: Recreate` on the Kubernetes backend Deployment, is required —
-- see the plan's Step 4 deployment-overlap section.
--
-- ROLLBACK: the primary rollback path is a database snapshot/backup taken
-- immediately before deploying this migration (pg_dump or a volume snapshot
-- of pgdata with the stack stopped). Re-adding nullable columns and
-- repopulating them from threshold_versions is the secondary path.
ALTER TABLE ping_history
  DROP COLUMN IF EXISTS eff_loss_pct,
  DROP COLUMN IF EXISTS eff_bad_loss_pct,
  DROP COLUMN IF EXISTS eff_jitter_ms,
  DROP COLUMN IF EXISTS eff_bad_jitter_ms,
  DROP COLUMN IF EXISTS eff_success_pct;
