package db

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/domain"
)

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*domain.User, error) {
	var u domain.User
	err := s.pool.QueryRow(ctx, `
		SELECT id, username, password_hash, role, created_at, approved_at
		FROM users WHERE username = $1
	`, username).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.ApprovedAt)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) GetUserByID(ctx context.Context, id int64) (*domain.User, error) {
	var u domain.User
	err := s.pool.QueryRow(ctx, `
		SELECT id, username, password_hash, role, created_at, approved_at
		FROM users WHERE id = $1
	`, id).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.ApprovedAt)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// ErrBlankUsername is returned by CreateUser when the trimmed username is empty.
var ErrBlankUsername = errors.New("username cannot be blank")

func (s *Store) CreateUser(ctx context.Context, username string, passwordHash []byte, role string, approvedAt *time.Time, note string) (*domain.User, error) {
	if strings.TrimSpace(username) == "" {
		return nil, ErrBlankUsername
	}
	var u domain.User
	err := s.pool.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, approved_at, note)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''))
		RETURNING id, username, password_hash, role, created_at, approved_at, note
	`, username, passwordHash, role, approvedAt, note).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.ApprovedAt, &u.Note)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, username, password_hash, role, created_at, approved_at
		FROM users ORDER BY id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []domain.User
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.ApprovedAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *Store) ListPendingUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, username, password_hash, role, created_at, approved_at, note
		FROM users
		WHERE approved_at IS NULL
		ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []domain.User
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.ApprovedAt, &u.Note); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *Store) ListApprovedUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, username, password_hash, role, created_at, approved_at
		FROM users
		WHERE approved_at IS NOT NULL
		ORDER BY CASE WHEN role = 'admin' THEN 0 ELSE 1 END, username ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []domain.User
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.ApprovedAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *Store) UpdateUserRole(ctx context.Context, id int64, role string) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET role = $2 WHERE id = $1`, id, role)
	return err
}

// PromoteApprovedNonAdminUser atomically promotes a user from 'user' to 'admin'.
// Returns ErrNotFound if the user does not exist or is pending, ErrAlreadyResolved if already admin.
func (s *Store) PromoteApprovedNonAdminUser(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE users SET role = 'admin' WHERE id = $1 AND role = 'user' AND approved_at IS NOT NULL
	`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var role string
		var approvedAt *time.Time
		err = s.pool.QueryRow(ctx, `SELECT role, approved_at FROM users WHERE id = $1`, id).Scan(&role, &approvedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if role == "admin" {
			return domain.ErrAlreadyResolved
		}
		return domain.ErrNotFound
	}
	return nil
}

// DeleteNonAdminUser deletes a non-admin user atomically.
// Returns ErrNotFound if the user does not exist, ErrIsAdmin if the user is an admin.
func (s *Store) DeleteNonAdminUser(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1 AND role != 'admin'`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var role string
		err = s.pool.QueryRow(ctx, `SELECT role FROM users WHERE id = $1`, id).Scan(&role)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		return domain.ErrIsAdmin
	}
	return nil
}

func (s *Store) ApproveUser(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE users SET approved_at = now() WHERE id = $1 AND approved_at IS NULL
	`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var approvedAt *time.Time
		err = s.pool.QueryRow(ctx, `SELECT approved_at FROM users WHERE id = $1`, id).Scan(&approvedAt)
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

// RecordRegistrationRejection saves a rejection event before the user row is deleted.
func (s *Store) RecordRegistrationRejection(ctx context.Context, username string, registeredAt *time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO registration_rejections (username, registered_at) VALUES ($1, $2)
	`, username, registeredAt)
	return err
}

// ListRegistrationHistory returns all approved and rejected registrations, newest first.
func (s *Store) ListRegistrationHistory(ctx context.Context) ([]domain.RegistrationHistoryItem, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, username, created_at AS registered_at, approved_at AS resolved_at, 'approved' AS status, role, note
		FROM users
		WHERE approved_at IS NOT NULL
		UNION ALL
		SELECT id, username, registered_at, rejected_at AS resolved_at, 'rejected' AS status, '' AS role, NULL::text AS note
		FROM registration_rejections
		ORDER BY resolved_at DESC NULLS LAST, registered_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []domain.RegistrationHistoryItem
	for rows.Next() {
		var item domain.RegistrationHistoryItem
		if err := rows.Scan(&item.ID, &item.Username, &item.RegisteredAt, &item.ResolvedAt, &item.Status, &item.Role, &item.Note); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) UpdateUserPassword(ctx context.Context, id int64, passwordHash []byte) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, id, passwordHash)
	return err
}

func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// RejectRegistration atomically records a rejection history entry and deletes
// the pending user row in a single transaction. It returns domain.ErrNotFound
// if no pending user with the given id exists, or domain.ErrAlreadyResolved if
// the user has already been approved.
func (s *Store) RejectRegistration(ctx context.Context, userID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var username string
	var registeredAt time.Time
	err = tx.QueryRow(ctx, `
		SELECT username, created_at FROM users WHERE id = $1 AND approved_at IS NULL FOR UPDATE
	`, userID).Scan(&username, &registeredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		var approvedAt *time.Time
		checkErr := tx.QueryRow(ctx, `SELECT approved_at FROM users WHERE id = $1`, userID).Scan(&approvedAt)
		if errors.Is(checkErr, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if checkErr != nil {
			return checkErr
		}
		return domain.ErrAlreadyResolved
	}
	if err != nil {
		return err
	}

	if _, err = tx.Exec(ctx, `
		INSERT INTO registration_rejections (username, registered_at) VALUES ($1, $2)
	`, username, registeredAt); err != nil {
		return err
	}

	if _, err = tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID); err != nil {
		return err
	}

	return tx.Commit(ctx)
}
