CREATE TABLE IF NOT EXISTS saved_summaries (
    id           BIGSERIAL    PRIMARY KEY,
    period_type  TEXT         NOT NULL CHECK (period_type IN ('shift', 'weekend')),
    period_from  TIMESTAMPTZ  NOT NULL,
    period_to    TIMESTAMPTZ  NOT NULL,
    saved_by     INT          REFERENCES users(id) ON DELETE SET NULL,
    saved_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    UNIQUE (period_type, period_from, period_to)
);
