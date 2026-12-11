package db

import (
	"testing"
	"time"

	"pinger/backend/internal/config"
)

func TestBuildPoolConfigAppliesExplicitSettings(t *testing.T) {
	t.Parallel()

	cfg := config.DBConfig{
		DSN:                      "postgres://user:pass@localhost:5432/testdb?sslmode=disable",
		MaxConns:                 64,
		MinConns:                 16,
		MaxConnLifetimeMinutes:   30,
		MaxConnIdleTimeMinutes:   5,
		HealthCheckPeriodMinutes: 1,
	}

	poolConfig, err := buildPoolConfig(cfg)
	if err != nil {
		t.Fatalf("buildPoolConfig() error = %v", err)
	}

	if got := poolConfig.MaxConns; got != 64 {
		t.Fatalf("MaxConns = %d, want 64", got)
	}
	if got := poolConfig.MinConns; got != 16 {
		t.Fatalf("MinConns = %d, want 16", got)
	}
	if got := poolConfig.MaxConnLifetime; got != 30*time.Minute {
		t.Fatalf("MaxConnLifetime = %s, want %s", got, 30*time.Minute)
	}
	if got := poolConfig.MaxConnIdleTime; got != 5*time.Minute {
		t.Fatalf("MaxConnIdleTime = %s, want %s", got, 5*time.Minute)
	}
	if got := poolConfig.HealthCheckPeriod; got != time.Minute {
		t.Fatalf("HealthCheckPeriod = %s, want %s", got, time.Minute)
	}
}
