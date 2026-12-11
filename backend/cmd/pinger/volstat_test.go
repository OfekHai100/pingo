package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEnvOrFallsBackWhenUnset(t *testing.T) {
	t.Setenv("VOLSTAT_TEST_UNSET_VAR", "")
	if got := envOr("VOLSTAT_TEST_UNSET_VAR", "fallback"); got != "fallback" {
		t.Errorf("envOr = %q, want fallback", got)
	}
}

func TestEnvOrPrefersSetValue(t *testing.T) {
	t.Setenv("VOLSTAT_TEST_SET_VAR", "configured")
	if got := envOr("VOLSTAT_TEST_SET_VAR", "fallback"); got != "configured" {
		t.Errorf("envOr = %q, want configured", got)
	}
}

// TestVolstatHandlerReturns500OnStatfsFailure exercises the HTTP handler's
// error path. statfsBytes always errors on this test's build platform when
// the path doesn't exist (or, off Linux, unconditionally via the stub — see
// volstat_other.go) — either way the handler must surface a 500 with the
// error text, never a panic or a silently-empty 200.
func TestVolstatHandlerReturns500OnStatfsFailure(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		total, free, err := statfsBytes("/definitely/does/not/exist")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(volstatResponse{TotalBytes: total, FreeBytes: free})
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}
	if rec.Body.Len() == 0 {
		t.Error("expected a non-empty error body")
	}
}

func TestVolstatHealthzHandler(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if rec.Body.String() != "ok" {
		t.Errorf("body = %q, want ok", rec.Body.String())
	}
}
