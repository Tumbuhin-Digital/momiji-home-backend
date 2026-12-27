-- The Shopify location that holds this warehouse's stock. NULL = not connected yet.
ALTER TABLE warehouses ADD COLUMN IF NOT EXISTS shopify_location_id VARCHAR(100);

CREATE UNIQUE INDEX IF NOT EXISTS warehouses_shopify_location_id_key
    ON warehouses (shopify_location_id) WHERE shopify_location_id IS NOT NULL;
