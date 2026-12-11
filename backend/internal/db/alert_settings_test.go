package db

import (
	"context"
	"testing"

	"pinger/backend/internal/alerts"
)

func TestAlertNotificationSettingsRoundTrip(t *testing.T) {
	s := openTestStoreForReports(t)
	ctx := context.Background()

	t.Cleanup(func() {
		s.pool.Exec(context.Background(), `DELETE FROM alert_notification_settings`) //nolint:errcheck
	})
	if _, err := s.pool.Exec(ctx, `DELETE FROM alert_notification_settings`); err != nil {
		t.Fatalf("cleanup: %v", err)
	}

	// No row saved yet: expect the zero value, not an error.
	got, err := s.GetAlertNotificationSettings(ctx)
	if err != nil {
		t.Fatalf("GetAlertNotificationSettings (no row): %v", err)
	}
	if got.Chat.Enabled || got.Email.Enabled {
		t.Fatalf("expected zero-value settings before first save, got %+v", got)
	}

	want := alerts.NotificationSettings{
		Chat: alerts.ChatSettings{
			Enabled:          true,
			Provider:         alerts.ProviderTelegram,
			TelegramBotToken: "123:ABC",
			TelegramChatID:   "-100999",
		},
		Email: alerts.EmailSettings{
			Enabled:  true,
			SMTPHost: "mail.internal.example",
			SMTPPort: 587,
			From:     "pingo@example.com",
			To:       []string{"noc@example.com"},
		},
	}
	if err := s.SaveAlertNotificationSettings(ctx, want); err != nil {
		t.Fatalf("SaveAlertNotificationSettings: %v", err)
	}

	got, err = s.GetAlertNotificationSettings(ctx)
	if err != nil {
		t.Fatalf("GetAlertNotificationSettings: %v", err)
	}
	if got.Chat.Enabled != want.Chat.Enabled || got.Chat.Provider != want.Chat.Provider ||
		got.Chat.TelegramBotToken != want.Chat.TelegramBotToken || got.Chat.TelegramChatID != want.Chat.TelegramChatID {
		t.Fatalf("chat settings = %+v, want %+v", got.Chat, want.Chat)
	}
	if got.Email.SMTPHost != want.Email.SMTPHost || len(got.Email.To) != 1 || got.Email.To[0] != "noc@example.com" {
		t.Fatalf("email settings = %+v, want %+v", got.Email, want.Email)
	}

	// Saving again must upsert the singleton row in place, not add a second one.
	want.Chat.Enabled = false
	if err := s.SaveAlertNotificationSettings(ctx, want); err != nil {
		t.Fatalf("SaveAlertNotificationSettings (update): %v", err)
	}
	var rowCount int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM alert_notification_settings`).Scan(&rowCount); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if rowCount != 1 {
		t.Fatalf("row count = %d, want 1 (singleton upsert)", rowCount)
	}
	got, err = s.GetAlertNotificationSettings(ctx)
	if err != nil {
		t.Fatalf("GetAlertNotificationSettings (after update): %v", err)
	}
	if got.Chat.Enabled {
		t.Fatal("expected chat.enabled to reflect the update")
	}
}
