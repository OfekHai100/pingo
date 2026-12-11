-- Auto-created topologies (from correlated-outage events) are frozen
-- snapshots tied to ping-history data that itself ages out under the
-- rollup retention budget; keeping the snapshot forever after its source
-- data is gone is inconsistent, so they're subject to cleanup once older
-- than the current effective retention window (see internal/topology
-- retention worker) - unless the user has explicitly pinned ("saved") one.
-- Manually created topologies (auto_created = false) are never touched by
-- this cleanup, mirroring how manual report generation vs. scheduled
-- reports only apply retain_until to the latter (migration 024).
ALTER TABLE topologies ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
ALTER TABLE topologies ADD COLUMN IF NOT EXISTS auto_created BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE topologies ADD COLUMN IF NOT EXISTS saved BOOLEAN NOT NULL DEFAULT false;

CREATE INDEX IF NOT EXISTS topologies_retention_idx
    ON topologies (created_at)
    WHERE auto_created AND NOT saved;

-- Backfill: topologies created by the outage handler before this column
-- existed would otherwise be permanently invisible to both the retention
-- worker and the save/pin toggle. outageTopologyName() always produces
-- "תקלה משותפת – <hop> – <timestamp>" and no other code path creates
-- topologies with that prefix, so the pattern match is unambiguous.
UPDATE topologies SET auto_created = true
WHERE name LIKE 'תקלה משותפת –%' AND NOT auto_created;
