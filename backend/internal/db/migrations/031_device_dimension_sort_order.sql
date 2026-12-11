ALTER TABLE device_dimension_history
    ADD COLUMN IF NOT EXISTS sort_order INTEGER;

UPDATE device_dimension_history dh
SET sort_order = d.sort_order
FROM devices d
WHERE dh.device_id = d.id
  AND dh.sort_order IS NULL;
