package db

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"pinger/backend/internal/config"
	"pinger/backend/internal/domain"
)

// ConfigureTargetFallback wires the degraded-mode target sources listTargetsCached
// falls back to once the DB is unreachable and the in-memory cache is empty
// (fresh boot with no prior successful fetch). cachePath may be empty to
// disable the on-disk cache (e.g. no writable/persistent volume available);
// staticTargets — built via StaticTargetsFromConfig — is the final fallback.
// Must be called once, before the scheduler starts reading targets.
func (s *Store) ConfigureTargetFallback(cachePath string, staticTargets []domain.Target) {
	s.targetsCachePath = cachePath
	s.staticFallbackTargets = staticTargets
}

// StaticTargetsFromConfig converts the config.yaml fallback_targets list into
// domain.Target values usable by the scheduler. IDs are synthetic negative
// numbers so they can never collide with a real DB-assigned target ID.
func StaticTargetsFromConfig(cfg []config.FallbackTargetConfig) []domain.Target {
	if len(cfg) == 0 {
		return nil
	}
	targets := make([]domain.Target, 0, len(cfg))
	for i, t := range cfg {
		targets = append(targets, domain.Target{
			ID:         -int64(i + 1),
			IP:         t.IP,
			LastStatus: domain.StatusUnknown,
		})
	}
	return targets
}

// fallbackTargets resolves the degraded-mode target source: the last
// on-disk cache if one exists and is readable, else the static
// fallback_targets list from config.yaml, else nil (no targets to probe).
func (s *Store) fallbackTargets() []domain.Target {
	if s.targetsCachePath != "" {
		if targets := s.loadDiskCache(); len(targets) > 0 {
			log.Printf("db: degraded mode — using %d target(s) from on-disk cache %s", len(targets), s.targetsCachePath)
			return targets
		}
	}
	if len(s.staticFallbackTargets) > 0 {
		log.Printf("db: degraded mode — using %d target(s) from config fallback_targets", len(s.staticFallbackTargets))
		return s.staticFallbackTargets
	}
	log.Printf("db: degraded mode — no on-disk target cache and no fallback_targets configured; nothing to probe")
	return nil
}

func (s *Store) loadDiskCache() []domain.Target {
	data, err := os.ReadFile(s.targetsCachePath)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("db: failed to read target cache %s: %v", s.targetsCachePath, err)
		}
		return nil
	}
	var targets []domain.Target
	if err := json.Unmarshal(data, &targets); err != nil {
		log.Printf("db: failed to parse target cache %s: %v", s.targetsCachePath, err)
		return nil
	}
	return targets
}

// saveDiskCache best-effort mirrors a successfully-fetched target list to
// disk. Every failure (missing directory, no write access, no volume
// mounted) is only logged — this cache is purely an optimization for a
// future degraded boot, never required for normal operation.
func (s *Store) saveDiskCache(targets []domain.Target) {
	if s.targetsCachePath == "" {
		return
	}
	data, err := json.Marshal(targets)
	if err != nil {
		log.Printf("db: failed to marshal target cache: %v", err)
		return
	}
	if dir := filepath.Dir(s.targetsCachePath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Printf("db: failed to create target cache dir %s: %v", dir, err)
			return
		}
	}
	if err := os.WriteFile(s.targetsCachePath, data, 0o644); err != nil {
		log.Printf("db: failed to write target cache %s: %v", s.targetsCachePath, err)
	}
}
