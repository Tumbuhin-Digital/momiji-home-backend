ALTER TABLE stock_locks DROP COLUMN IF EXISTS warehouse_origin;
ALTER TABLE orders DROP COLUMN IF EXISTS ship_ready_placed_at;
ALTER TABLE orders DROP COLUMN IF EXISTS ship_ready_origins;
