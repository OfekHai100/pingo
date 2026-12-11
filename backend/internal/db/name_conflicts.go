package db

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	dashboardNameUniqueIndex = "ux_dashboards_user_lower_name"
	panelNameUniqueIndex     = "ux_panels_dashboard_lower_name"
	topologyNameUniqueIndex  = "ux_topologies_user_lower_name"
)

var (
	ErrDashboardNameConflict = errors.New("dashboard name already exists")
	ErrPanelNameConflict     = errors.New("panel name already exists")
	ErrTopologyNameConflict  = errors.New("topology name already exists")
)

func mapUniqueNameConflict(err error, indexName string, conflictErr error) error {
	if err == nil {
		return nil
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == indexName {
		return fmt.Errorf("%w: %v", conflictErr, err)
	}
	return err
}
