CREATE TABLE IF NOT EXISTS topologies (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  note TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_topologies_user_lower_name
  ON topologies (user_id, lower(name));

CREATE TABLE IF NOT EXISTS topology_nodes (
  id BIGSERIAL PRIMARY KEY,
  topology_id BIGINT NOT NULL REFERENCES topologies(id) ON DELETE CASCADE,
  device_id BIGINT REFERENCES devices(id) ON DELETE SET NULL,
  name TEXT NOT NULL,
  type TEXT NOT NULL CHECK (type IN ('Router', 'Switch', 'Firewall', 'Server', 'End Device')),
  x DOUBLE PRECISION NOT NULL DEFAULT 0,
  y DOUBLE PRECISION NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_topology_nodes_topology_id ON topology_nodes (topology_id);
CREATE INDEX IF NOT EXISTS idx_topology_nodes_device_id ON topology_nodes (device_id);

CREATE TABLE IF NOT EXISTS topology_edges (
  id BIGSERIAL PRIMARY KEY,
  topology_id BIGINT NOT NULL REFERENCES topologies(id) ON DELETE CASCADE,
  node_a_id BIGINT NOT NULL REFERENCES topology_nodes(id) ON DELETE CASCADE,
  node_b_id BIGINT NOT NULL REFERENCES topology_nodes(id) ON DELETE CASCADE,
  label TEXT,
  CHECK (node_a_id <> node_b_id)
);

CREATE INDEX IF NOT EXISTS idx_topology_edges_topology_id ON topology_edges (topology_id);
CREATE INDEX IF NOT EXISTS idx_topology_edges_node_a_id ON topology_edges (node_a_id);
CREATE INDEX IF NOT EXISTS idx_topology_edges_node_b_id ON topology_edges (node_b_id);
