package alerts

// Provider identifies which chat integration shape ChatNotifier speaks.
const (
	// ProviderTelegram targets a Telegram Bot API-compatible HTTP endpoint
	// (POST {BaseURL}/bot{BotToken}/sendMessage {"chat_id":..,"text":..}).
	// BaseURL is overridable so this also covers self-hosted apps that clone
	// the Telegram Bot API shape, not just the real api.telegram.org.
	ProviderTelegram = "telegram"
	// ProviderWebhook POSTs a single-field JSON object
	// ({"<MessageField>": "<message>"}) to WebhookURL — the convention most
	// simple incoming chat webhooks use (Slack, Mattermost, Rocket.Chat,
	// legacy Teams connectors, Discord with MessageField="content").
	ProviderWebhook = "webhook"
	// ProviderCustom is the catch-all for anything else: a configurable HTTP
	// method, URL, headers, and a Go text/template request body, so any
	// REST-shaped API can be targeted without a code change.
	ProviderCustom = "custom"
)

// ChatSettings configures the optional chat alert channel. Exactly one of
// the provider-specific field groups is used, selected by Provider.
type ChatSettings struct {
	Enabled  bool   `json:"enabled"`
	Provider string `json:"provider"`

	// Telegram (and Telegram-API-compatible) fields.
	TelegramBaseURL  string `json:"telegram_base_url,omitempty"`
	TelegramBotToken string `json:"telegram_bot_token,omitempty"`
	TelegramChatID   string `json:"telegram_chat_id,omitempty"`

	// Generic single-field webhook fields.
	WebhookURL   string `json:"webhook_url,omitempty"`
	MessageField string `json:"message_field,omitempty"`

	// Custom fields.
	CustomMethod       string            `json:"custom_method,omitempty"`
	CustomURL          string            `json:"custom_url,omitempty"`
	CustomHeaders      map[string]string `json:"custom_headers,omitempty"`
	CustomBodyTemplate string            `json:"custom_body_template,omitempty"`
}

// EmailSettings configures the optional SMTP alert channel (e.g. an
// internal Exchange/Outlook relay). Auth is only attempted when Username is
// set, so relays that permit anonymous submission from trusted internal
// hosts work without credentials. UseImplicitTLS selects TLS-from-connect
// (typically port 465) instead of STARTTLS (typically port 587, the
// default net/smtp.SendMail assumes).
type EmailSettings struct {
	Enabled        bool     `json:"enabled"`
	SMTPHost       string   `json:"smtp_host"`
	SMTPPort       int      `json:"smtp_port"`
	Username       string   `json:"username,omitempty"`
	Password       string   `json:"password,omitempty"`
	From           string   `json:"from"`
	To             []string `json:"to"`
	UseImplicitTLS bool     `json:"use_implicit_tls"`
}

// NotificationSettings bundles the admin-editable alert channels, persisted
// as a singleton row (internal/db's alert_notification_settings table) and
// hot-applied to the running scheduler on save (MultiNotifier.UpdateSettings).
type NotificationSettings struct {
	Chat  ChatSettings  `json:"chat"`
	Email EmailSettings `json:"email"`
}
