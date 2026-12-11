-- ping_history rows are queried by target_id and checked_at. The synthetic
-- (id, checked_at) primary key is not referenced by the application or any
-- foreign key, but its per-partition indexes consume substantial disk and
-- add write amplification.
ALTER TABLE ping_history
    DROP CONSTRAINT IF EXISTS ping_history_pkey;
