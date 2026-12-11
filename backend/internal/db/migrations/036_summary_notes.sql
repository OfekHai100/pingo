CREATE TABLE IF NOT EXISTS summary_notes (
    id           BIGSERIAL    PRIMARY KEY,
    period_from  TIMESTAMPTZ  NOT NULL,
    period_to    TIMESTAMPTZ  NOT NULL,
    content      TEXT         NOT NULL DEFAULT '',
    updated_by   INT          REFERENCES users(id) ON DELETE SET NULL,
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    UNIQUE (period_from, period_to)
);
