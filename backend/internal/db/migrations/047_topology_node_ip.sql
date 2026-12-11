-- Standalone topology nodes aren't backed by a real devices/targets row, so
-- they need their own optional IP column. Linked nodes ignore this column
-- (their IP comes from the linked device) - enforced in application code,
-- not a CHECK constraint, since a node can be relinked/unlinked over time.
ALTER TABLE topology_nodes ADD COLUMN IF NOT EXISTS ip INET;
