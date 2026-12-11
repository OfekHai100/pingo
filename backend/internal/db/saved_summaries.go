package db

import (
	"context"
	"time"
)

type SavedSummaryEntry struct {
	PeriodFrom int64  `json:"period_from"`
	PeriodTo   int64  `json:"period_to"`
	Type       string `json:"type"`
}

func (s *Store) ListSavedSummaries(ctx context.Context) ([]SavedSummaryEntry, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT EXTRACT(EPOCH FROM period_from)::bigint, EXTRACT(EPOCH FROM period_to)::bigint, period_type
		 FROM saved_summaries
		 ORDER BY period_from DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []SavedSummaryEntry
	for rows.Next() {
		var e SavedSummaryEntry
		if err := rows.Scan(&e.PeriodFrom, &e.PeriodTo, &e.Type); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func (s *Store) SaveSummary(ctx context.Context, from, to time.Time, periodType string, userID int64) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO saved_summaries (period_type, period_from, period_to, saved_by, saved_at)
		 VALUES ($1, $2, $3, $4, NOW())
		 ON CONFLICT (period_type, period_from, period_to) DO NOTHING`,
		periodType, from, to, userID,
	)
	return err
}

func (s *Store) UnsaveSummary(ctx context.Context, from, to time.Time, periodType string) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM saved_summaries WHERE period_type = $1 AND period_from = $2 AND period_to = $3`,
		periodType, from, to,
	)
	return err
}
