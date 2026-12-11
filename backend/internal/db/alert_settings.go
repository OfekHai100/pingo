package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/alerts"
)

// GetAlertNotificationSettings returns the admin-configured chat/email
// critical-alert settings (Admin > Alert Notifications), or the zero value
// (both channels disabled) if nothing has been saved yet.
func (s *Store) GetAlertNotificationSettings(ctx context.Context) (alerts.NotificationSettings, error) {
	pool, err := s.getPool()
	if err != nil {
		return alerts.NotificationSettings{}, err
	}
	var chatJSON, emailJSON []byte
	err = pool.QueryRow(ctx, `
		SELECT chat_settings, email_settings
		FROM alert_notification_settings
		WHERE id = 1
	`).Scan(&chatJSON, &emailJSON)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return alerts.NotificationSettings{}, nil
		}
		return alerts.NotificationSettings{}, fmt.Errorf("query alert notification settings: %w", err)
	}

	var settings alerts.NotificationSettings
	if len(chatJSON) > 0 {
		if err := json.Unmarshal(chatJSON, &settings.Chat); err != nil {
			return alerts.NotificationSettings{}, fmt.Errorf("unmarshal chat settings: %w", err)
		}
	}
	if len(emailJSON) > 0 {
		if err := json.Unmarshal(emailJSON, &settings.Email); err != nil {
			return alerts.NotificationSettings{}, fmt.Errorf("unmarshal email settings: %w", err)
		}
	}
	return settings, nil
}

// SaveAlertNotificationSettings upserts the singleton alert notification
// settings row.
func (s *Store) SaveAlertNotificationSettings(ctx context.Context, settings alerts.NotificationSettings) error {
	chatJSON, err := json.Marshal(settings.Chat)
	if err != nil {
		return fmt.Errorf("marshal chat settings: %w", err)
	}
	emailJSON, err := json.Marshal(settings.Email)
	if err != nil {
		return fmt.Errorf("marshal email settings: %w", err)
	}

	_, err = s.pool.Exec(ctx, `
		INSERT INTO alert_notification_settings (id, chat_settings, email_settings, updated_at)
		VALUES (1, $1, $2, now())
		ON CONFLICT (id) DO UPDATE
		    SET chat_settings  = EXCLUDED.chat_settings,
		        email_settings = EXCLUDED.email_settings,
		        updated_at     = now()
	`, chatJSON, emailJSON)
	if err != nil {
		return fmt.Errorf("save alert notification settings: %w", err)
	}
	return nil
}
