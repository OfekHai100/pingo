package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	"pinger/backend/internal/domain"
)

func TestEmailNotifierSendsAlertEmail(t *testing.T) {
	t.Parallel()

	var gotFrom string
	var gotTo []string
	var gotMsg string
	stub := func(cfg EmailSettings, from string, to []string, msg []byte) error {
		gotFrom = from
		gotTo = to
		gotMsg = string(msg)
		return nil
	}

	cfg := EmailSettings{
		SMTPHost: "mail.internal.example",
		SMTPPort: 25,
		From:     "pingo@example.com",
		To:       []string{"noc@example.com", "oncall@example.com"},
	}
	notifier := newEmailNotifierWithSender(cfg, stub)

	eventTime := time.Date(2026, 5, 20, 12, 34, 0, 0, time.UTC)
	err := notifier.NotifyCriticalStatusChange(context.Background(), StatusChangeEvent{
		Device:     domain.Device{ID: 7, Name: "Core router"},
		TargetID:   11,
		IP:         "10.0.0.7",
		PrevStatus: domain.StatusUp,
		NewStatus:  domain.StatusDown,
		Timestamp:  eventTime,
	})
	if err != nil {
		t.Fatalf("notify status change: %v", err)
	}

	if gotFrom != cfg.From {
		t.Fatalf("from = %q, want %q", gotFrom, cfg.From)
	}
	if len(gotTo) != 2 || gotTo[0] != "noc@example.com" {
		t.Fatalf("to = %+v", gotTo)
	}
	if !strings.Contains(gotMsg, "Subject: [Pingo] Core router is DOWN") {
		t.Fatalf("message missing subject: %s", gotMsg)
	}
	if !strings.Contains(gotMsg, "10.0.0.7") {
		t.Fatalf("message missing ip: %s", gotMsg)
	}
}

func TestEmailNotifierDisabledWithoutRecipients(t *testing.T) {
	t.Parallel()

	notifier := NewEmailNotifier(EmailSettings{SMTPHost: "mail.internal.example", From: "pingo@example.com"})
	if notifier.Enabled() {
		t.Fatal("expected notifier to be disabled without recipients")
	}
	if err := notifier.NotifyCriticalStatusChange(context.Background(), StatusChangeEvent{}); err != nil {
		t.Fatalf("disabled notifier returned error: %v", err)
	}
}

func TestEmailNotifierPropagatesSendError(t *testing.T) {
	t.Parallel()

	stub := func(cfg EmailSettings, from string, to []string, msg []byte) error {
		return context.DeadlineExceeded
	}
	notifier := newEmailNotifierWithSender(EmailSettings{
		SMTPHost: "mail.internal.example",
		From:     "pingo@example.com",
		To:       []string{"noc@example.com"},
	}, stub)

	err := notifier.NotifyCriticalStatusChange(context.Background(), StatusChangeEvent{
		Device: domain.Device{ID: 1, Name: "Router"},
	})
	if err == nil {
		t.Fatal("expected send error to propagate")
	}
}
