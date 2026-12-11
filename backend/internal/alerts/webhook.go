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
	"time"

	"pinger/backend/internal/config"
	"pinger/backend/internal/domain"
)

const (
	defaultCallbackTimeout = 5 * time.Second
	statusChangeEventType  = "critical_device_status_change"
)

type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

type Notifier struct {
	callbackURL string
	httpClient  HTTPDoer
	timeout     time.Duration
}

type StatusChangeEvent struct {
	Device      domain.Device
	TargetID    int64
	IP          string
	PrevStatus  string
	NewStatus   string
	PrevQuality domain.QualityLevel
	NewQuality  domain.QualityLevel
	Timestamp   time.Time
}

type statusChangePayload struct {
	EventType       string `json:"event_type"`
	Message         string `json:"message"`
	DeviceID        int64  `json:"device_id"`
	DeviceName      string `json:"device_name"`
	DeviceType      string `json:"device_type"`
	DashboardID     int64  `json:"dashboard_id,omitempty"`
	DashboardName   string `json:"dashboard_name,omitempty"`
	PanelID         int64  `json:"panel_id,omitempty"`
	PanelName       string `json:"panel_name,omitempty"`
	TargetID        int64  `json:"target_id"`
	IP              string `json:"ip"`
	PreviousStatus  string `json:"previous_status"`
	NewStatus       string `json:"new_status"`
	PreviousQuality string `json:"previous_quality"`
	NewQuality      string `json:"new_quality"`
	Timestamp       string `json:"timestamp"`
}

func NewNotifier(cfg config.AlertsConfig) *Notifier {
	return NewNotifierWithClient(cfg, http.DefaultClient)
}

func NewNotifierWithClient(cfg config.AlertsConfig, client HTTPDoer) *Notifier {
	callbackURL := strings.TrimSpace(cfg.CallbackURL)
	if client == nil {
		client = http.DefaultClient
	}
	return &Notifier{
		callbackURL: callbackURL,
		httpClient:  client,
		timeout:     defaultCallbackTimeout,
	}
}

func (n *Notifier) Enabled() bool {
	return n != nil && n.callbackURL != ""
}

func (n *Notifier) NotifyCriticalStatusChange(ctx context.Context, event StatusChangeEvent) error {
	if !n.Enabled() {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now()
	}

	payload := buildStatusChangePayload(event)
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal status change payload: %w", err)
	}

	requestCtx, cancel := context.WithTimeout(ctx, n.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, n.callbackURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create status change request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "pingo-pinger/1.0")

	resp, err := n.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("post status change callback: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		responseBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("status change callback returned %d: %s", resp.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	return nil
}

func (n *Notifier) NotifyCriticalStatusChangeAsync(ctx context.Context, event StatusChangeEvent) {
	if !n.Enabled() {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	go func() {
		if err := n.NotifyCriticalStatusChange(context.WithoutCancel(ctx), event); err != nil {
			log.Printf("alerts: failed to send critical device status change for device %d: %v", event.Device.ID, err)
		}
	}()
}

func buildStatusChangePayload(event StatusChangeEvent) statusChangePayload {
	prevQuality := string(domain.NormalizeQuality(event.PrevQuality))
	newQuality := string(domain.NormalizeQuality(event.NewQuality))
	message := fmt.Sprintf("%s changed from %s to %s", event.Device.Name, event.PrevStatus, event.NewStatus)
	return statusChangePayload{
		EventType:       statusChangeEventType,
		Message:         message,
		DeviceID:        event.Device.ID,
		DeviceName:      event.Device.Name,
		DeviceType:      event.Device.Type,
		DashboardID:     event.Device.DashboardID,
		DashboardName:   event.Device.DashboardName,
		PanelID:         event.Device.PanelID,
		PanelName:       event.Device.PanelName,
		TargetID:        event.TargetID,
		IP:              event.IP,
		PreviousStatus:  event.PrevStatus,
		NewStatus:       event.NewStatus,
		PreviousQuality: prevQuality,
		NewQuality:      newQuality,
		Timestamp:       event.Timestamp.Format(time.RFC3339),
	}
}
