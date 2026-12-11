package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRegisterHandlerBlankUsernameReturns400(t *testing.T) {
	t.Parallel()

	// Inputs that are non-empty strings (so ShouldBindJSON succeeds) but
	// collapse to "" after TrimSpace — the invariant the handler enforces.
	cases := []struct {
		label string
		body  string
	}{
		{"single space", `{"username": " ",     "password": "hunter2"}`},
		{"tab only",     `{"username": "\t",    "password": "hunter2"}`},
		{"mixed ws",     `{"username": " \t ",  "password": "hunter2"}`},
	}

	gin.SetMode(gin.TestMode)

	for _, tc := range cases {
		tc := tc
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(
				http.MethodPost, "/api/auth/register",
				strings.NewReader(tc.body),
			)
			c.Request.Header.Set("Content-Type", "application/json")

			// nil store is intentional: the handler must return before reaching
			// any store call.  A nil-pointer panic here means a regression
			// introduced a store access before the blank-username guard.
			registerHandler(nil, nil)(c)

			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d (body: %s)", w.Code, http.StatusBadRequest, w.Body)
			}

			var resp map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("unmarshal response: %v", err)
			}
			if _, ok := resp["error"]; !ok {
				t.Errorf("response body has no 'error' field: %v", resp)
			}
		})
	}
}

// TestRegisterHandlerEmptyUsernameReturns400 covers the case where the JSON
// field is present but the empty string fails Gin's `binding:"required"` tag.
func TestRegisterHandlerEmptyUsernameReturns400(t *testing.T) {
	t.Parallel()

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(
		http.MethodPost, "/api/auth/register",
		strings.NewReader(`{"username": "", "password": "hunter2"}`),
	)
	c.Request.Header.Set("Content-Type", "application/json")

	registerHandler(nil, nil)(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d (body: %s)", w.Code, http.StatusBadRequest, w.Body)
	}
}
