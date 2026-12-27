DROP INDEX IF EXISTS warehouses_one_ship_ready_default;
ALTER TABLE warehouses DROP COLUMN IF EXISTS is_ship_ready_default;
