package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/domain"
)

// GetIncident returns the incident with the given ID if the caller can see
// the incident's target. Returns pgx.ErrNoRows when not found or when the
// caller cannot see the target (prevents information leakage about existence).
func (s *Store) GetIncident(ctx context.Context, id, userID int64, isAdmin bool) (*domain.Incident, error) {
	inc, err := s.getIncidentByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !isAdmin {
		visible, err := s.HasVisibleDeviceForTarget(ctx, inc.TargetID, userID, false)
		if err != nil {
			return nil, fmt.Errorf("GetIncident visibility: %w", err)
		}
		if !visible {
			return nil, pgx.ErrNoRows
		}
	}
	return inc, nil
}

// UpdateIncident applies a technician patch to the workflow fields of an incident.
// Only AcknowledgedAt/By, Notes, Resolution, ConfirmedCause may be changed.
// UpdatedAt and UpdatedBy are always recorded. Returns the updated incident.
func (s *Store) UpdateIncident(ctx context.Context, id, userID int64, isAdmin bool, patch domain.IncidentPatch) (*domain.Incident, error) {
	inc, err := s.getIncidentByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, pgx.ErrNoRows
		}
		return nil, err
	}
	if !isAdmin {
		visible, err := s.HasVisibleDeviceForTarget(ctx, inc.TargetID, userID, false)
		if err != nil {
			return nil, fmt.Errorf("UpdateIncident visibility: %w", err)
		}
		if !visible {
			return nil, pgx.ErrNoRows
		}
	}

	now := time.Now().UTC()

	if patch.Acknowledged != nil {
		if *patch.Acknowledged {
			inc.AcknowledgedAt = &now
			inc.AcknowledgedBy = &userID
		} else {
			inc.AcknowledgedAt = nil
			inc.AcknowledgedBy = nil
		}
	}
	if patch.Notes != nil {
		inc.Notes = patch.Notes
	}
	if patch.Resolution != nil {
		inc.Resolution = patch.Resolution
	}
	if patch.ConfirmedCause != nil {
		inc.ConfirmedCause = patch.ConfirmedCause
	}
	inc.UpdatedAt = &now
	inc.UpdatedBy = &userID

	_, err = s.pool.Exec(ctx, `
UPDATE incidents SET
    acknowledged_at  = $2,
    acknowledged_by  = $3,
    notes            = $4,
    resolution       = $5,
    confirmed_cause  = $6,
    updated_at       = $7,
    updated_by       = $8
WHERE id = $1`,
		id,
		inc.AcknowledgedAt,
		inc.AcknowledgedBy,
		inc.Notes,
		inc.Resolution,
		inc.ConfirmedCause,
		inc.UpdatedAt,
		inc.UpdatedBy,
	)
	if err != nil {
		return nil, fmt.Errorf("UpdateIncident exec: %w", err)
	}
	return inc, nil
}

func (s *Store) getIncidentByID(ctx context.Context, id int64) (*domain.Incident, error) {
	row := s.pool.QueryRow(ctx, `
SELECT id, target_id, status, started_at, ended_at, duration_seconds, sample_count,
       acknowledged_at, acknowledged_by, notes, resolution, confirmed_cause,
       updated_at, updated_by
FROM incidents
WHERE id = $1`, id)
	return scanIncident(row)
}

func scanIncident(row pgx.Row) (*domain.Incident, error) {
	var inc domain.Incident
	err := row.Scan(
		&inc.ID,
		&inc.TargetID,
		&inc.Status,
		&inc.StartedAt,
		&inc.EndedAt,
		&inc.DurationSeconds,
		&inc.SampleCount,
		&inc.AcknowledgedAt,
		&inc.AcknowledgedBy,
		&inc.Notes,
		&inc.Resolution,
		&inc.ConfirmedCause,
		&inc.UpdatedAt,
		&inc.UpdatedBy,
	)
	if err != nil {
		return nil, err
	}
	return &inc, nil
}
