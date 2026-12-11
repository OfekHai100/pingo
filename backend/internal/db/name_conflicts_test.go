package db

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestMapUniqueNameConflict(t *testing.T) {
	t.Parallel()

	pgErr := &pgconn.PgError{
		Code:           "23505",
		ConstraintName: dashboardNameUniqueIndex,
	}
	got := mapUniqueNameConflict(pgErr, dashboardNameUniqueIndex, ErrDashboardNameConflict)
	if !errors.Is(got, ErrDashboardNameConflict) {
		t.Fatalf("mapped error = %v, want ErrDashboardNameConflict", got)
	}

	other := &pgconn.PgError{Code: "23505", ConstraintName: "some_other_index"}
	if got := mapUniqueNameConflict(other, dashboardNameUniqueIndex, ErrDashboardNameConflict); got != other {
		t.Fatalf("unrelated unique violation was changed: %v", got)
	}
}

func TestConcurrentDashboardAndPanelNamesAllowOnlyOneWinner(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	username := fmt.Sprintf("name_conflict_%d", time.Now().UnixNano())
	user, err := store.CreateUser(ctx, username, []byte("hash"), "user", nil, "")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	t.Cleanup(func() {
		_, _ = store.pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, user.ID)
	})

	runConcurrent := func(callA, callB func() error, conflictErr error) {
		t.Helper()
		start := make(chan struct{})
		errs := make(chan error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		for _, call := range []func() error{callA, callB} {
			go func(fn func() error) {
				defer wg.Done()
				<-start
				errs <- fn()
			}(call)
		}
		close(start)
		wg.Wait()
		close(errs)

		var successes, conflicts int
		for err := range errs {
			switch {
			case err == nil:
				successes++
			case errors.Is(err, conflictErr):
				conflicts++
			default:
				t.Fatalf("unexpected concurrent error: %v", err)
			}
		}
		if successes != 1 || conflicts != 1 {
			t.Fatalf("successes=%d conflicts=%d, want 1 and 1", successes, conflicts)
		}
	}

	var dashboardID int64
	var dashboardMu sync.Mutex
	createDashboard := func(name string) func() error {
		return func() error {
			dashboard, err := store.CreateDashboard(ctx, user.ID, name)
			if err == nil {
				dashboardMu.Lock()
				dashboardID = dashboard.ID
				dashboardMu.Unlock()
			}
			return err
		}
	}
	runConcurrent(
		createDashboard("Operations"),
		createDashboard("operations"),
		ErrDashboardNameConflict,
	)

	otherDashboard, err := store.CreateDashboard(ctx, user.ID, "Secondary")
	if err != nil {
		t.Fatalf("CreateDashboard secondary: %v", err)
	}
	if err := store.UpdateDashboard(ctx, otherDashboard.ID, "OPERATIONS"); !errors.Is(err, ErrDashboardNameConflict) {
		t.Fatalf("UpdateDashboard error = %v, want ErrDashboardNameConflict", err)
	}

	createPanel := func(name string) func() error {
		return func() error {
			_, err := store.CreatePanel(ctx, dashboardID, name)
			return err
		}
	}
	runConcurrent(
		createPanel("Routers"),
		createPanel("routers"),
		ErrPanelNameConflict,
	)

	otherPanel, err := store.CreatePanel(ctx, dashboardID, "Switches")
	if err != nil {
		t.Fatalf("CreatePanel secondary: %v", err)
	}
	if err := store.UpdatePanel(ctx, otherPanel.ID, "ROUTERS"); !errors.Is(err, ErrPanelNameConflict) {
		t.Fatalf("UpdatePanel error = %v, want ErrPanelNameConflict", err)
	}
}
