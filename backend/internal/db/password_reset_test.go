package db

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDenyPasswordResetRequestChecksRowsAffected(t *testing.T) {
	t.Parallel()
	if !functionCalls(t, "password_reset.go", "DenyPasswordResetRequest", "RowsAffected") {
		t.Fatal("DenyPasswordResetRequest must inspect RowsAffected() to detect missing/already-resolved rows")
	}
}

// TestConcurrentDenyPasswordResetOnlyOneSucceeds fires multiple concurrent
// DenyPasswordResetRequest calls and asserts exactly one wins.
func TestConcurrentDenyPasswordResetOnlyOneSucceeds(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	username := fmt.Sprintf("deny_concurrent_%d", time.Now().UnixNano())
	// Create an approved user so CreatePasswordResetRequest succeeds.
	now := time.Now()
	u, err := store.CreateUser(ctx, username, []byte("hash"), "user", &now, "")
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	t.Cleanup(func() {
		store.pool.Exec(context.Background(), `DELETE FROM password_reset_requests WHERE user_id = $1`, u.ID) //nolint:errcheck
		store.pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID)                       //nolint:errcheck
	})

	req, err := store.CreatePasswordResetRequest(ctx, u.ID, u.Username, "")
	if err != nil {
		t.Fatalf("create password reset request: %v", err)
	}

	const goroutines = 5
	var (
		successCount atomic.Int32
		wg           sync.WaitGroup
		start        = make(chan struct{})
	)
	wg.Add(goroutines)
	for range goroutines {
		go func() {
			defer wg.Done()
			<-start
			if err := store.DenyPasswordResetRequest(ctx, req.ID); err == nil {
				successCount.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got := successCount.Load(); got != 1 {
		t.Fatalf("DenyPasswordResetRequest concurrent: %d calls succeeded, want exactly 1", got)
	}
}
