package alerts

import (
	"context"
	"sync"

	"pinger/backend/internal/config"
)

type criticalChannel interface {
	Enabled() bool
	NotifyCriticalStatusChangeAsync(ctx context.Context, event StatusChangeEvent)
}

// MultiNotifier fans a critical status change out to every configured
// channel independently and concurrently; each channel is optional and
// no-ops when unconfigured. It satisfies the same interface as a single
// Notifier, so callers don't need to know how many channels are active.
//
// The webhook channel is fixed at construction (vendor/IT-configured via
// config.yaml). Chat and email are customer/admin-editable at runtime
// through the UI, so they're held behind a mutex and swapped in place by
// UpdateSettings — no scheduler restart needed for a saved change to apply.
type MultiNotifier struct {
	webhook *Notifier

	mu    sync.RWMutex
	chat  *ChatNotifier
	email *EmailNotifier
}

func NewMultiNotifier(cfg config.AlertsConfig, initial NotificationSettings) *MultiNotifier {
	return &MultiNotifier{
		webhook: NewNotifier(cfg),
		chat:    NewChatNotifier(initial.Chat),
		email:   NewEmailNotifier(initial.Email),
	}
}

// UpdateSettings atomically replaces the chat and email channels, applying
// an admin-saved settings change to the running scheduler immediately.
func (m *MultiNotifier) UpdateSettings(settings NotificationSettings) {
	if m == nil {
		return
	}
	chat := NewChatNotifier(settings.Chat)
	email := NewEmailNotifier(settings.Email)

	m.mu.Lock()
	m.chat = chat
	m.email = email
	m.mu.Unlock()
}

func (m *MultiNotifier) channels() []criticalChannel {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return []criticalChannel{m.webhook, m.chat, m.email}
}

func (m *MultiNotifier) Enabled() bool {
	if m == nil {
		return false
	}
	for _, c := range m.channels() {
		if c.Enabled() {
			return true
		}
	}
	return false
}

func (m *MultiNotifier) NotifyCriticalStatusChangeAsync(ctx context.Context, event StatusChangeEvent) {
	if m == nil {
		return
	}
	for _, c := range m.channels() {
		c.NotifyCriticalStatusChangeAsync(ctx, event)
	}
}
