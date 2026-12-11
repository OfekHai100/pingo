package db

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/domain"
	"pinger/backend/internal/metrics"
)

// targetCacheTTL is a fixed constant, not per-Store state — safe to share.
const targetCacheTTL = 30 * time.Second

type TargetTransition struct {
	ID        int64
	Status    string
	Quality   domain.QualityLevel
	LatencyMs int
	LossPct   float32
	JitterMs  int
}

func (s *Store) ListTargets(ctx context.Context) ([]domain.Target, error) {
	pool, err := s.getPool()
	if err != nil {
		return nil, err
	}
	rows, err := pool.Query(ctx, `
		SELECT id, host(ip), last_status, last_quality, last_latency_ms, last_packet_loss_pct, last_jitter_ms, last_checked_at
		FROM targets
		ORDER BY id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var targets []domain.Target
	for rows.Next() {
		var t domain.Target
		if err := rows.Scan(&t.ID, &t.IP, &t.LastStatus, &t.LastQuality, &t.LastLatencyMs, &t.LastPacketLoss, &t.LastJitterMs, &t.LastCheckedAt); err != nil {
			return nil, err
		}
		targets = append(targets, t)
	}
	return targets, rows.Err()
}

func (s *Store) ListTargetsCached(ctx context.Context) []domain.Target {
	return s.listTargetsCached(ctx, s.ListTargets)
}

func (s *Store) listTargetsCached(ctx context.Context, fetch func(context.Context) ([]domain.Target, error)) []domain.Target {
	for {
		if targets, _, ok := s.freshTargetCacheSnapshot(time.Now()); ok {
			return targets
		}

		s.targetCacheRefreshMu.Lock()
		targets, version, ok := s.freshTargetCacheSnapshot(time.Now())
		if ok {
			s.targetCacheRefreshMu.Unlock()
			return targets
		}

		targets, err := fetch(ctx)
		if err != nil {
			s.targetCacheRefreshMu.Unlock()
			if cached := s.snapshotTargetCache(); cached != nil {
				return cached
			}
			// No DB and no in-memory cache (fresh boot, degraded mode — see
			// ErrUnavailable/reconnect.go): fall back to the on-disk cache
			// from the last successful fetch, then the static
			// fallback_targets list from config.yaml. Stored into the same
			// cache as a real fetch would be, so the next TTL-expired call
			// doesn't redo this work, and a real fetch overwrites it as soon
			// as one succeeds.
			fb := s.fallbackTargets()
			if len(fb) > 0 {
				s.targetCacheMu.Lock()
				s.targetCache = fb
				s.targetCacheTime = time.Now()
				s.targetCacheMu.Unlock()
			}
			return fb
		}

		s.targetCacheMu.Lock()
		if s.targetCacheVersion == version {
			s.targetCache = targets
			s.targetCacheTime = time.Now()
			s.targetCacheMu.Unlock()
			s.targetCacheRefreshMu.Unlock()
			s.saveDiskCache(targets)
			return targets
		}
		s.targetCacheMu.Unlock()
		s.targetCacheRefreshMu.Unlock()
	}
}

func (s *Store) isTargetCacheFreshLocked(now time.Time) bool {
	return s.targetCache != nil && now.Sub(s.targetCacheTime) < targetCacheTTL
}

func (s *Store) freshTargetCacheSnapshot(now time.Time) ([]domain.Target, uint64, bool) {
	s.targetCacheMu.RLock()
	defer s.targetCacheMu.RUnlock()

	if !s.isTargetCacheFreshLocked(now) {
		return nil, s.targetCacheVersion, false
	}
	return s.targetCache, s.targetCacheVersion, true
}

func (s *Store) snapshotTargetCache() []domain.Target {
	s.targetCacheMu.RLock()
	defer s.targetCacheMu.RUnlock()
	return s.targetCache
}

func (s *Store) GetTarget(ctx context.Context, id int64) (*domain.Target, error) {
	var t domain.Target
	var oneBeforeJSON []byte
	err := s.pool.QueryRow(ctx, `
		SELECT t.id, host(t.ip), t.last_status, t.last_quality, t.last_latency_ms, t.last_packet_loss_pct, t.last_jitter_ms, t.last_checked_at, ob.one_before
		FROM targets t
		LEFT JOIN LATERAL (
			SELECT l.new_value->'one_before' AS one_before
			FROM logs l
			WHERE l.entity_type = 'target'
			  AND l.action_type = 'status_change'
			  AND l.entity_id = t.id
			  AND l.new_value ? 'one_before'
			ORDER BY l.timestamp DESC
			LIMIT 1
		) ob ON TRUE
		WHERE t.id = $1
	`, id).Scan(&t.ID, &t.IP, &t.LastStatus, &t.LastQuality, &t.LastLatencyMs, &t.LastPacketLoss, &t.LastJitterMs, &t.LastCheckedAt, &oneBeforeJSON)
	if err != nil {
		return nil, err
	}
	if oneBeforeJSON != nil {
		var oneBefore domain.OneBefore
		if jsonErr := json.Unmarshal(oneBeforeJSON, &oneBefore); jsonErr == nil {
			t.OneBefore = &oneBefore
		}
	}
	return &t, nil
}

func (s *Store) GetTargetByIP(ctx context.Context, ip string) (*domain.Target, error) {
	pool, err := s.getPool()
	if err != nil {
		return nil, err
	}
	var t domain.Target
	err = pool.QueryRow(ctx, `
		SELECT id, host(ip), last_status, last_quality, last_latency_ms, last_packet_loss_pct, last_jitter_ms, last_checked_at
		FROM targets WHERE ip = $1::INET
	`, ip).Scan(&t.ID, &t.IP, &t.LastStatus, &t.LastQuality, &t.LastLatencyMs, &t.LastPacketLoss, &t.LastJitterMs, &t.LastCheckedAt)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) FindTargetByIP(ctx context.Context, ip string) (*domain.Target, error) {
	t, err := s.GetTargetByIP(ctx, ip)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return t, err
}

// GetTargetIPs returns a map from target ID to IP string for the given IDs.
// Missing IDs are silently omitted.
func (s *Store) GetTargetIPs(ctx context.Context, targetIDs []int64) (map[int64]string, error) {
	if len(targetIDs) == 0 {
		return map[int64]string{}, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT id, host(ip) FROM targets WHERE id = ANY($1)`, targetIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := make(map[int64]string, len(targetIDs))
	for rows.Next() {
		var id int64
		var ipStr string
		if err := rows.Scan(&id, &ipStr); err != nil {
			return nil, err
		}
		m[id] = ipStr
	}
	return m, rows.Err()
}

func (s *Store) CreateTarget(ctx context.Context, ip string) (*domain.Target, error) {
	var t domain.Target
	err := s.pool.QueryRow(ctx, `
		INSERT INTO targets (ip) VALUES ($1::INET)
		ON CONFLICT (ip) DO UPDATE SET ip = EXCLUDED.ip
		RETURNING id, host(ip), last_status, last_quality, last_latency_ms, last_packet_loss_pct, last_jitter_ms, last_checked_at
	`, ip).Scan(&t.ID, &t.IP, &t.LastStatus, &t.LastQuality, &t.LastLatencyMs, &t.LastPacketLoss, &t.LastJitterMs, &t.LastCheckedAt)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) UpdateTargetStatus(ctx context.Context, id int64, status string, quality domain.QualityLevel, latencyMs int, lossPct float32, jitterMs int) error {
	pool, err := s.getPool()
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, `
		UPDATE targets
		SET last_status = $2, last_quality = $3, last_latency_ms = $4, last_packet_loss_pct = $5,
		    last_jitter_ms = $6, last_checked_at = now()
		WHERE id = $1
	`, id, status, string(domain.NormalizeQuality(quality)), latencyMs, lossPct, jitterMs)
	return err
}

func (s *Store) DeleteTarget(ctx context.Context, id int64) (bool, error) {
	var ip string
	err := s.pool.QueryRow(ctx, `
		DELETE FROM targets
		WHERE id = $1
		  AND NOT EXISTS (
			SELECT 1
			FROM devices
			WHERE target_id = $1
		  )
		RETURNING host(ip)
	`, id).Scan(&ip)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	s.InvalidateTargetCache()
	metrics.DeleteTargetMetrics(strconv.FormatInt(id, 10), ip)
	return true, nil
}

func (s *Store) PersistStatusTransition(ctx context.Context, target, prev TargetTransition, oneBefore *domain.OneBefore) (logID int64, err error) {
	pool, err := s.getPool()
	if err != nil {
		return 0, err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	_, err = tx.Exec(ctx, `
		UPDATE targets
		SET last_status = $2, last_quality = $3, last_latency_ms = $4, last_packet_loss_pct = $5,
		    last_jitter_ms = $6, last_checked_at = now()
		WHERE id = $1
	`, target.ID, target.Status, string(domain.NormalizeQuality(target.Quality)), target.LatencyMs, target.LossPct, target.JitterMs)
	if err != nil {
		return 0, err
	}

	prevJSON, newJSON, err := statusTransitionLogValues(target, prev, oneBefore)
	if err != nil {
		return 0, err
	}

	err = tx.QueryRow(ctx, `
		INSERT INTO logs (user_id, entity_type, entity_id, action_type, previous_value, new_value, performed_by)
		VALUES (NULL, 'target', $1, 'status_change', $2, $3, NULL)
		RETURNING id
	`, target.ID, prevJSON, newJSON).Scan(&logID)
	if err != nil {
		return 0, err
	}

	if commitErr := tx.Commit(ctx); commitErr != nil {
		err = commitErr
		return 0, err
	}
	return logID, nil
}

// UpdateTransitionOneBefore patches the one_before field on an already-persisted
// status-change log entry. Called by the async diagnostics worker after
// traceroute completes, so the probe worker is not blocked.
func (s *Store) UpdateTransitionOneBefore(ctx context.Context, logID int64, ob *domain.OneBefore) error {
	if ob == nil {
		return nil
	}
	obJSON, err := json.Marshal(ob)
	if err != nil {
		return fmt.Errorf("marshal one_before: %w", err)
	}
	pool, err := s.getPool()
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, `
		UPDATE logs
		SET new_value = jsonb_set(new_value, '{one_before}', $2::jsonb)
		WHERE id = $1
	`, logID, obJSON)
	return err
}

func statusTransitionLogValues(target, prev TargetTransition, oneBefore *domain.OneBefore) ([]byte, []byte, error) {
	previousValue := map[string]interface{}{
		"status":  prev.Status,
		"quality": domain.NormalizeQuality(prev.Quality),
	}
	newValue := map[string]interface{}{
		"status":  target.Status,
		"quality": domain.NormalizeQuality(target.Quality),
	}
	if oneBefore != nil {
		newValue["one_before"] = oneBefore
	}

	prevJSON, err := json.Marshal(previousValue)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal previous status log value: %w", err)
	}
	newJSON, err := json.Marshal(newValue)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal new status log value: %w", err)
	}
	return prevJSON, newJSON, nil
}

func (s *Store) GetAndSetTargetStatus(ctx context.Context, id int64, newStatus string, latencyMs int, lossPct float32, jitterMs int) (string, error) {
	var prevStatus string
	err := s.pool.QueryRow(ctx, `
		UPDATE targets
		SET last_status = $2, last_latency_ms = $3, last_packet_loss_pct = $4,
		    last_jitter_ms = $5, last_checked_at = now()
		WHERE id = $1
		RETURNING (SELECT last_status FROM targets WHERE id = $1)
	`, id, newStatus, latencyMs, lossPct, jitterMs).Scan(&prevStatus)
	if err != nil {
		return domain.StatusUnknown, err
	}
	return prevStatus, nil
}

func (s *Store) InvalidateTargetCache() {
	s.targetCacheMu.Lock()
	s.targetCache = nil
	s.targetCacheTime = time.Time{}
	s.targetCacheVersion++
	s.targetCacheMu.Unlock()
}
