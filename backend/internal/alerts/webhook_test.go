package alerts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"pinger/backend/internal/config"
	"pinger/backend/internal/domain"
)

func TestNotifierPostsCriticalStatusChangePayload(t *testing.T) {
	t.Parallel()

	var gotPayload statusChangePayload
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Fatalf("content-type = %q, want application/json", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
			t.Fatalf("decode payload: %v", err)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	notifier := NewNotifier(config.AlertsConfig{CallbackURL: server.URL})
	eventTime := time.Date(2026, 5, 20, 12, 34, 56, 0, time.UTC)
	err := notifier.NotifyCriticalStatusChange(context.Background(), StatusChangeEvent{
		Device: domain.Device{
			ID:            7,
			Name:          "Core router",
			Type:          "Router",
			PanelID:       3,
			PanelName:     "Backbone",
			DashboardID:   2,
			DashboardName: "NOC",
		},
		TargetID:    11,
		IP:          "10.0.0.7",
		PrevStatus:  domain.StatusUp,
		NewStatus:   domain.StatusDown,
		PrevQuality: domain.QualityGood,
		NewQuality:  domain.QualityBad,
		Timestamp:   eventTime,
	})
	if err != nil {
		t.Fatalf("notify status change: %v", err)
	}

	if gotPayload.EventType != statusChangeEventType {
		t.Fatalf("event_type = %q, want %q", gotPayload.EventType, statusChangeEventType)
	}
	if gotPayload.DeviceID != 7 || gotPayload.DeviceName != "Core router" {
		t.Fatalf("device payload = %+v", gotPayload)
	}
	if gotPayload.PreviousStatus != domain.StatusUp || gotPayload.NewStatus != domain.StatusDown {
		t.Fatalf("status payload = %+v", gotPayload)
	}
	if gotPayload.PreviousQuality != string(domain.QualityGood) || gotPayload.NewQuality != string(domain.QualityBad) {
		t.Fatalf("quality payload = %+v", gotPayload)
	}
	if gotPayload.Timestamp != eventTime.Format(time.RFC3339) {
		t.Fatalf("timestamp = %q, want %q", gotPayload.Timestamp, eventTime.Format(time.RFC3339))
	}
}

func TestNotifierDisabledWithoutCallbackURL(t *testing.T) {
	t.Parallel()

	notifier := NewNotifier(config.AlertsConfig{})
	if notifier.Enabled() {
		t.Fatal("expected notifier to be disabled without callback URL")
	}
	if err := notifier.NotifyCriticalStatusChange(context.Background(), StatusChangeEvent{}); err != nil {
		t.Fatalf("disabled notifier returned error: %v", err)
	}
}

func TestNotifierReturnsErrorForNonSuccessStatus(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "try later", http.StatusBadGateway)
	}))
	defer server.Close()

	notifier := NewNotifier(config.AlertsConfig{CallbackURL: server.URL})
	err := notifier.NotifyCriticalStatusChange(context.Background(), StatusChangeEvent{
		Device:    domain.Device{ID: 1, Name: "Router"},
		TargetID:  1,
		IP:        "10.0.0.1",
		Timestamp: time.Now(),
	})
	if err == nil {
		t.Fatal("expected non-success response to return an error")
	}
}
