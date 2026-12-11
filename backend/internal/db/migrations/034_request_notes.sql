-- Allow users to attach a free-text note when submitting a registration or
-- password-reset request so admins have context when reviewing.
ALTER TABLE users ADD COLUMN IF NOT EXISTS note TEXT;
ALTER TABLE password_reset_requests ADD COLUMN IF NOT EXISTS note TEXT;
