package db

import (
	"context"
	"time"

	"pinger/backend/internal/domain"
)

func (s *Store) ListTopologiesByUser(ctx context.Context, userID int64) ([]domain.Topology, error) {
	topologies := make([]domain.Topology, 0)

	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, name, note, created_at, auto_created, saved
		FROM topologies WHERE user_id = $1 ORDER BY id
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var t domain.Topology
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &t.Note, &t.CreatedAt, &t.AutoCreated, &t.Saved); err != nil {
			return nil, err
		}
		topologies = append(topologies, t)
	}
	return topologies, rows.Err()
}

// GetTopology returns the bare topology row (no nodes/edges) - cheap enough
// to use for ownership/name checks in handlers that don't need the full graph.
func (s *Store) GetTopology(ctx context.Context, id int64) (*domain.Topology, error) {
	var t domain.Topology
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, name, note, created_at, auto_created, saved FROM topologies WHERE id = $1
	`, id).Scan(&t.ID, &t.UserID, &t.Name, &t.Note, &t.CreatedAt, &t.AutoCreated, &t.Saved)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) CreateTopology(ctx context.Context, userID int64, name string) (*domain.Topology, error) {
	var t domain.Topology
	err := s.pool.QueryRow(ctx, `
		INSERT INTO topologies (user_id, name) VALUES ($1, $2)
		RETURNING id, user_id, name, note, created_at, auto_created, saved
	`, userID, name).Scan(&t.ID, &t.UserID, &t.Name, &t.Note, &t.CreatedAt, &t.AutoCreated, &t.Saved)
	if err != nil {
		return nil, mapUniqueNameConflict(err, topologyNameUniqueIndex, ErrTopologyNameConflict)
	}
	return &t, nil
}

// CreateAutoTopology creates a topology marked auto_created - used only for
// the correlated-outage "show topology" snapshot, which is what the
// retention worker purges once older than the effective ping-history
// retention window (unless the user later saves it).
func (s *Store) CreateAutoTopology(ctx context.Context, userID int64, name string) (*domain.Topology, error) {
	var t domain.Topology
	err := s.pool.QueryRow(ctx, `
		INSERT INTO topologies (user_id, name, auto_created) VALUES ($1, $2, true)
		RETURNING id, user_id, name, note, created_at, auto_created, saved
	`, userID, name).Scan(&t.ID, &t.UserID, &t.Name, &t.Note, &t.CreatedAt, &t.AutoCreated, &t.Saved)
	if err != nil {
		return nil, mapUniqueNameConflict(err, topologyNameUniqueIndex, ErrTopologyNameConflict)
	}
	return &t, nil
}

// SetTopologySaved pins (saved=true) or unpins an auto-created topology,
// mirroring saved_summaries: a saved topology is exempt from the retention
// worker's cleanup regardless of age. No-op (but harmless) on manually
// created topologies, which are never subject to cleanup anyway.
func (s *Store) SetTopologySaved(ctx context.Context, id int64, saved bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE topologies SET saved = $2 WHERE id = $1`, id, saved)
	return err
}

// PurgeExpiredAutoTopologies deletes auto-created, unsaved topologies whose
// created_at is older than olderThan (topology_nodes/edges/blocks cascade via
// FK), returning the deleted IDs for logging. Never touches manually created
// or saved topologies.
func (s *Store) PurgeExpiredAutoTopologies(ctx context.Context, olderThan time.Time, maxCount int) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `
		DELETE FROM topologies
		WHERE id IN (
			SELECT id FROM topologies
			WHERE auto_created AND NOT saved AND created_at < $1
			ORDER BY created_at ASC
			LIMIT $2
		)
		RETURNING id
	`, olderThan, maxCount)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) UpdateTopology(ctx context.Context, id int64, name string) error {
	_, err := s.pool.Exec(ctx, `UPDATE topologies SET name = $2 WHERE id = $1`, id, name)
	return mapUniqueNameConflict(err, topologyNameUniqueIndex, ErrTopologyNameConflict)
}

func (s *Store) SetTopologyNote(ctx context.Context, id int64, note string) error {
	var noteVal *string
	if note != "" {
		noteVal = &note
	}
	_, err := s.pool.Exec(ctx, `UPDATE topologies SET note = $2 WHERE id = $1`, id, noteVal)
	return err
}

// DeleteTopology removes the topology; topology_nodes and topology_edges cascade
// via FK. Unlike DeleteDashboard, no target/device cleanup is needed since
// topology_nodes only ever holds a nullable reference *into* devices, never the
// reverse - deleting a topology can never orphan a target.
func (s *Store) DeleteTopology(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM topologies WHERE id = $1`, id)
	return err
}

func (s *Store) GetTopologyOwner(ctx context.Context, id int64) (int64, error) {
	var userID int64
	err := s.pool.QueryRow(ctx, `SELECT user_id FROM topologies WHERE id = $1`, id).Scan(&userID)
	return userID, err
}

// TopologyNameExistsForUser returns true if the user already has a topology
// with the given name (case-insensitive), ignoring the topology with excludeID
// (pass 0 when creating a new one).
func (s *Store) TopologyNameExistsForUser(ctx context.Context, userID int64, name string, excludeID int64) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS(
			SELECT 1 FROM topologies
			WHERE user_id = $1 AND lower(name) = lower($2) AND id != $3
		)`,
		userID, name, excludeID,
	).Scan(&exists)
	return exists, err
}

// GetTopologyWithNodesAndEdges loads a topology plus all of its nodes and
// edges. Any node with a non-null device_id gets its LinkedDevice populated
// (live status/quality/ip/panel/dashboard) via a single batched lookup.
func (s *Store) GetTopologyWithNodesAndEdges(ctx context.Context, id int64) (*domain.Topology, error) {
	var t domain.Topology
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, name, note, created_at, auto_created, saved FROM topologies WHERE id = $1
	`, id).Scan(&t.ID, &t.UserID, &t.Name, &t.Note, &t.CreatedAt, &t.AutoCreated, &t.Saved)
	if err != nil {
		return nil, err
	}

	nodeRows, err := s.pool.Query(ctx, `
		SELECT id, topology_id, name, type, x, y, device_id, host(ip), status
		FROM topology_nodes
		WHERE topology_id = $1
		ORDER BY id
	`, t.ID)
	if err != nil {
		return nil, err
	}
	var deviceIDs []int64
	for nodeRows.Next() {
		var n domain.TopologyNode
		if err := nodeRows.Scan(&n.ID, &n.TopologyID, &n.Name, &n.Type, &n.X, &n.Y, &n.DeviceID, &n.IP, &n.Status); err != nil {
			nodeRows.Close()
			return nil, err
		}
		if n.DeviceID != nil {
			deviceIDs = append(deviceIDs, *n.DeviceID)
		}
		t.Nodes = append(t.Nodes, n)
	}
	nodeRows.Close()
	if err := nodeRows.Err(); err != nil {
		return nil, err
	}

	if len(deviceIDs) > 0 {
		deviceMap, err := s.getDevicesByIDs(ctx, deviceIDs)
		if err != nil {
			return nil, err
		}
		for i := range t.Nodes {
			if t.Nodes[i].DeviceID == nil {
				continue
			}
			if dev, ok := deviceMap[*t.Nodes[i].DeviceID]; ok {
				devCopy := dev
				t.Nodes[i].LinkedDevice = &devCopy
			}
		}
	}

	edgeRows, err := s.pool.Query(ctx, `
		SELECT id, topology_id, node_a_id, node_b_id, label, label_size
		FROM topology_edges
		WHERE topology_id = $1
		ORDER BY id
	`, t.ID)
	if err != nil {
		return nil, err
	}
	for edgeRows.Next() {
		var e domain.TopologyEdge
		if err := edgeRows.Scan(&e.ID, &e.TopologyID, &e.NodeAID, &e.NodeBID, &e.Label, &e.LabelSize); err != nil {
			edgeRows.Close()
			return nil, err
		}
		t.Edges = append(t.Edges, e)
	}
	edgeRows.Close()
	if err := edgeRows.Err(); err != nil {
		return nil, err
	}

	blockRows, err := s.pool.Query(ctx, `
		SELECT id, topology_id, title, title_size, note, note_size, color, x, y, width, height
		FROM topology_blocks
		WHERE topology_id = $1
		ORDER BY id
	`, t.ID)
	if err != nil {
		return nil, err
	}
	defer blockRows.Close()
	for blockRows.Next() {
		var b domain.TopologyBlock
		if err := blockRows.Scan(&b.ID, &b.TopologyID, &b.Title, &b.TitleSize, &b.Note, &b.NoteSize, &b.Color, &b.X, &b.Y, &b.Width, &b.Height); err != nil {
			return nil, err
		}
		t.Blocks = append(t.Blocks, b)
	}
	return &t, blockRows.Err()
}

// getDevicesByIDs batch-fetches devices (denormalized with panel/dashboard
// names and live status) for the given IDs, keyed by device ID. Same column
// set/join shape as ListDevicesByIP.
func (s *Store) getDevicesByIDs(ctx context.Context, ids []int64) (map[int64]domain.Device, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.panel_id, d.user_id, d.name, d.target_id, d.type, d.is_critical,
		       (d.notifications_muted OR (d.notifications_muted_until IS NOT NULL AND d.notifications_muted_until > now())),
		       d.notifications_muted, d.notifications_muted_until, d.sort_order,
		       t.last_status, t.last_quality, host(t.ip),
		       p.dashboard_id, p.name AS panel_name, db2.name AS dashboard_name, d.note
		FROM devices d
		JOIN targets t ON t.id = d.target_id
		JOIN panels p ON p.id = d.panel_id
		JOIN dashboards db2 ON db2.id = p.dashboard_id
		WHERE d.id = ANY($1)
	`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[int64]domain.Device, len(ids))
	for rows.Next() {
		var dev domain.Device
		if err := rows.Scan(
			&dev.ID, &dev.PanelID, &dev.UserID, &dev.Name, &dev.TargetID, &dev.Type, &dev.IsCritical,
			&dev.NotificationsMuted, &dev.NotificationsMutedAlways, &dev.NotificationsMutedUntil, &dev.SortOrder,
			&dev.Status, &dev.Quality, &dev.IP,
			&dev.DashboardID, &dev.PanelName, &dev.DashboardName, &dev.Note,
		); err != nil {
			return nil, err
		}
		out[dev.ID] = dev
	}
	return out, rows.Err()
}

// SearchUserDevices returns devices owned by userID whose name or IP matches
// the given search text (case-insensitive substring), denormalized with
// panel/dashboard names. Backs the "link existing device" picker when adding
// a topology node. An empty query returns the user's devices up to the limit.
func (s *Store) SearchUserDevices(ctx context.Context, userID int64, query string) ([]domain.Device, error) {
	like := "%" + query + "%"
	rows, err := s.pool.Query(ctx, `
		SELECT d.id, d.panel_id, d.user_id, d.name, d.target_id, d.type, d.is_critical,
		       (d.notifications_muted OR (d.notifications_muted_until IS NOT NULL AND d.notifications_muted_until > now())),
		       d.notifications_muted, d.notifications_muted_until, d.sort_order,
		       t.last_status, t.last_quality, host(t.ip),
		       p.dashboard_id, p.name AS panel_name, db2.name AS dashboard_name, d.note
		FROM devices d
		JOIN targets t ON t.id = d.target_id
		JOIN panels p ON p.id = d.panel_id
		JOIN dashboards db2 ON db2.id = p.dashboard_id
		WHERE d.user_id = $1 AND (d.name ILIKE $2 OR host(t.ip) ILIKE $2)
		ORDER BY db2.name, p.name, d.name
		LIMIT 50
	`, userID, like)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	devices := make([]domain.Device, 0)
	for rows.Next() {
		var dev domain.Device
		if err := rows.Scan(
			&dev.ID, &dev.PanelID, &dev.UserID, &dev.Name, &dev.TargetID, &dev.Type, &dev.IsCritical,
			&dev.NotificationsMuted, &dev.NotificationsMutedAlways, &dev.NotificationsMutedUntil, &dev.SortOrder,
			&dev.Status, &dev.Quality, &dev.IP,
			&dev.DashboardID, &dev.PanelName, &dev.DashboardName, &dev.Note,
		); err != nil {
			return nil, err
		}
		devices = append(devices, dev)
	}
	return devices, rows.Err()
}

// TopologyNodeNameExistsInTopology reports whether a node with the given name
// (case- and whitespace-insensitive) already exists in the topology,
// excluding excludeNodeID (pass 0 when checking for a new node).
func (s *Store) TopologyNodeNameExistsInTopology(ctx context.Context, topologyID int64, name string, excludeNodeID int64) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM topology_nodes
			WHERE topology_id = $1
			  AND id != $2
			  AND lower(trim(name)) = lower(trim($3))
		)
	`, topologyID, excludeNodeID, name).Scan(&exists)
	return exists, err
}

// TopologyNodeIPExistsInTopology reports whether another node in the
// topology already resolves to the given IP - either a standalone node's own
// ip column, or a linked node's device's target IP.
func (s *Store) TopologyNodeIPExistsInTopology(ctx context.Context, topologyID int64, ip string, excludeNodeID int64) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM topology_nodes n
			LEFT JOIN devices d ON d.id = n.device_id
			LEFT JOIN targets t ON t.id = d.target_id
			WHERE n.topology_id = $1
			  AND n.id != $2
			  AND COALESCE(t.ip, n.ip) = $3::inet
		)
	`, topologyID, excludeNodeID, ip).Scan(&exists)
	return exists, err
}

func (s *Store) GetTopologyNode(ctx context.Context, id int64) (*domain.TopologyNode, error) {
	var n domain.TopologyNode
	err := s.pool.QueryRow(ctx, `
		SELECT id, topology_id, name, type, x, y, device_id, host(ip), status FROM topology_nodes WHERE id = $1
	`, id).Scan(&n.ID, &n.TopologyID, &n.Name, &n.Type, &n.X, &n.Y, &n.DeviceID, &n.IP, &n.Status)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// GetTopologyNodeWithDevice returns the node with LinkedDevice populated when
// device_id is set - used to return a fully-joined node from the create/update
// handlers without requiring the caller to refetch the whole topology.
func (s *Store) GetTopologyNodeWithDevice(ctx context.Context, id int64) (*domain.TopologyNode, error) {
	node, err := s.GetTopologyNode(ctx, id)
	if err != nil {
		return nil, err
	}
	if node.DeviceID != nil {
		deviceMap, err := s.getDevicesByIDs(ctx, []int64{*node.DeviceID})
		if err != nil {
			return nil, err
		}
		if dev, ok := deviceMap[*node.DeviceID]; ok {
			devCopy := dev
			node.LinkedDevice = &devCopy
		}
	}
	return node, nil
}

func (s *Store) CreateTopologyNode(ctx context.Context, topologyID int64, name, nodeType string, x, y float64, deviceID *int64, ip *string, status string) (*domain.TopologyNode, error) {
	var n domain.TopologyNode
	err := s.pool.QueryRow(ctx, `
		INSERT INTO topology_nodes (topology_id, name, type, x, y, device_id, ip, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, topology_id, name, type, x, y, device_id, host(ip), status
	`, topologyID, name, nodeType, x, y, deviceID, ip, status).
		Scan(&n.ID, &n.TopologyID, &n.Name, &n.Type, &n.X, &n.Y, &n.DeviceID, &n.IP, &n.Status)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func (s *Store) UpdateTopologyNode(ctx context.Context, id int64, name, nodeType string, deviceID *int64, ip *string, status string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE topology_nodes SET name = $2, type = $3, device_id = $4, ip = $5, status = $6 WHERE id = $1
	`, id, name, nodeType, deviceID, ip, status)
	return err
}

func (s *Store) UpdateTopologyNodePosition(ctx context.Context, id int64, x, y float64) error {
	_, err := s.pool.Exec(ctx, `UPDATE topology_nodes SET x = $2, y = $3 WHERE id = $1`, id, x, y)
	return err
}

// DeleteTopologyNode removes the node; topology_edges referencing it cascade via FK.
func (s *Store) DeleteTopologyNode(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM topology_nodes WHERE id = $1`, id)
	return err
}

func (s *Store) GetTopologyEdge(ctx context.Context, id int64) (*domain.TopologyEdge, error) {
	var e domain.TopologyEdge
	err := s.pool.QueryRow(ctx, `
		SELECT id, topology_id, node_a_id, node_b_id, label, label_size FROM topology_edges WHERE id = $1
	`, id).Scan(&e.ID, &e.TopologyID, &e.NodeAID, &e.NodeBID, &e.Label, &e.LabelSize)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Store) CreateTopologyEdge(ctx context.Context, topologyID, nodeAID, nodeBID int64, label string) (*domain.TopologyEdge, error) {
	var labelVal *string
	if label != "" {
		labelVal = &label
	}
	var e domain.TopologyEdge
	err := s.pool.QueryRow(ctx, `
		INSERT INTO topology_edges (topology_id, node_a_id, node_b_id, label)
		VALUES ($1, $2, $3, $4)
		RETURNING id, topology_id, node_a_id, node_b_id, label, label_size
	`, topologyID, nodeAID, nodeBID, labelVal).
		Scan(&e.ID, &e.TopologyID, &e.NodeAID, &e.NodeBID, &e.Label, &e.LabelSize)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Store) UpdateTopologyEdgeLabel(ctx context.Context, id int64, label string) error {
	var labelVal *string
	if label != "" {
		labelVal = &label
	}
	_, err := s.pool.Exec(ctx, `UPDATE topology_edges SET label = $2 WHERE id = $1`, id, labelVal)
	return err
}

func (s *Store) UpdateTopologyEdgeLabelSize(ctx context.Context, id int64, labelSize int) error {
	_, err := s.pool.Exec(ctx, `UPDATE topology_edges SET label_size = $2 WHERE id = $1`, id, labelSize)
	return err
}

func (s *Store) UpdateTopologyEdgeEndpoints(ctx context.Context, id, nodeAID, nodeBID int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE topology_edges SET node_a_id = $2, node_b_id = $3 WHERE id = $1`, id, nodeAID, nodeBID)
	return err
}

func (s *Store) DeleteTopologyEdge(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM topology_edges WHERE id = $1`, id)
	return err
}

func (s *Store) GetTopologyBlock(ctx context.Context, id int64) (*domain.TopologyBlock, error) {
	var b domain.TopologyBlock
	err := s.pool.QueryRow(ctx, `
		SELECT id, topology_id, title, title_size, note, note_size, color, x, y, width, height FROM topology_blocks WHERE id = $1
	`, id).Scan(&b.ID, &b.TopologyID, &b.Title, &b.TitleSize, &b.Note, &b.NoteSize, &b.Color, &b.X, &b.Y, &b.Width, &b.Height)
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Store) CreateTopologyBlock(ctx context.Context, topologyID int64, title, color string, titleSize int, note *string, noteSize int, x, y, width, height float64) (*domain.TopologyBlock, error) {
	var b domain.TopologyBlock
	err := s.pool.QueryRow(ctx, `
		INSERT INTO topology_blocks (topology_id, title, title_size, note, note_size, color, x, y, width, height)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, topology_id, title, title_size, note, note_size, color, x, y, width, height
	`, topologyID, title, titleSize, note, noteSize, color, x, y, width, height).
		Scan(&b.ID, &b.TopologyID, &b.Title, &b.TitleSize, &b.Note, &b.NoteSize, &b.Color, &b.X, &b.Y, &b.Width, &b.Height)
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// UpdateTopologyBlock updates the block's editable content (title/title
// size/note/note size/color) - pairs with UpdateTopologyBlockGeometry, which
// handles position/size separately so drag/resize persistence calls don't
// need to round-trip the text fields.
func (s *Store) UpdateTopologyBlock(ctx context.Context, id int64, title, color string, titleSize int, note *string, noteSize int) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE topology_blocks SET title = $2, title_size = $3, note = $4, note_size = $5, color = $6 WHERE id = $1
	`, id, title, titleSize, note, noteSize, color)
	return err
}

func (s *Store) UpdateTopologyBlockGeometry(ctx context.Context, id int64, x, y, width, height float64) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE topology_blocks SET x = $2, y = $3, width = $4, height = $5 WHERE id = $1
	`, id, x, y, width, height)
	return err
}

func (s *Store) DeleteTopologyBlock(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM topology_blocks WHERE id = $1`, id)
	return err
}
