package reports

import (
	"context"
	"errors"
	"testing"
	"time"
)

type mockStaleJobStore struct {
	cutoff time.Time
	count  int
	err    error
}

func (m *mockStaleJobStore) RecoverStaleJobs(_ context.Context, cutoff time.Time) (int, error) {
	m.cutoff = cutoff
	return m.count, m.err
}

func TestRecoverStaleJobsUsesConfiguredAge(t *testing.T) {
	now := time.Date(2026, 6, 25, 12, 0, 0, 0, time.UTC)
	store := &mockStaleJobStore{count: 2}

	n, err := recoverStaleJobs(context.Background(), store, now)
	if err != nil {
		t.Fatalf("recoverStaleJobs: %v", err)
	}
	if n != 2 {
		t.Fatalf("recovered count = %d, want 2", n)
	}
	want := now.Add(-staleRunningJobAge)
	if !store.cutoff.Equal(want) {
		t.Fatalf("cutoff = %v, want %v", store.cutoff, want)
	}
}

func TestStaleRecoveryAgeExceedsJobTimeout(t *testing.T) {
	if staleRunningJobAge <= reportJobTimeout {
		t.Fatalf("stale recovery age = %s, must exceed job timeout %s", staleRunningJobAge, reportJobTimeout)
	}
}

func TestRecoverStaleJobsReturnsStoreError(t *testing.T) {
	wantErr := errors.New("db unavailable")
	store := &mockStaleJobStore{err: wantErr}

	_, err := recoverStaleJobs(context.Background(), store, time.Now())
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
}
