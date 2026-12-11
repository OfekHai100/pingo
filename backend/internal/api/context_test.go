package api

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestDBReadContextHasFiveSecondDeadline(t *testing.T) {
	t.Parallel()

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/", nil)

	ctx, cancel := dbReadContext(c)
	defer cancel()

	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("expected db read context to have a deadline")
	}

	remaining := time.Until(deadline)
	if remaining <= 4*time.Second || remaining > dbReadTimeout {
		t.Fatalf("db read context deadline is %s away, want roughly %s", remaining, dbReadTimeout)
	}
}
