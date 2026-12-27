-- Stock per warehouse as last calculated: what Shopify has, what pre-orders still need, and
-- what is free to sell. Shown to admins; inventory_quantity holds the free total once the
-- status follows stock (AUTO_SHIP_READY=on).
ALTER TABLE product_variants ADD COLUMN IF NOT EXISTS stock_levels JSONB;
