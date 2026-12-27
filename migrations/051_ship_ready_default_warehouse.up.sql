-- The warehouse ship-ready orders are rated from, separate from the pre-order default.
-- It was always east in code, so east stays the starting value.
BEGIN;

ALTER TABLE warehouses ADD COLUMN IF NOT EXISTS is_ship_ready_default BOOLEAN NOT NULL DEFAULT false;

CREATE UNIQUE INDEX IF NOT EXISTS warehouses_one_ship_ready_default
    ON warehouses (is_ship_ready_default) WHERE is_ship_ready_default;

UPDATE warehouses SET is_ship_ready_default = true
WHERE code = 'east' AND NOT EXISTS (SELECT 1 FROM warehouses w WHERE w.is_ship_ready_default);

COMMIT;
