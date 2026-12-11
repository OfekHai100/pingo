package auth

import (
	"testing"

	"github.com/gin-gonic/gin"
)

func TestGetUserIDReturnsZeroWhenMissingOrWrongType(t *testing.T) {
	t.Parallel()

	c, _ := gin.CreateTestContext(nil)
	if got := GetUserID(c); got != 0 {
		t.Fatalf("GetUserID() without context value = %d, want 0", got)
	}

	c.Set(CtxUserID, "not-an-int64")
	if got := GetUserID(c); got != 0 {
		t.Fatalf("GetUserID() with wrong type = %d, want 0", got)
	}

	c.Set(CtxUserID, int64(42))
	if got := GetUserID(c); got != 42 {
		t.Fatalf("GetUserID() with int64 = %d, want 42", got)
	}
}

func TestGetUsernameReturnsEmptyWhenMissingOrWrongType(t *testing.T) {
	t.Parallel()

	c, _ := gin.CreateTestContext(nil)
	if got := GetUsername(c); got != "" {
		t.Fatalf("GetUsername() without context value = %q, want empty string", got)
	}

	c.Set(CtxUsername, int64(42))
	if got := GetUsername(c); got != "" {
		t.Fatalf("GetUsername() with wrong type = %q, want empty string", got)
	}

	c.Set(CtxUsername, "alice")
	if got := GetUsername(c); got != "alice" {
		t.Fatalf("GetUsername() with string = %q, want alice", got)
	}
}
