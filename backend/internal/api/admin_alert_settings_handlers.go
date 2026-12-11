package api

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/alerts"
	"pinger/backend/internal/domain"
)

// alertSettingsUpdater is implemented by *sched.Scheduler. A narrow
// interface (rather than importing sched here) so an admin save applies to
// the running scheduler immediately, no restart required.
type alertSettingsUpdater interface {
	UpdateAlertSettings(settings alerts.NotificationSettings)
}

// alertSettingsStore is implemented by *db.Store. Narrowed to just the two
// methods these handlers need so tests can substitute an in-memory fake
// instead of standing up a real Postgres connection.
type alertSettingsStore interface {
	GetAlertNotificationSettings(ctx context.Context) (alerts.NotificationSettings, error)
	SaveAlertNotificationSettings(ctx context.Context, settings alerts.NotificationSettings) error
}

// chatSettingsResponse/emailSettingsResponse mirror alerts.ChatSettings/
// EmailSettings but replace secret fields with a boolean presence flag, so
// a saved bot token or SMTP password is never sent back to the browser.
type chatSettingsResponse struct {
	Enabled            bool              `json:"enabled"`
	Provider           string            `json:"provider"`
	TelegramBaseURL    string            `json:"telegram_base_url,omitempty"`
	HasBotToken        bool              `json:"has_bot_token"`
	TelegramChatID     string            `json:"telegram_chat_id,omitempty"`
	WebhookURL         string            `json:"webhook_url,omitempty"`
	MessageField       string            `json:"message_field,omitempty"`
	CustomMethod       string            `json:"custom_method,omitempty"`
	CustomURL          string            `json:"custom_url,omitempty"`
	CustomHeaders      map[string]string `json:"custom_headers,omitempty"`
	CustomBodyTemplate string            `json:"custom_body_template,omitempty"`
}

type emailSettingsResponse struct {
	Enabled        bool     `json:"enabled"`
	SMTPHost       string   `json:"smtp_host"`
	SMTPPort       int      `json:"smtp_port"`
	Username       string   `json:"username,omitempty"`
	HasPassword    bool     `json:"has_password"`
	From           string   `json:"from"`
	To             []string `json:"to"`
	UseImplicitTLS bool     `json:"use_implicit_tls"`
}

type alertSettingsResponse struct {
	Chat  chatSettingsResponse  `json:"chat"`
	Email emailSettingsResponse `json:"email"`
}

func maskChatSettings(s alerts.ChatSettings) chatSettingsResponse {
	return chatSettingsResponse{
		Enabled:            s.Enabled,
		Provider:           s.Provider,
		TelegramBaseURL:    s.TelegramBaseURL,
		HasBotToken:        s.TelegramBotToken != "",
		TelegramChatID:     s.TelegramChatID,
		WebhookURL:         s.WebhookURL,
		MessageField:       s.MessageField,
		CustomMethod:       s.CustomMethod,
		CustomURL:          s.CustomURL,
		CustomHeaders:      s.CustomHeaders,
		CustomBodyTemplate: s.CustomBodyTemplate,
	}
}

func maskEmailSettings(s alerts.EmailSettings) emailSettingsResponse {
	return emailSettingsResponse{
		Enabled:        s.Enabled,
		SMTPHost:       s.SMTPHost,
		SMTPPort:       s.SMTPPort,
		Username:       s.Username,
		HasPassword:    s.Password != "",
		From:           s.From,
		To:             s.To,
		UseImplicitTLS: s.UseImplicitTLS,
	}
}

func adminAlertSettingsGetHandler(store alertSettingsStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		settings, err := store.GetAlertNotificationSettings(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load alert settings"})
			return
		}
		c.JSON(http.StatusOK, alertSettingsResponse{
			Chat:  maskChatSettings(settings.Chat),
			Email: maskEmailSettings(settings.Email),
		})
	}
}

// alertSettingsRequest is the PUT body: same shape as
// alerts.NotificationSettings, except an empty secret field
// (telegram_bot_token / password) means "keep the currently saved value" —
// the admin never has to re-enter a secret just to change an unrelated
// field or toggle. There is deliberately no way to blank a secret back to
// empty via this endpoint; switch the provider off instead.
type alertSettingsRequest struct {
	Chat  alerts.ChatSettings  `json:"chat"`
	Email alerts.EmailSettings `json:"email"`
}

func adminAlertSettingsPutHandler(store alertSettingsStore, updater alertSettingsUpdater) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req alertSettingsRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}

		ctx := c.Request.Context()
		existing, err := store.GetAlertNotificationSettings(ctx)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load existing alert settings"})
			return
		}
		settings := mergeAlertSecrets(req.Chat, req.Email, existing)

		if settings.Chat.Enabled {
			if msg := validateChatSettings(settings.Chat); msg != "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": msg})
				return
			}
		}
		if settings.Email.Enabled {
			if msg := validateEmailSettings(settings.Email); msg != "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": msg})
				return
			}
		}

		if err := store.SaveAlertNotificationSettings(ctx, settings); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save alert settings"})
			return
		}
		if updater != nil {
			updater.UpdateAlertSettings(settings)
		}

		c.JSON(http.StatusOK, alertSettingsResponse{
			Chat:  maskChatSettings(settings.Chat),
			Email: maskEmailSettings(settings.Email),
		})
	}
}

func mergeAlertSecrets(chat alerts.ChatSettings, email alerts.EmailSettings, existing alerts.NotificationSettings) alerts.NotificationSettings {
	if chat.TelegramBotToken == "" {
		chat.TelegramBotToken = existing.Chat.TelegramBotToken
	}
	if email.Password == "" {
		email.Password = existing.Email.Password
	}
	return alerts.NotificationSettings{Chat: chat, Email: email}
}

func validateChatSettings(s alerts.ChatSettings) string {
	switch s.Provider {
	case alerts.ProviderTelegram:
		if s.TelegramBotToken == "" || s.TelegramChatID == "" {
			return "Telegram-style chat requires a bot token and a chat ID"
		}
	case alerts.ProviderCustom:
		if s.CustomURL == "" || s.CustomBodyTemplate == "" {
			return "Custom chat requires a URL and a message template"
		}
	default:
		if s.WebhookURL == "" {
			return "Webhook chat requires a webhook URL"
		}
	}
	return ""
}

func validateEmailSettings(s alerts.EmailSettings) string {
	if s.SMTPHost == "" || s.From == "" || len(s.To) == 0 {
		return "Email requires an SMTP host, a from address, and at least one recipient"
	}
	return ""
}

type testAlertResult struct {
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

// adminAlertSettingsTestChatHandler fires a synchronous test notification
// using the settings currently in the admin's form (not necessarily saved
// yet), so they can verify a chat integration works before committing to it.
func adminAlertSettingsTestChatHandler(store alertSettingsStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		var chat alerts.ChatSettings
		if err := c.ShouldBindJSON(&chat); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}

		ctx := c.Request.Context()
		existing, err := store.GetAlertNotificationSettings(ctx)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load existing alert settings"})
			return
		}
		if chat.TelegramBotToken == "" {
			chat.TelegramBotToken = existing.Chat.TelegramBotToken
		}
		chat.Enabled = true // a test should run regardless of the saved on/off toggle

		if msg := validateChatSettings(chat); msg != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": msg})
			return
		}

		notifier := alerts.NewChatNotifier(chat)
		if err := notifier.NotifyCriticalStatusChange(ctx, testAlertEvent()); err != nil {
			c.JSON(http.StatusOK, testAlertResult{Success: false, Error: err.Error()})
			return
		}
		c.JSON(http.StatusOK, testAlertResult{Success: true})
	}
}

func adminAlertSettingsTestEmailHandler(store alertSettingsStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		var email alerts.EmailSettings
		if err := c.ShouldBindJSON(&email); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
			return
		}

		ctx := c.Request.Context()
		existing, err := store.GetAlertNotificationSettings(ctx)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load existing alert settings"})
			return
		}
		if email.Password == "" {
			email.Password = existing.Email.Password
		}
		email.Enabled = true

		if msg := validateEmailSettings(email); msg != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": msg})
			return
		}

		notifier := alerts.NewEmailNotifier(email)
		if err := notifier.NotifyCriticalStatusChange(ctx, testAlertEvent()); err != nil {
			c.JSON(http.StatusOK, testAlertResult{Success: false, Error: err.Error()})
			return
		}
		c.JSON(http.StatusOK, testAlertResult{Success: true})
	}
}

func testAlertEvent() alerts.StatusChangeEvent {
	return alerts.StatusChangeEvent{
		Device:     domain.Device{Name: "Test Device", Type: "Test"},
		IP:         "203.0.113.1",
		PrevStatus: domain.StatusUp,
		NewStatus:  domain.StatusDown,
		Timestamp:  time.Now(),
	}
}
