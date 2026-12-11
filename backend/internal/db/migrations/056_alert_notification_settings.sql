-- Singleton table (single row, id=1) holding the customer/admin-editable
-- chat and email critical-alert notification settings. Self-service via
-- Admin > Alert Notifications in the UI — no config.yaml edit or restart
-- needed; the scheduler picks up changes immediately (see
-- internal/alerts.MultiNotifier.UpdateSettings).
--
-- chat_settings / email_settings are JSONB (mirroring internal/alerts'
-- ChatSettings/EmailSettings Go structs) so new provider fields can be
-- added later without another migration.

CREATE TABLE IF NOT EXISTS alert_notification_settings (
    id             INTEGER PRIMARY KEY DEFAULT 1,
    chat_settings  JSONB NOT NULL DEFAULT '{}'::jsonb,
    email_settings JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT alert_notification_settings_singleton CHECK (id = 1)
);
