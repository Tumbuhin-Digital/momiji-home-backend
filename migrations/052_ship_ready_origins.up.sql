-- Which warehouse each ship-ready unit ships from, chosen at checkout from the stock per
-- warehouse. ship_ready_placed_at is set once Shopify ships the lines from those locations.
ALTER TABLE orders ADD COLUMN IF NOT EXISTS ship_ready_origins JSONB;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS ship_ready_placed_at TIMESTAMPTZ;

-- Units held by an open checkout, per warehouse. NULL when stock per warehouse is unknown.
ALTER TABLE stock_locks ADD COLUMN IF NOT EXISTS warehouse_origin VARCHAR(10);
