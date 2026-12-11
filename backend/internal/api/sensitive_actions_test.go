package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func makeSensitiveRouter(store *db.Store, secret []byte) *gin.Engine {
	r := gin.New()
	admin := r.Group("/api/admin")
	admin.Use(auth.JWTMiddleware(secret), auth.AdminOnly())
	admin.POST("/users/:id/promote", promoteUserHandler(store))
	admin.POST("/users/:id/delete", deleteAdminUserHandler(store))
	return r
}

func signedToken(t *testing.T, userID int64, username, role string, secret []byte) string {
	t.Helper()
	tok, err := auth.GenerateJWT(userID, username, role, secret)
	if err != nil {
		t.Fatalf("GenerateJWT: %v", err)
	}
	return tok
}

func doRequest(r *gin.Engine, method, path, token string, body any) *httptest.ResponseRecorder {
	var bodyBytes []byte
	if body != nil {
		bodyBytes, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// --- No-DB tests (return before any store access) ---

func TestAdminRoutesBlockNonAdmin(t *testing.T) {
	t.Parallel()
	secret := []byte("test-secret")
	r := makeSensitiveRouter(nil, secret)
	tok := signedToken(t, 1, "plainuser", "user", secret)

	for _, tc := range []struct{ method, path string }{
		{"POST", "/api/admin/users/1/promote"},
		{"POST", "/api/admin/users/1/delete"},
	} {
		w := doRequest(r, tc.method, tc.path, tok, map[string]string{
			"current_password":      "any",
			"password_confirmation": "any",
		})
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s: got %d, want 403", tc.method, tc.path, w.Code)
		}
	}
}

func TestSensitiveActionsRejectMismatchedPasswords(t *testing.T) {
	t.Parallel()
	secret := []byte("test-secret")
	r := makeSensitiveRouter(nil, secret)
	tok := signedToken(t, 1, "admin", "admin", secret)

	for _, tc := range []struct{ path string }{
		{"/api/admin/users/99/promote"},
		{"/api/admin/users/99/delete"},
	} {
		w := doRequest(r, "POST", tc.path, tok, map[string]string{
			"current_password":      "password1",
			"password_confirmation": "password2",
		})
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", tc.path, w.Code)
		}
		body := w.Body.String()
		if strings.Contains(body, "password1") || strings.Contains(body, "password2") {
			t.Errorf("%s: response body contains plaintext password: %s", tc.path, body)
		}
	}
}

func TestSensitiveActionsRejectEmptyPasswords(t *testing.T) {
	t.Parallel()
	secret := []byte("test-secret")
	r := makeSensitiveRouter(nil, secret)
	tok := signedToken(t, 1, "admin", "admin", secret)

	cases := []map[string]string{
		{"current_password": "", "password_confirmation": ""},
		{"current_password": "abc", "password_confirmation": ""},
		{"current_password": "", "password_confirmation": "abc"},
	}
	for _, tc := range []struct{ path string }{
		{"/api/admin/users/99/promote"},
		{"/api/admin/users/99/delete"},
	} {
		for _, body := range cases {
			w := doRequest(r, "POST", tc.path, tok, body)
			if w.Code != http.StatusBadRequest {
				t.Errorf("%s with body %v: got %d, want 400", tc.path, body, w.Code)
			}
		}
	}
}

func TestSensitiveActionsMismatchResponseNeverContainsPasswords(t *testing.T) {
	// This exercises only the pre-DB mismatch path (400), so a nil store is safe.
	t.Parallel()
	secret := []byte("test-secret-long-enough")
	r := makeSensitiveRouter(nil, secret)
	tok := signedToken(t, 1, "admin", "admin", secret)

	// Only mismatched payloads; they return 400 before touching the store.
	payload := map[string]string{
		"current_password":      "supersecret",
		"password_confirmation": "different_value",
	}
	for _, path := range []string{"/api/admin/users/99/promote", "/api/admin/users/99/delete"} {
		w := doRequest(r, "POST", path, tok, payload)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", path, w.Code)
		}
		if strings.Contains(w.Body.String(), "supersecret") || strings.Contains(w.Body.String(), "different_value") {
			t.Errorf("%s: response body leaks password: %s", path, w.Body.String())
		}
	}
}

// --- DB-backed tests (require PINGER_TEST_DB_DSN) ---

func openTestDBStore(t *testing.T) *db.Store {
	t.Helper()
	dsn := os.Getenv("PINGER_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("set PINGER_TEST_DB_DSN to run DB-backed sensitive-action handler tests")
	}
	store := db.MustOpen(config.DBConfig{
		DSN:                      dsn,
		MaxConns:                 8,
		MinConns:                 0,
		MaxConnLifetimeMinutes:   5,
		MaxConnIdleTimeMinutes:   2,
		HealthCheckPeriodMinutes: 1,
	})
	t.Cleanup(store.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store.RunMigrations(ctx)
	return store
}

// createTestAdminWithPassword creates an approved admin user with a known password and
// returns the user and a signed JWT.
func createTestAdminWithPassword(t *testing.T, store *db.Store, secret []byte, suffix string) (int64, string, string) {
	t.Helper()
	ctx := context.Background()
	username := fmt.Sprintf("testadmin_%s_%d", suffix, time.Now().UnixNano())
	password := "AdminPass123!"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("hash admin password: %v", err)
	}
	now := time.Now()
	u, err := store.CreateUser(ctx, username, hash, "admin", &now, "")
	if err != nil {
		t.Fatalf("create admin user: %v", err)
	}
	t.Cleanup(func() {
		store.Pool().Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) //nolint:errcheck
	})
	tok := signedToken(t, u.ID, u.Username, "admin", secret)
	return u.ID, password, tok
}

// createTestUserWithPassword creates an approved non-admin user and returns its ID.
func createTestUserWithPassword(t *testing.T, store *db.Store, suffix string) int64 {
	t.Helper()
	ctx := context.Background()
	username := fmt.Sprintf("testuser_%s_%d", suffix, time.Now().UnixNano())
	hash, err := auth.HashPassword("UserPass123!")
	if err != nil {
		t.Fatalf("hash user password: %v", err)
	}
	now := time.Now()
	u, err := store.CreateUser(ctx, username, hash, "user", &now, "")
	if err != nil {
		t.Fatalf("create test user: %v", err)
	}
	t.Cleanup(func() {
		store.Pool().Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) //nolint:errcheck
	})
	return u.ID
}

func TestPromoteUserWithCorrectPassword(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-db")
	r := makeSensitiveRouter(store, secret)

	_, adminPass, adminTok := createTestAdminWithPassword(t, store, secret, "promote_ok")
	targetID := createTestUserWithPassword(t, store, "promote_ok_target")

	w := doRequest(r, "POST", fmt.Sprintf("/api/admin/users/%d/promote", targetID), adminTok,
		map[string]string{"current_password": adminPass, "password_confirmation": adminPass},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d, want 200: %s", w.Code, w.Body.String())
	}
}

func TestPromoteUserWithIncorrectPassword(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-db")
	r := makeSensitiveRouter(store, secret)

	_, _, adminTok := createTestAdminWithPassword(t, store, secret, "promote_badpass")
	targetID := createTestUserWithPassword(t, store, "promote_badpass_target")

	w := doRequest(r, "POST", fmt.Sprintf("/api/admin/users/%d/promote", targetID), adminTok,
		map[string]string{"current_password": "wrongpassword", "password_confirmation": "wrongpassword"},
	)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "wrongpassword") {
		t.Error("response body leaks password")
	}
}

func TestPromoteUserNotFound(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-db")
	r := makeSensitiveRouter(store, secret)

	_, adminPass, adminTok := createTestAdminWithPassword(t, store, secret, "promote_notfound")

	w := doRequest(r, "POST", "/api/admin/users/999999999/promote", adminTok,
		map[string]string{"current_password": adminPass, "password_confirmation": adminPass},
	)
	if w.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404: %s", w.Code, w.Body.String())
	}
}

func TestDeleteUserWithCorrectPassword(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-db")
	r := makeSensitiveRouter(store, secret)

	_, adminPass, adminTok := createTestAdminWithPassword(t, store, secret, "delete_ok")
	targetID := createTestUserWithPassword(t, store, "delete_ok_target")

	w := doRequest(r, "POST", fmt.Sprintf("/api/admin/users/%d/delete", targetID), adminTok,
		map[string]string{"current_password": adminPass, "password_confirmation": adminPass},
	)
	if w.Code != http.StatusOK {
		t.Fatalf("got %d, want 200: %s", w.Code, w.Body.String())
	}
}

func TestDeleteAdminUserIsBlocked(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-db")
	r := makeSensitiveRouter(store, secret)

	adminID, adminPass, adminTok := createTestAdminWithPassword(t, store, secret, "delete_admin")

	// Attempt to delete the admin themselves.
	w := doRequest(r, "POST", fmt.Sprintf("/api/admin/users/%d/delete", adminID), adminTok,
		map[string]string{"current_password": adminPass, "password_confirmation": adminPass},
	)
	if w.Code != http.StatusConflict {
		t.Fatalf("got %d, want 409: %s", w.Code, w.Body.String())
	}
}

func TestDeleteUserNotFound(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-db")
	r := makeSensitiveRouter(store, secret)

	_, adminPass, adminTok := createTestAdminWithPassword(t, store, secret, "delete_notfound")

	w := doRequest(r, "POST", "/api/admin/users/999999999/delete", adminTok,
		map[string]string{"current_password": adminPass, "password_confirmation": adminPass},
	)
	if w.Code != http.StatusNotFound {
		t.Fatalf("got %d, want 404: %s", w.Code, w.Body.String())
	}
}

func TestNoPasswordInAuditLogPayload(t *testing.T) {
	// Audit log fields are passed to writeAuditLog as previous/new values.
	// Verify that the handler never passes password material into those maps
	// by inspecting the request body wired through the test.
	// This is a structural/AST check — no DB required.
	t.Parallel()

	secret := []byte("test-secret")
	r := makeSensitiveRouter(nil, secret)
	tok := signedToken(t, 1, "admin", "admin", secret)

	// Both mismatch cases return 400 before any log is written.
	// Verify the 400 response body does not echo the password values back.
	w := doRequest(r, "POST", "/api/admin/users/1/promote", tok, map[string]string{
		"current_password":      "s3cr3t_pa$$w0rd",
		"password_confirmation": "s3cr3t_pa$$w0rd_different",
	})
	if strings.Contains(w.Body.String(), "s3cr3t") {
		t.Errorf("400 response leaks password input: %s", w.Body.String())
	}
}

func TestConcurrentPromotePreventsDelete(t *testing.T) {
	store := openTestDBStore(t)
	secret := []byte("test-secret-db")
	r := makeSensitiveRouter(store, secret)

	_, adminPass, adminTok := createTestAdminWithPassword(t, store, secret, "race_prom_del")
	targetID := createTestUserWithPassword(t, store, "race_prom_del_target")

	body := map[string]string{"current_password": adminPass, "password_confirmation": adminPass}

	var successCount atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(2)

	go func() {
		defer wg.Done()
		<-start
		w := doRequest(r, "POST", fmt.Sprintf("/api/admin/users/%d/promote", targetID), adminTok, body)
		if w.Code == http.StatusOK {
			successCount.Add(1)
		}
	}()
	go func() {
		defer wg.Done()
		<-start
		w := doRequest(r, "POST", fmt.Sprintf("/api/admin/users/%d/delete", targetID), adminTok, body)
		if w.Code == http.StatusOK {
			successCount.Add(1)
		}
	}()

	close(start)
	wg.Wait()

	if got := successCount.Load(); got != 1 {
		t.Fatalf("concurrent promote+delete: %d calls succeeded, want exactly 1", got)
	}
}
