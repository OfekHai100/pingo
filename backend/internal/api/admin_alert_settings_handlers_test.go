package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/alerts"
)

type fakeAlertSettingsStore struct {
	settings alerts.NotificationSettings
	saved    *alerts.NotificationSettings
	getErr   error
	saveErr  error
}

func (f *fakeAlertSettingsStore) GetAlertNotificationSettings(ctx context.Context) (alerts.NotificationSettings, error) {
	if f.getErr != nil {
		return alerts.NotificationSettings{}, f.getErr
	}
	return f.settings, nil
}

func (f *fakeAlertSettingsStore) SaveAlertNotificationSettings(ctx context.Context, settings alerts.NotificationSettings) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saved = &settings
	return nil
}

type fakeAlertSettingsUpdater struct {
	applied *alerts.NotificationSettings
}

func (f *fakeAlertSettingsUpdater) UpdateAlertSettings(settings alerts.NotificationSettings) {
	f.applied = &settings
}

func testGinContext(method, path string, body any) (*httptest.ResponseRecorder, *gin.Context) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)

	var reader *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	ctx.Request = req
	return recorder, ctx
}

func TestAdminAlertSettingsGetHandlerMasksSecrets(t *testing.T) {
	store := &fakeAlertSettingsStore{settings: alerts.NotificationSettings{
		Chat: alerts.ChatSettings{
			Enabled: true, Provider: alerts.ProviderTelegram,
			TelegramBotToken: "super-secret-token", TelegramChatID: "-100999",
		},
		Email: alerts.EmailSettings{
			Enabled: true, SMTPHost: "mail.internal.example", From: "pingo@example.com",
			To: []string{"noc@example.com"}, Password: "hunter2",
		},
	}}

	recorder, ctx := testGinContext(http.MethodGet, "/api/admin/alert-settings", nil)
	adminAlertSettingsGetHandler(store)(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if strings.Contains(recorder.Body.String(), "super-secret-token") || strings.Contains(recorder.Body.String(), "hunter2") {
		t.Fatalf("response leaked a secret: %s", recorder.Body.String())
	}

	var resp alertSettingsResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !resp.Chat.HasBotToken || !resp.Email.HasPassword {
		t.Fatalf("expected has_bot_token and has_password flags set, got %+v", resp)
	}
}

func TestAdminAlertSettingsPutHandlerKeepsExistingSecretWhenBlank(t *testing.T) {
	store := &fakeAlertSettingsStore{settings: alerts.NotificationSettings{
		Chat: alerts.ChatSettings{
			Enabled: true, Provider: alerts.ProviderTelegram,
			TelegramBotToken: "existing-token", TelegramChatID: "-100999",
		},
	}}
	updater := &fakeAlertSettingsUpdater{}

	// Same as existing but TelegramChatID changed and TelegramBotToken left blank.
	body := alertSettingsRequest{Chat: alerts.ChatSettings{
		Enabled: true, Provider: alerts.ProviderTelegram, TelegramChatID: "-100111",
	}}
	recorder, ctx := testGinContext(http.MethodPut, "/api/admin/alert-settings", body)
	adminAlertSettingsPutHandler(store, updater)(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", recorder.Code, recorder.Body.String())
	}
	if store.saved == nil {
		t.Fatal("expected settings to be saved")
	}
	if store.saved.Chat.TelegramBotToken != "existing-token" {
		t.Fatalf("bot token = %q, want preserved existing-token", store.saved.Chat.TelegramBotToken)
	}
	if store.saved.Chat.TelegramChatID != "-100111" {
		t.Fatalf("chat id = %q, want updated value", store.saved.Chat.TelegramChatID)
	}
	if updater.applied == nil {
		t.Fatal("expected scheduler to be hot-updated")
	}
}

func TestAdminAlertSettingsPutHandlerValidatesRequiredFields(t *testing.T) {
	store := &fakeAlertSettingsStore{}
	body := alertSettingsRequest{Chat: alerts.ChatSettings{Enabled: true, Provider: alerts.ProviderTelegram}}
	recorder, ctx := testGinContext(http.MethodPut, "/api/admin/alert-settings", body)
	adminAlertSettingsPutHandler(store, nil)(ctx)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", recorder.Code, recorder.Body.String())
	}
	if store.saved != nil {
		t.Fatal("expected invalid settings not to be saved")
	}
}

func TestAdminAlertSettingsTestChatHandlerUsesExistingSecretAndFiresRequest(t *testing.T) {
	var gotPath string
	var gotBody map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	store := &fakeAlertSettingsStore{settings: alerts.NotificationSettings{
		Chat: alerts.ChatSettings{TelegramBotToken: "existing-token"},
	}}

	body := alerts.ChatSettings{
		Provider: alerts.ProviderTelegram, TelegramBaseURL: server.URL, TelegramChatID: "-100999",
		// TelegramBotToken deliberately blank: should fall back to the saved one.
	}
	recorder, ctx := testGinContext(http.MethodPost, "/api/admin/alert-settings/test-chat", body)
	adminAlertSettingsTestChatHandler(store)(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", recorder.Code, recorder.Body.String())
	}
	var result testAlertResult
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected success, got error=%q", result.Error)
	}
	if gotPath != "/bot"+"existing-token"+"/sendMessage" {
		t.Fatalf("path = %q, expected the existing token to be used", gotPath)
	}
	if gotBody["chat_id"] != "-100999" {
		t.Fatalf("chat_id = %q", gotBody["chat_id"])
	}
}

func TestAdminAlertSettingsTestChatHandlerReportsSendFailureAsSuccessFalse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer server.Close()

	store := &fakeAlertSettingsStore{}
	body := alerts.ChatSettings{
		Provider: alerts.ProviderWebhook, WebhookURL: server.URL,
	}
	recorder, ctx := testGinContext(http.MethodPost, "/api/admin/alert-settings/test-chat", body)
	adminAlertSettingsTestChatHandler(store)(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (send failures are reported in the body, not the HTTP status)", recorder.Code)
	}
	var result testAlertResult
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if result.Success || result.Error == "" {
		t.Fatalf("expected success=false with an error message, got %+v", result)
	}
}

func TestAdminAlertSettingsTestChatHandlerValidatesBeforeSending(t *testing.T) {
	store := &fakeAlertSettingsStore{}
	body := alerts.ChatSettings{Provider: alerts.ProviderWebhook} // missing webhook_url
	recorder, ctx := testGinContext(http.MethodPost, "/api/admin/alert-settings/test-chat", body)
	adminAlertSettingsTestChatHandler(store)(ctx)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestAdminAlertSettingsTestEmailHandlerValidatesRequiredFields(t *testing.T) {
	store := &fakeAlertSettingsStore{}
	body := alerts.EmailSettings{SMTPHost: "mail.internal.example"} // missing from/to
	recorder, ctx := testGinContext(http.MethodPost, "/api/admin/alert-settings/test-email", body)
	adminAlertSettingsTestEmailHandler(store)(ctx)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", recorder.Code, recorder.Body.String())
	}
}
