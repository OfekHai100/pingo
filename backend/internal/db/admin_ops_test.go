package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pinger/backend/internal/config"
	"pinger/backend/internal/domain"
)

// --- AST-based structural checks (no DB required) ---

func TestApproveUserChecksRowsAffected(t *testing.T) {
	t.Parallel()
	if !functionCalls(t, "users.go", "ApproveUser", "RowsAffected") {
		t.Fatal("ApproveUser must inspect RowsAffected() to detect missing/already-approved rows")
	}
}

func TestDeleteUserChecksRowsAffected(t *testing.T) {
	t.Parallel()
	if !functionCalls(t, "users.go", "DeleteUser", "RowsAffected") {
		t.Fatal("DeleteUser must inspect RowsAffected() to detect missing rows")
	}
}

func TestPromoteApprovedNonAdminUserChecksRowsAffected(t *testing.T) {
	t.Parallel()
	if !functionCalls(t, "users.go", "PromoteApprovedNonAdminUser", "RowsAffected") {
		t.Fatal("PromoteApprovedNonAdminUser must inspect RowsAffected() to detect race conditions")
	}
}

func TestDeleteNonAdminUserChecksRowsAffected(t *testing.T) {
	t.Parallel()
	if !functionCalls(t, "users.go", "DeleteNonAdminUser", "RowsAffected") {
		t.Fatal("DeleteNonAdminUser must inspect RowsAffected() to detect race conditions")
	}
}

func TestRejectRegistrationUsesTransaction(t *testing.T) {
	t.Parallel()
	if !functionCalls(t, "users.go", "RejectRegistration", "Begin") {
		t.Fatal("RejectRegistration must use a transaction (Begin)")
	}
}

func TestRejectRegistrationInsertsHistoryInsideTransaction(t *testing.T) {
	t.Parallel()
	if !functionCalls(t, "users.go", "RejectRegistration", "Exec") {
		t.Fatal("RejectRegistration must call Exec (for history insert and delete) inside the transaction")
	}
}

// --- DB-backed concurrent tests (require PINGER_TEST_DB_DSN) ---

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("PINGER_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("set PINGER_TEST_DB_DSN to run PostgreSQL-backed concurrent admin tests")
	}
	store := MustOpen(config.DBConfig{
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

// createPendingUser inserts a user with no approved_at (pending registration).
func createPendingUser(t *testing.T, store *Store, username string) int64 {
	t.Helper()
	ctx := context.Background()
	u, err := store.CreateUser(ctx, username, []byte("hash"), "user", nil, "")
	if err != nil {
		t.Fatalf("create pending user: %v", err)
	}
	return u.ID
}

// TestConcurrentApproveRegistrationOnlyOneSucceeds fires multiple concurrent
// ApproveUser calls against the same pending user and asserts exactly one wins.
func TestConcurrentApproveRegistrationOnlyOneSucceeds(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	userID := createPendingUser(t, store, fmt.Sprintf("approve_concurrent_%d", time.Now().UnixNano()))
	t.Cleanup(func() {
		// Best-effort cleanup regardless of test outcome.
		store.pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) //nolint:errcheck
	})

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
			if err := store.ApproveUser(ctx, userID); err == nil {
				successCount.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got := successCount.Load(); got != 1 {
		t.Fatalf("ApproveUser concurrent: %d calls succeeded, want exactly 1", got)
	}
}

// TestConcurrentRejectRegistrationOnlyOneSucceeds fires multiple concurrent
// RejectRegistration calls and asserts exactly one wins with exactly one
// rejection history row written.
func TestConcurrentRejectRegistrationOnlyOneSucceeds(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	username := fmt.Sprintf("reject_concurrent_%d", time.Now().UnixNano())
	userID := createPendingUser(t, store, username)
	t.Cleanup(func() {
		store.pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) //nolint:errcheck
		store.pool.Exec(context.Background(), `DELETE FROM registration_rejections WHERE username = $1`, username) //nolint:errcheck
	})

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
			if err := store.RejectRegistration(ctx, userID); err == nil {
				successCount.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got := successCount.Load(); got != 1 {
		t.Fatalf("RejectRegistration concurrent: %d calls succeeded, want exactly 1", got)
	}

	// User must be gone.
	_, err := store.GetUserByID(ctx, userID)
	if !errors.Is(err, domain.ErrNotFound) && err == nil {
		t.Fatalf("user still exists after concurrent rejection, want gone")
	}

	// Exactly one rejection history row must exist.
	var count int
	if err := store.pool.QueryRow(ctx,
		`SELECT count(*) FROM registration_rejections WHERE username = $1`, username,
	).Scan(&count); err != nil {
		t.Fatalf("count rejection history: %v", err)
	}
	if count != 1 {
		t.Fatalf("rejection history rows = %d, want 1", count)
	}
}

// TestConcurrentApproveAndRejectRegistration races one ApproveUser and one
// RejectRegistration against the same pending user; exactly one must succeed.
func TestConcurrentApproveAndRejectRegistration(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	username := fmt.Sprintf("approve_reject_%d", time.Now().UnixNano())
	userID := createPendingUser(t, store, username)
	t.Cleanup(func() {
		store.pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) //nolint:errcheck
		store.pool.Exec(context.Background(), `DELETE FROM registration_rejections WHERE username = $1`, username) //nolint:errcheck
	})

	var successCount atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		<-start
		if err := store.ApproveUser(ctx, userID); err == nil {
			successCount.Add(1)
		}
	}()
	go func() {
		defer wg.Done()
		<-start
		if err := store.RejectRegistration(ctx, userID); err == nil {
			successCount.Add(1)
		}
	}()

	close(start)
	wg.Wait()

	if got := successCount.Load(); got != 1 {
		t.Fatalf("approve vs reject concurrent: %d calls succeeded, want exactly 1", got)
	}
}
