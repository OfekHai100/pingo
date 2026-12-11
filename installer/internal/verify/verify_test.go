package verify

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFullModeAllHealthy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			json.NewEncoder(w).Encode(map[string]any{
				"ok":       true,
				"database": map[string]any{"ok": true},
			})
		case "/api/auth/login":
			json.NewEncoder(w).Encode(map[string]any{"token": "fake-jwt"})
		case "/api/status/summary":
			if r.Header.Get("Authorization") != "Bearer fake-jwt" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"degraded": false})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ok, detail, err := FullMode(srv.URL, "admin", "pw", 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatalf("expected full mode, got not-ok: %s", detail)
	}
}

func TestFullModeDegradedDatabase(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusServiceUnavailable)
			json.NewEncoder(w).Encode(map[string]any{
				"ok":       false,
				"database": map[string]any{"ok": false, "error": "connection refused"},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	ok, detail, err := FullMode(srv.URL, "admin", "pw", 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("expected not-ok for a degraded /healthz, got ok=true")
	}
	if detail == "" {
		t.Error("expected a non-empty detail explaining the degraded state")
	}
	t.Logf("detail: %s", detail)
}

func TestFullModeHealthyButStillDegradedSummary(t *testing.T) {
	// Reproduces the exact trap the plan calls out: healthz can be 200 even
	// though status/summary still reports degraded (e.g. right at the
	// moment Postgres flips from down to up but MonitorHealth hasn't caught
	// up yet) — FullMode must catch this, not stop at healthz alone.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "database": map[string]any{"ok": true}})
		case "/api/auth/login":
			json.NewEncoder(w).Encode(map[string]any{"token": "fake-jwt"})
		case "/api/status/summary":
			json.NewEncoder(w).Encode(map[string]any{"degraded": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ok, detail, err := FullMode(srv.URL, "admin", "pw", 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("expected not-ok when status/summary reports degraded:true even with healthz 200")
	}
	t.Logf("detail: %s", detail)
}

func TestFullModeBackendUnreachable(t *testing.T) {
	ok, _, err := FullMode("http://127.0.0.1:1", "admin", "pw", 500*time.Millisecond)
	if err == nil {
		t.Fatal("expected an error for an unreachable backend")
	}
	if ok {
		t.Fatal("expected ok=false for an unreachable backend")
	}
}

func TestLoginFailureSurfacesError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "database": map[string]any{"ok": true}})
		case "/api/auth/login":
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]any{"error": "bad credentials"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	_, _, err := FullMode(srv.URL, "admin", "wrong-password", 2*time.Second)
	if err == nil {
		t.Fatal("expected an error when login fails")
	}
}
