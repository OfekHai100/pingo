package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/config"
	"pinger/backend/internal/rollup"
	"pinger/backend/internal/sched"
)

type adaptiveStatusStub struct {
	status sched.AdaptiveStatus
}

func (s adaptiveStatusStub) AdaptiveStatus() sched.AdaptiveStatus {
	return s.status
}

type retentionStatusStub struct {
	status rollup.RetentionStatus
}

func (s retentionStatusStub) RetentionStatus() rollup.RetentionStatus {
	return s.status
}

func TestAdminProbeConfigHandlerReturnsLiveSchedulerStatus(t *testing.T) {
	gin.SetMode(gin.TestMode)
	provider := adaptiveStatusStub{status: sched.AdaptiveStatus{
		Enabled:     true,
		Mode:        "adaptive",
		TargetCount: 1115,
		Effective: config.EffectiveIntervals{
			UpSec: 20, FlickSec: 10, DownMinSec: 10, DownMaxSec: 60,
		},
	}}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/admin/probe-config", nil)

	adminProbeConfigHandler(provider, retentionStatusStub{status: rollup.RetentionStatus{
		Enabled:                true,
		AppDataBudgetBytes:     36 << 30,
		EffectiveRetentionDays: 30,
	}})(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["mode"] != "adaptive" || body["target_count"] != float64(1115) {
		t.Fatalf("unexpected response: %v", body)
	}
	retention, ok := body["retention"].(map[string]any)
	if !ok || retention["effective_retention_days"] != float64(30) {
		t.Fatalf("unexpected retention response: %v", body["retention"])
	}
}

func TestAdminProbeConfigHandlerRejectsUnavailableScheduler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/admin/probe-config", nil)

	adminProbeConfigHandler(nil, nil)(ctx)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
}
