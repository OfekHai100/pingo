package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type SummaryNote struct {
	Content   string
	UpdatedAt time.Time
}

type SummaryNoteEntry struct {
	PeriodFrom int64  `json:"period_from"`
	PeriodTo   int64  `json:"period_to"`
	Content    string `json:"content"`
}

func (s *Store) GetSummaryNote(ctx context.Context, from, to time.Time) (*SummaryNote, error) {
	row := s.pool.QueryRow(ctx,
		`SELECT content, updated_at FROM summary_notes WHERE period_from = $1 AND period_to = $2`,
		from, to,
	)
	var note SummaryNote
	err := row.Scan(&note.Content, &note.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return &SummaryNote{}, nil
	}
	if err != nil {
		return nil, err
	}
	return &note, nil
}

func (s *Store) GetSummaryNotesInRange(ctx context.Context, from, to time.Time) ([]SummaryNoteEntry, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT EXTRACT(EPOCH FROM period_from)::bigint, EXTRACT(EPOCH FROM period_to)::bigint, content
		 FROM summary_notes
		 WHERE period_from >= $1 AND period_to <= $2 AND content <> ''
		 ORDER BY period_from DESC`,
		from, to,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []SummaryNoteEntry
	for rows.Next() {
		var e SummaryNoteEntry
		if err := rows.Scan(&e.PeriodFrom, &e.PeriodTo, &e.Content); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func (s *Store) UpsertSummaryNote(ctx context.Context, from, to time.Time, content string, userID int64) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO summary_notes (period_from, period_to, content, updated_by, updated_at)
		 VALUES ($1, $2, $3, $4, NOW())
		 ON CONFLICT (period_from, period_to)
		 DO UPDATE SET content = EXCLUDED.content, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		from, to, content, userID,
	)
	return err
}
