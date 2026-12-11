package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/sched"
	"pinger/backend/internal/ws"
)

type fakeDBPinger struct {
	err error
}

func (f fakeDBPinger) Ping(context.Context) error {
	return f.err
}

type fakeSchedulerReporter struct {
	status sched.HealthStatus
}

func (f fakeSchedulerReporter) Health(time.Time) sched.HealthStatus {
	return f.status
}

type fakeHubReporter struct {
	status ws.HealthStatus
}

func (f fakeHubReporter) Health() ws.HealthStatus {
	return f.status
}

func TestHealthzHandlerReturnsOKWhenDependenciesHealthy(t *testing.T) {
	gin.SetMode(gin.TestMode)

	recorder := httptest.NewRecorder()
	_, router := gin.CreateTestContext(recorder)

	handler := healthzHandler(
		context.Background(),
		fakeDBPinger{},
		fakeSchedulerReporter{status: sched.HealthStatus{Healthy: true, Running: true, StaleAfter: time.Minute}},
		fakeHubReporter{status: ws.HealthStatus{Healthy: true, Running: true}},
	)
	router.GET("/healthz", handler)

	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestHealthzHandlerReturnsServiceUnavailableWhenSchedulerUnhealthy(t *testing.T) {
	gin.SetMode(gin.TestMode)

	recorder := httptest.NewRecorder()
	_, router := gin.CreateTestContext(recorder)

	handler := healthzHandler(
		context.Background(),
		fakeDBPinger{err: errors.New("db down")},
		fakeSchedulerReporter{status: sched.HealthStatus{Healthy: false, Running: false, Reason: "scheduler not running", StaleAfter: time.Minute}},
		fakeHubReporter{status: ws.HealthStatus{Healthy: true, Running: true}},
	)
	router.GET("/healthz", handler)

	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}
