-- Pre-orders now ship from the default warehouse chosen in Settings. Until this release the
-- checkout page always sent "west", so keep that behaviour. A warehouse without a complete
-- address cannot be rated, so west only becomes the default once its address is filled in.
BEGIN;

UPDATE warehouses SET is_default = false, updated_at = now()
WHERE code <> 'west'
  AND is_default
  AND EXISTS (
      SELECT 1 FROM warehouses w
      WHERE w.code = 'west'
        AND trim(w.address1) <> '' AND trim(w.city) <> ''
        AND trim(w.state) <> '' AND trim(w.zip) <> ''
  );

UPDATE warehouses SET is_default = true, updated_at = now()
WHERE code = 'west'
  AND NOT EXISTS (SELECT 1 FROM warehouses w WHERE w.is_default)
  AND trim(address1) <> '' AND trim(city) <> ''
  AND trim(state) <> '' AND trim(zip) <> '';

COMMIT;
