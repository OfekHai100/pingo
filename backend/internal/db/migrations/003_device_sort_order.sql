ALTER TABLE devices
  ADD COLUMN IF NOT EXISTS sort_order INTEGER NOT NULL DEFAULT 0;

WITH ordered_devices AS (
  SELECT
    id,
    ROW_NUMBER() OVER (
      PARTITION BY panel_id
      ORDER BY id
    ) - 1 AS next_sort_order
  FROM devices
)
UPDATE devices AS d
SET sort_order = od.next_sort_order
FROM ordered_devices AS od
WHERE d.id = od.id;

CREATE INDEX IF NOT EXISTS idx_devices_panel_sort_order
  ON devices (panel_id, sort_order, id);
