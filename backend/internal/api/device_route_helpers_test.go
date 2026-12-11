package api

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/domain"
)

type routeMetadataStoreStub struct {
	contextErr error
}

func (s *routeMetadataStoreStub) MonitoredHopMetaForUser(
	ctx context.Context,
	_ int64,
	_ bool,
	ips []string,
) (map[string]domain.OneBefore, error) {
	s.contextErr = ctx.Err()
	result := make(map[string]domain.OneBefore, len(ips))
	for _, ip := range ips {
		result[ip] = domain.OneBefore{Address: ip, IsMonitored: true}
	}
	return result, nil
}

func TestMergeOneBeforeUsesLiveMonitoredStatus(t *testing.T) {
	t.Parallel()

	targetID := int64(42)
	got := mergeOneBeforeWithMonitoredData(
		&domain.OneBefore{Address: "10.0.0.1", IsMonitored: false},
		map[string]domain.OneBefore{
			"10.0.0.1": {
				Address:     "10.0.0.1",
				IsMonitored: true,
				Status:      domain.StatusDown,
				TargetID:    &targetID,
				DeviceName:  "Core Router",
			},
		},
	)

	if got == nil || !got.IsMonitored {
		t.Fatal("expected hop to be marked monitored")
	}
	if got.Status != domain.StatusDown || got.IsFlapping {
		t.Fatalf("status metadata = %+v, want DOWN and not flapping", got)
	}
	if got.DeviceName != "Core Router" {
		t.Fatalf("device name = %q, want visible device name", got.DeviceName)
	}
}

func TestDeriveOneBeforeReturnsLastReachableHopMetadata(t *testing.T) {
	t.Parallel()

	targetID := int64(42)
	metadata := map[string]domain.OneBefore{
		"10.0.0.254": {
			Address:     "10.0.0.254",
			IsMonitored: true,
			Status:      domain.StatusUp,
			TargetID:    &targetID,
		},
	}

	got := deriveOneBeforeFromHops([]string{"10.0.0.1", "10.0.0.254"}, "10.0.0.99", metadata)
	if got == nil {
		t.Fatal("expected a one-before hop")
	}
	if got.Address != "10.0.0.254" || !got.IsMonitored || got.Status != domain.StatusUp {
		t.Fatalf("one-before metadata = %+v", got)
	}
}

func TestDeriveOneBeforeReturnsNilWhenDestinationWasReached(t *testing.T) {
	t.Parallel()

	got := deriveOneBeforeFromHops([]string{"10.0.0.1", "10.0.0.99"}, "10.0.0.99", nil)
	if got != nil {
		t.Fatalf("one-before = %+v, want nil after reaching destination", got)
	}
}

func TestRouteMetadataGetsFreshDatabaseContextAfterTraceDelay(t *testing.T) {
	t.Parallel()

	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/api/targets/1/route", nil)

	// Reproduce the old failure mode: the context created before traceroute has
	// expired, while the HTTP request itself is still alive.
	preTraceCtx, cancel := context.WithTimeout(c.Request.Context(), time.Millisecond)
	defer cancel()
	<-preTraceCtx.Done()

	store := &routeMetadataStoreStub{}
	metadata, err := loadRouteMonitoringMetadata(c, store, 1, false, []string{"172.20.5.1"})
	if err != nil {
		t.Fatalf("loadRouteMonitoringMetadata() error = %v", err)
	}
	if store.contextErr != nil {
		t.Fatalf("metadata lookup received expired context: %v", store.contextErr)
	}
	if !metadata["172.20.5.1"].IsMonitored {
		t.Fatal("expected monitored metadata from lookup")
	}
}
