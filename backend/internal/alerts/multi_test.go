package alerts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"pinger/backend/internal/config"
	"pinger/backend/internal/domain"
)

func TestMultiNotifierEnabledReflectsCurrentSettings(t *testing.T) {
	t.Parallel()

	multi := NewMultiNotifier(config.AlertsConfig{}, NotificationSettings{})
	if multi.Enabled() {
		t.Fatal("expected disabled with no webhook/chat/email configured")
	}

	multi.UpdateSettings(NotificationSettings{
		Chat: ChatSettings{Enabled: true, Provider: ProviderWebhook, WebhookURL: "http://127.0.0.1:0"},
	})
	if !multi.Enabled() {
		t.Fatal("expected enabled after UpdateSettings turns on chat")
	}

	multi.UpdateSettings(NotificationSettings{})
	if multi.Enabled() {
		t.Fatal("expected UpdateSettings to fully replace, not merge with, the previous settings")
	}
}

func TestMultiNotifierFansOutToChatChannel(t *testing.T) {
	t.Parallel()

	received := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		received <- struct{}{}
	}))
	defer server.Close()

	multi := NewMultiNotifier(config.AlertsConfig{}, NotificationSettings{
		Chat: ChatSettings{Enabled: true, Provider: ProviderWebhook, WebhookURL: server.URL},
	})

	multi.NotifyCriticalStatusChangeAsync(context.Background(), StatusChangeEvent{
		Device:    domain.Device{ID: 1, Name: "Router"},
		Timestamp: time.Now(),
	})

	select {
	case <-received:
	case <-time.After(2 * time.Second):
		t.Fatal("expected chat channel to receive the notification")
	}
}

func TestMultiNotifierUpdateSettingsAppliesImmediately(t *testing.T) {
	t.Parallel()

	firstHit := make(chan struct{}, 1)
	firstServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		firstHit <- struct{}{}
	}))
	defer firstServer.Close()

	secondHit := make(chan struct{}, 1)
	secondServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		secondHit <- struct{}{}
	}))
	defer secondServer.Close()

	multi := NewMultiNotifier(config.AlertsConfig{}, NotificationSettings{
		Chat: ChatSettings{Enabled: true, Provider: ProviderWebhook, WebhookURL: firstServer.URL},
	})
	multi.UpdateSettings(NotificationSettings{
		Chat: ChatSettings{Enabled: true, Provider: ProviderWebhook, WebhookURL: secondServer.URL},
	})

	multi.NotifyCriticalStatusChangeAsync(context.Background(), StatusChangeEvent{
		Device:    domain.Device{ID: 1, Name: "Router"},
		Timestamp: time.Now(),
	})

	select {
	case <-secondHit:
	case <-time.After(2 * time.Second):
		t.Fatal("expected updated webhook url to receive the notification")
	}

	select {
	case <-firstHit:
		t.Fatal("expected the old webhook url to no longer be used after UpdateSettings")
	case <-time.After(200 * time.Millisecond):
	}
}
