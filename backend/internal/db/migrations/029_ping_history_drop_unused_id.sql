-- ping_history rows are addressed by target_id and checked_at. The synthetic
-- BIGSERIAL id has no callers or foreign keys. Removing it reduces every new
-- raw-history tuple without changing query plans or retained analytics.
ALTER TABLE ping_history
    DROP COLUMN IF EXISTS id;

DROP SEQUENCE IF EXISTS ping_history_id_seq;
