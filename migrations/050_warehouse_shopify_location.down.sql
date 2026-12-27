DROP INDEX IF EXISTS warehouses_shopify_location_id_key;
ALTER TABLE warehouses DROP COLUMN IF EXISTS shopify_location_id;
