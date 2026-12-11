-- Enforce the same case-insensitive name uniqueness rules that the API checks.
-- If legacy duplicate names exist, this migration fails rather than silently
-- renaming or deleting user data.
CREATE UNIQUE INDEX IF NOT EXISTS ux_dashboards_user_lower_name
    ON dashboards (user_id, lower(name));

CREATE UNIQUE INDEX IF NOT EXISTS ux_panels_dashboard_lower_name
    ON panels (dashboard_id, lower(name));
