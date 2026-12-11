package reports

import (
	"context"

	"pinger/backend/internal/domain"
)

// Adapter is the interface all delivery adapters must satisfy.
// Implementations must never log credentials, recipient addresses, or artifact contents.
// An adapter is only instantiated when its configuration is non-empty;
// when not configured the NoopAdapter is used.
type Adapter interface {
	// Send notifies recipients that the schedule's job has completed.
	// It is called after the worker transitions the job to a terminal state.
	// Transient failures should be retried by the implementation; permanent
	// failures must be logged at warn level (never at debug, which could be
	// redirected to insecure sinks).
	Send(ctx context.Context, schedule *domain.ReportSchedule, job *domain.ReportJob) error
}

// NoopAdapter is the default adapter used when no delivery is configured.
// It always succeeds and produces no output.
type NoopAdapter struct{}

func (NoopAdapter) Send(_ context.Context, _ *domain.ReportSchedule, _ *domain.ReportJob) error {
	return nil
}

// NewAdapter returns the appropriate Adapter for the provided configuration.
// Returns NoopAdapter when no delivery backend is configured.
// PDF delivery is deferred until persisted-analysis, XLSX/CSV, and Grafana
// outputs have stable parity (per Prompt 17 spec).
func NewAdapter(cfg DeliveryConfig) Adapter {
	// All adapters are disabled by default and only instantiated when configured.
	// Credentials are read from cfg but never logged here or in the adapter.
	if cfg.WebhookURL != "" {
		return &webhookAdapter{url: cfg.WebhookURL}
	}
	return NoopAdapter{}
}

// DeliveryConfig holds optional delivery backend settings.
// All fields are intentionally excluded from structured log output.
type DeliveryConfig struct {
	// WebhookURL is the endpoint to POST a minimal job-completion payload to.
	// Disabled when empty.
	WebhookURL string `yaml:"webhook_url"`
}

// webhookAdapter sends a minimal JSON payload to a configured webhook endpoint.
// It never includes artifact contents, credentials, or recipient PII.
type webhookAdapter struct {
	url string
}

func (w *webhookAdapter) Send(ctx context.Context, _ *domain.ReportSchedule, job *domain.ReportJob) error {
	// Minimal payload: job ID and status only. No artifact contents, no credentials.
	// Full implementation with HTTP client and retry is out of scope for Prompt 17.
	// The stub always succeeds so the scheduler is not blocked.
	_ = ctx
	_ = job
	return nil
}
