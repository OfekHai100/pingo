-- Audit log for rejected registration requests (approved ones remain in users table)
CREATE TABLE IF NOT EXISTS registration_rejections (
    id            BIGSERIAL    PRIMARY KEY,
    username      TEXT         NOT NULL,
    registered_at TIMESTAMPTZ,
    rejected_at   TIMESTAMPTZ  NOT NULL DEFAULT now()
);

-- Track when a password-reset request was resolved
ALTER TABLE password_reset_requests
    ADD COLUMN IF NOT EXISTS resolved_at TIMESTAMPTZ;
