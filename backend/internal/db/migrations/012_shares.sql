CREATE TABLE IF NOT EXISTS shares (
    id                BIGSERIAL    PRIMARY KEY,
    entity_type       TEXT         NOT NULL CHECK (entity_type IN ('dashboard', 'panel')),
    entity_id         BIGINT       NOT NULL,
    owner_user_id     BIGINT       NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    shared_to_user_id BIGINT       REFERENCES users(id) ON DELETE CASCADE,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT now()
);

-- One "share with everyone" row per entity
CREATE UNIQUE INDEX IF NOT EXISTS shares_entity_all_users
    ON shares (entity_type, entity_id)
    WHERE shared_to_user_id IS NULL;

-- One share per entity per named recipient
CREATE UNIQUE INDEX IF NOT EXISTS shares_entity_specific_user
    ON shares (entity_type, entity_id, shared_to_user_id)
    WHERE shared_to_user_id IS NOT NULL;
