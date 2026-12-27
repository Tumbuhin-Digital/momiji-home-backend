BEGIN;

UPDATE warehouses SET is_default = false, updated_at = now() WHERE code = 'west' AND is_default;
UPDATE warehouses SET is_default = true, updated_at = now() WHERE code = 'east' AND NOT is_default;

COMMIT;
