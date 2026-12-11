CREATE TABLE IF NOT EXISTS user_panel_preferences (
    user_id    BIGINT       NOT NULL REFERENCES users(id)  ON DELETE CASCADE,
    panel_id   BIGINT       NOT NULL REFERENCES panels(id) ON DELETE CASCADE,
    minimized  BOOLEAN      NOT NULL DEFAULT false,
    multi_row  BOOLEAN      NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ  NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, panel_id)
);
