package alerts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pinger/backend/internal/domain"
)

func TestChatNotifierWebhookPostsMessageToDefaultField(t *testing.T) {
	t.Parallel()

	var got map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("decode payload: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	notifier := NewChatNotifier(ChatSettings{Enabled: true, Provider: ProviderWebhook, WebhookURL: server.URL})
	err := notifier.NotifyCriticalStatusChange(context.Background(), StatusChangeEvent{
		Device:     domain.Device{ID: 7, Name: "Core router"},
		IP:         "10.0.0.7",
		PrevStatus: domain.StatusUp,
		NewStatus:  domain.StatusDown,
		Timestamp:  time.Date(2026, 5, 20, 12, 34, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("notify status change: %v", err)
	}

	text, ok := got["text"]
	if !ok {
		t.Fatalf("payload missing default 'text' field: %+v", got)
	}
	for _, want := range []string{"Core router", "UP", "DOWN", "10.0.0.7"} {
		if !strings.Contains(text, want) {
			t.Fatalf("chat message %q missing %q", text, want)
		}
	}
}

func TestChatNotifierWebhookUsesCustomMessageField(t *testing.T) {
	t.Parallel()

	var got map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	notifier := NewChatNotifier(ChatSettings{Enabled: true, Provider: ProviderWebhook, WebhookURL: server.URL, MessageField: "content"})
	err := notifier.NotifyCriticalStatusChange(context.Background(), StatusChangeEvent{
		Device: domain.Device{Name: "Switch"},
	})
	if err != nil {
		t.Fatalf("notify status change: %v", err)
	}
	if _, ok := got["content"]; !ok {
		t.Fatalf("expected 'content' field, got %+v", got)
	}
}

func TestChatNotifierDisabledWithoutRequiredFields(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		settings ChatSettings
	}{
		{"toggle off", ChatSettings{Enabled: false, Provider: ProviderWebhook, WebhookURL: "http://example.com"}},
		{"webhook missing url", ChatSettings{Enabled: true, Provider: ProviderWebhook}},
		{"telegram missing token", ChatSettings{Enabled: true, Provider: ProviderTelegram, TelegramChatID: "123"}},
		{"telegram missing chat id", ChatSettings{Enabled: true, Provider: ProviderTelegram, TelegramBotToken: "abc"}},
		{"custom missing url", ChatSettings{Enabled: true, Provider: ProviderCustom, CustomBodyTemplate: "{}"}},
		{"custom missing template", ChatSettings{Enabled: true, Provider: ProviderCustom, CustomURL: "http://example.com"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			notifier := NewChatNotifier(tc.settings)
			if notifier.Enabled() {
				t.Fatal("expected notifier to be disabled")
			}
			if err := notifier.NotifyCriticalStatusChange(context.Background(), StatusChangeEvent{}); err != nil {
				t.Fatalf("disabled notifier returned error: %v", err)
			}
		})
	}
}

func TestChatNotifierReturnsErrorForNonSuccessStatus(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "try later", http.StatusBadGateway)
	}))
	defer server.Close()

	notifier := NewChatNotifier(ChatSettings{Enabled: true, Provider: ProviderWebhook, WebhookURL: server.URL})
	err := notifier.NotifyCriticalStatusChange(context.Background(), StatusChangeEvent{
		Device: domain.Device{ID: 1, Name: "Router"},
	})
	if err == nil {
		t.Fatal("expected non-success response to return an error")
	}
}

func TestChatNotifierTelegramPostsToSendMessageEndpoint(t *testing.T) {
	t.Parallel()

	var gotPath string
	var gotBody map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	notifier := NewChatNotifier(ChatSettings{
		Enabled:          true,
		Provider:         ProviderTelegram,
		TelegramBaseURL:  server.URL,
		TelegramBotToken: "123:ABC",
		TelegramChatID:   "-100999",
	})
	err := notifier.NotifyCriticalStatusChange(context.Background(), StatusChangeEvent{
		Device: domain.Device{Name: "Core router"},
	})
	if err != nil {
		t.Fatalf("notify status change: %v", err)
	}

	if gotPath != "/bot123:ABC/sendMessage" {
		t.Fatalf("path = %q, want /bot123:ABC/sendMessage", gotPath)
	}
	if gotBody["chat_id"] != "-100999" {
		t.Fatalf("chat_id = %q, want -100999", gotBody["chat_id"])
	}
	if !strings.Contains(gotBody["text"], "Core router") {
		t.Fatalf("text missing device name: %q", gotBody["text"])
	}
}

func TestChatNotifierTelegramDefaultsToPublicAPI(t *testing.T) {
	t.Parallel()

	notifier := NewChatNotifier(ChatSettings{
		Enabled:          true,
		Provider:         ProviderTelegram,
		TelegramBotToken: "123:ABC",
		TelegramChatID:   "1",
	})
	_, url, _, _, err := notifier.buildTelegramRequest(StatusChangeEvent{})
	if err != nil {
		t.Fatalf("build telegram request: %v", err)
	}
	if !strings.HasPrefix(url, "https://api.telegram.org/bot123:ABC/sendMessage") {
		t.Fatalf("url = %q, want default api.telegram.org base", url)
	}
}

func TestChatNotifierCustomRendersTemplateAndHeaders(t *testing.T) {
	t.Parallel()

	var gotMethod, gotAuth, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotAuth = r.Header.Get("Authorization")
		body := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	notifier := NewChatNotifier(ChatSettings{
		Enabled:            true,
		Provider:           ProviderCustom,
		CustomMethod:       "put",
		CustomURL:          server.URL,
		CustomHeaders:      map[string]string{"Authorization": "Bearer secret-token"},
		CustomBodyTemplate: `{"device": {{json .DeviceName}}, "status": {{json .NewStatus}}}`,
	})
	err := notifier.NotifyCriticalStatusChange(context.Background(), StatusChangeEvent{
		Device:    domain.Device{Name: "Core router"},
		NewStatus: domain.StatusDown,
	})
	if err != nil {
		t.Fatalf("notify status change: %v", err)
	}

	if gotMethod != http.MethodPut {
		t.Fatalf("method = %q, want PUT (custom method should be normalized to uppercase)", gotMethod)
	}
	if gotAuth != "Bearer secret-token" {
		t.Fatalf("Authorization header = %q", gotAuth)
	}

	var decoded map[string]string
	if err := json.Unmarshal([]byte(gotBody), &decoded); err != nil {
		t.Fatalf("rendered body is not valid JSON: %v (body=%s)", err, gotBody)
	}
	if decoded["device"] != "Core router" || decoded["status"] != domain.StatusDown {
		t.Fatalf("decoded body = %+v", decoded)
	}
}
