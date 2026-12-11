ALTER TABLE panels
  ADD COLUMN IF NOT EXISTS sort_order INTEGER NOT NULL DEFAULT 0;

WITH ordered_panels AS (
  SELECT
    id,
    ROW_NUMBER() OVER (
      PARTITION BY dashboard_id
      ORDER BY id
    ) - 1 AS next_sort_order
  FROM panels
)
UPDATE panels AS p
SET sort_order = op.next_sort_order
FROM ordered_panels AS op
WHERE p.id = op.id;

CREATE INDEX IF NOT EXISTS idx_panels_dashboard_sort_order
  ON panels (dashboard_id, sort_order, id);
