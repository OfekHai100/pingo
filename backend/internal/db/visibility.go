package db

import (
	"context"
	"fmt"
)

// deviceVisibilityCond returns a SQL fragment that evaluates to TRUE when the
// current row is visible to userID under the owner / dashboard-share / panel-share
// rules. When isAdmin is true the returned string is the literal "TRUE".
//
// Column aliases required in the calling query:
//
//	dbx  — dashboards table (dbx.id, dbx.user_id)
//	px   — panels table      (px.id)
//
// b is the shared query-builder so parameter numbers remain consistent.
func deviceVisibilityCond(b *shqb, isAdmin bool, userID int64) string {
	if isAdmin {
		return "TRUE"
	}
	uP := b.p(userID)
	return fmt.Sprintf(`(
      dbx.user_id = %[1]s
      OR EXISTS (SELECT 1 FROM shares sx
                 WHERE sx.entity_type = 'dashboard' AND sx.entity_id = dbx.id
                   AND (sx.shared_to_user_id = %[1]s OR sx.shared_to_user_id IS NULL))
      OR EXISTS (SELECT 1 FROM shares sx
                 WHERE sx.entity_type = 'panel' AND sx.entity_id = px.id
                   AND (sx.shared_to_user_id = %[1]s OR sx.shared_to_user_id IS NULL))
    )`, uP)
}

// HasVisibleDeviceForTarget reports whether userID has at least one visible device
// context for targetID. Admins always return true when the target has any device.
func (s *Store) HasVisibleDeviceForTarget(ctx context.Context, targetID, userID int64, isAdmin bool) (bool, error) {
	b := &shqb{}
	tP := b.p(targetID)
	visCond := deviceVisibilityCond(b, isAdmin, userID)

	q := fmt.Sprintf(`
SELECT EXISTS (
    SELECT 1
    FROM devices dx
    JOIN panels px ON px.id = dx.panel_id
    JOIN dashboards dbx ON dbx.id = px.dashboard_id
    WHERE dx.target_id = %s
      AND (%s)
)`, tP, visCond)

	var exists bool
	err := s.pool.QueryRow(ctx, q, b.args...).Scan(&exists)
	return exists, err
}
