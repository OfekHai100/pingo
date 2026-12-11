-- Standalone topology nodes have no linked device to derive a live status
-- from, so the user must pick one explicitly (mirrors linked devices'
-- UP/FLICKERING/DOWN). Linked nodes ignore this column (their status comes
-- from the linked device) - enforced in application code, same pattern as
-- the standalone-only ip column added in migration 047.
ALTER TABLE topology_nodes ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'UP'
  CHECK (status IN ('UP', 'FLICKERING', 'DOWN'));
