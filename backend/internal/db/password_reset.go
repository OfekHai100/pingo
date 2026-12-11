package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/domain"
)

func (s *Store) CreatePasswordResetRequest(ctx context.Context, userID int64, username string, note string) (*domain.PasswordResetRequest, error) {
	var r domain.PasswordResetRequest
	// Upsert: if a pending request already exists for this user, refresh its timestamp and note.
	err := s.pool.QueryRow(ctx, `
		INSERT INTO password_reset_requests (user_id, username, note)
		VALUES ($1, $2, NULLIF($3, ''))
		ON CONFLICT (user_id) WHERE status = 'pending'
		DO UPDATE SET requested_at = now(), note = EXCLUDED.note
		RETURNING id, user_id, username, requested_at, status, note
	`, userID, username, note).Scan(&r.ID, &r.UserID, &r.Username, &r.RequestedAt, &r.Status, &r.Note)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) ListPendingPasswordResetRequests(ctx context.Context) ([]domain.PasswordResetRequest, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, username, requested_at, status, note
		FROM password_reset_requests
		WHERE status = 'pending'
		ORDER BY requested_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var requests []domain.PasswordResetRequest
	for rows.Next() {
		var r domain.PasswordResetRequest
		if err := rows.Scan(&r.ID, &r.UserID, &r.Username, &r.RequestedAt, &r.Status, &r.Note); err != nil {
			return nil, err
		}
		requests = append(requests, r)
	}
	return requests, rows.Err()
}

func (s *Store) ApprovePasswordResetRequest(ctx context.Context, id int64, newPasswordHash []byte) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var userID int64
	err = tx.QueryRow(ctx, `
		SELECT user_id FROM password_reset_requests WHERE id = $1 AND status = 'pending'
	`, id).Scan(&userID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return pgx.ErrNoRows
		}
		return err
	}

	if _, err = tx.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, userID, newPasswordHash); err != nil {
		return err
	}

	if _, err = tx.Exec(ctx, `UPDATE password_reset_requests SET status = 'approved', resolved_at = now() WHERE id = $1`, id); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (s *Store) DenyPasswordResetRequest(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE password_reset_requests SET status = 'denied', resolved_at = now() WHERE id = $1 AND status = 'pending'
	`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var status string
		err = s.pool.QueryRow(ctx, `SELECT status FROM password_reset_requests WHERE id = $1`, id).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		return domain.ErrAlreadyResolved
	}
	return nil
}

func (s *Store) ListResolvedPasswordResetRequests(ctx context.Context) ([]domain.PasswordResetRequest, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, username, requested_at, status, resolved_at, note
		FROM password_reset_requests
		WHERE status != 'pending'
		ORDER BY resolved_at DESC NULLS LAST, requested_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var requests []domain.PasswordResetRequest
	for rows.Next() {
		var r domain.PasswordResetRequest
		if err := rows.Scan(&r.ID, &r.UserID, &r.Username, &r.RequestedAt, &r.Status, &r.ResolvedAt, &r.Note); err != nil {
			return nil, err
		}
		requests = append(requests, r)
	}
	return requests, rows.Err()
}
