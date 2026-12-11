package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"text/template"
	"time"
)

// ChatNotifier posts critical status changes to a chat app, in whichever
// shape its API expects (see ChatSettings.Provider).
type ChatNotifier struct {
	settings   ChatSettings
	httpClient HTTPDoer
	timeout    time.Duration
}

func NewChatNotifier(settings ChatSettings) *ChatNotifier {
	return NewChatNotifierWithClient(settings, http.DefaultClient)
}

func NewChatNotifierWithClient(settings ChatSettings, client HTTPDoer) *ChatNotifier {
	if client == nil {
		client = http.DefaultClient
	}
	return &ChatNotifier{
		settings:   settings,
		httpClient: client,
		timeout:    defaultCallbackTimeout,
	}
}

func (n *ChatNotifier) Enabled() bool {
	if n == nil || !n.settings.Enabled {
		return false
	}
	switch n.settings.Provider {
	case ProviderTelegram:
		return n.settings.TelegramBotToken != "" && n.settings.TelegramChatID != ""
	case ProviderCustom:
		return n.settings.CustomURL != "" && n.settings.CustomBodyTemplate != ""
	default: // ProviderWebhook, and unset/legacy defaults to webhook
		return n.settings.WebhookURL != ""
	}
}

func (n *ChatNotifier) NotifyCriticalStatusChange(ctx context.Context, event StatusChangeEvent) error {
	if !n.Enabled() {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now()
	}

	var (
		method  string
		url     string
		headers map[string]string
		body    []byte
		err     error
	)
	switch n.settings.Provider {
	case ProviderTelegram:
		method, url, headers, body, err = n.buildTelegramRequest(event)
	case ProviderCustom:
		method, url, headers, body, err = n.buildCustomRequest(event)
	default:
		method, url, headers, body, err = n.buildWebhookRequest(event)
	}
	if err != nil {
		return err
	}

	requestCtx, cancel := context.WithTimeout(ctx, n.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, method, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create chat request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "pingo-pinger/1.0")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := n.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("post chat message: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		responseBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("chat endpoint returned %d: %s", resp.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	return nil
}

func (n *ChatNotifier) buildWebhookRequest(event StatusChangeEvent) (method, url string, headers map[string]string, body []byte, err error) {
	field := strings.TrimSpace(n.settings.MessageField)
	if field == "" {
		field = "text"
	}
	body, err = json.Marshal(map[string]string{field: chatMessageText(event)})
	if err != nil {
		return "", "", nil, nil, fmt.Errorf("marshal chat payload: %w", err)
	}
	return http.MethodPost, n.settings.WebhookURL, nil, body, nil
}

func (n *ChatNotifier) buildTelegramRequest(event StatusChangeEvent) (method, url string, headers map[string]string, body []byte, err error) {
	baseURL := strings.TrimSpace(n.settings.TelegramBaseURL)
	if baseURL == "" {
		baseURL = "https://api.telegram.org"
	}
	baseURL = strings.TrimRight(baseURL, "/")

	body, err = json.Marshal(map[string]string{
		"chat_id": n.settings.TelegramChatID,
		"text":    chatMessageText(event),
	})
	if err != nil {
		return "", "", nil, nil, fmt.Errorf("marshal telegram payload: %w", err)
	}
	url = fmt.Sprintf("%s/bot%s/sendMessage", baseURL, n.settings.TelegramBotToken)
	return http.MethodPost, url, nil, body, nil
}

func (n *ChatNotifier) buildCustomRequest(event StatusChangeEvent) (method, url string, headers map[string]string, body []byte, err error) {
	tmpl, err := template.New("chat-body").Funcs(chatTemplateFuncs).Parse(n.settings.CustomBodyTemplate)
	if err != nil {
		return "", "", nil, nil, fmt.Errorf("parse custom body template: %w", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, chatTemplateData(event)); err != nil {
		return "", "", nil, nil, fmt.Errorf("render custom body template: %w", err)
	}

	method = strings.ToUpper(strings.TrimSpace(n.settings.CustomMethod))
	if method == "" {
		method = http.MethodPost
	}
	return method, n.settings.CustomURL, n.settings.CustomHeaders, buf.Bytes(), nil
}

func (n *ChatNotifier) NotifyCriticalStatusChangeAsync(ctx context.Context, event StatusChangeEvent) {
	if !n.Enabled() {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	go func() {
		if err := n.NotifyCriticalStatusChange(context.WithoutCancel(ctx), event); err != nil {
			log.Printf("alerts: failed to send critical device status change chat message for device %d: %v", event.Device.ID, err)
		}
	}()
}

func chatMessageText(event StatusChangeEvent) string {
	return fmt.Sprintf("Pingo alert: %s changed from %s to %s (ip %s) at %s",
		event.Device.Name, event.PrevStatus, event.NewStatus, event.IP, event.Timestamp.Format("02/01/2006 15:04"))
}

// chatTemplateField is the data made available to a custom body template.
type chatTemplateField struct {
	DeviceID        int64
	DeviceName      string
	DeviceType      string
	DashboardName   string
	PanelName       string
	TargetID        int64
	IP              string
	PreviousStatus  string
	NewStatus       string
	PreviousQuality string
	NewQuality      string
	Timestamp       string
	Message         string
}

func chatTemplateData(event StatusChangeEvent) chatTemplateField {
	return chatTemplateField{
		DeviceID:        event.Device.ID,
		DeviceName:      event.Device.Name,
		DeviceType:      event.Device.Type,
		DashboardName:   event.Device.DashboardName,
		PanelName:       event.Device.PanelName,
		TargetID:        event.TargetID,
		IP:              event.IP,
		PreviousStatus:  event.PrevStatus,
		NewStatus:       event.NewStatus,
		PreviousQuality: string(event.PrevQuality),
		NewQuality:      string(event.NewQuality),
		Timestamp:       event.Timestamp.Format(time.RFC3339),
		Message:         chatMessageText(event),
	}
}

// chatTemplateFuncs exposes a "json" helper so custom body templates can
// safely embed arbitrary field values into a JSON body without hand-rolling
// escaping, e.g.: {"text": {{json .Message}}}.
var chatTemplateFuncs = template.FuncMap{
	"json": func(v any) (string, error) {
		b, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		return string(b), nil
	},
}
