package availability

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"
)

// variantRow is what a refresh needs to know about a variant.
type variantRow struct {
	ShopifyVariantID  string
	FulfillmentType   string
	InventoryQuantity int
	InventoryTracked  bool
	StockLevels       []byte
}

type variantUpdate struct {
	Levels Levels
	// Nil leaves the column as it is.
	InventoryQuantity *int
	FulfillmentType   *string
}

// Store reads pre-order commitments and saves calculated stock.
type Store interface {
	// ListVariants returns the given variants, or every variant of a live product when ids is nil.
	ListVariants(ctx context.Context, ids []string) ([]variantRow, error)
	LoadReservedInput(ctx context.Context, variantIDs []string) (reservedInput, error)
	SaveVariant(ctx context.Context, variantID string, update variantUpdate) error
}

type PostgresStore struct {
	db *gorm.DB
}

func NewPostgresStore(db *gorm.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

func (s *PostgresStore) ListVariants(ctx context.Context, ids []string) ([]variantRow, error) {
	q := s.db.WithContext(ctx).Table("product_variants v").
		Select("v.shopify_variant_id, v.fulfillment_type, v.inventory_quantity, v.inventory_tracked, v.stock_levels")
	if ids != nil {
		q = q.Where("v.shopify_variant_id IN ?", ids)
	} else {
		q = q.Joins("JOIN products p ON p.id = v.product_id").Where("p.status <> ?", "deleted")
	}
	var rows []variantRow
	err := q.Order("v.shopify_variant_id").Scan(&rows).Error
	return rows, err
}

func (s *PostgresStore) LoadReservedInput(ctx context.Context, variantIDs []string) (reservedInput, error) {
	var in reservedInput
	db := s.db.WithContext(ctx)
	// Deposits are paid for every order except the local "pending_payment" ones.
	err := db.Raw(`
		SELECT li.id, li.order_id, li.shopify_variant_id, li.quantity, li.item_status
		FROM order_line_items li
		JOIN orders o ON o.id = li.order_id
		WHERE li.type = 'pre_order'
		  AND li.shopify_variant_id IN ?
		  AND li.item_status <> 'cancelled'
		  AND o.aggregate_status NOT IN ('pending_payment', 'cancelled', 'completed')
		  AND NOT EXISTS (
		      SELECT 1 FROM preorder_settlements st
		      WHERE st.order_line_item_id = li.id AND st.status = 'expired')`, variantIDs).
		Scan(&in.Lines).Error
	if err != nil || len(in.Lines) == 0 {
		return in, err
	}

	lineIDs := make([]string, 0, len(in.Lines))
	orderIDs := make([]string, 0, len(in.Lines))
	seen := make(map[string]bool)
	for _, l := range in.Lines {
		lineIDs = append(lineIDs, l.ID)
		if !seen[l.OrderID] {
			seen[l.OrderID] = true
			orderIDs = append(orderIDs, l.OrderID)
		}
	}
	for _, step := range []struct {
		dest  interface{}
		query string
		args  interface{}
	}{
		{&in.Shipments, `
			SELECT id, order_id, COALESCE(batch_id::text, '') AS batch_id, warehouse_origin AS warehouse,
			       COALESCE(balance_method, '') = 'order_edit' AS order_edit
			FROM preorder_shipments WHERE order_id IN ? ORDER BY created_at`, orderIDs},
		{&in.Allocations, `
			SELECT order_line_item_id, batch_id::text AS batch_id, SUM(quantity) AS quantity
			FROM preorder_batch_allocations
			WHERE order_line_item_id IN ? AND status = 'committed'
			GROUP BY order_line_item_id, batch_id ORDER BY batch_id`, lineIDs},
		{&in.BalanceLines, `
			SELECT shipment_id, order_line_item_id, quantity
			FROM preorder_balance_lines WHERE order_line_item_id IN ?`, lineIDs},
		{&in.Shipped, `
			SELECT fl.order_line_item_id, COALESCE(f.batch_id::text, '') AS batch_id, SUM(fl.quantity) AS quantity
			FROM fulfillment_line_items fl JOIN fulfillments f ON f.id = fl.fulfillment_id
			WHERE fl.order_line_item_id IN ?
			GROUP BY fl.order_line_item_id, f.batch_id`, lineIDs},
	} {
		if err := db.Raw(step.query, step.args).Scan(step.dest).Error; err != nil {
			return reservedInput{}, err
		}
	}
	return in, nil
}

func (s *PostgresStore) SaveVariant(ctx context.Context, variantID string, update variantUpdate) error {
	levels, err := json.Marshal(update.Levels)
	if err != nil {
		return err
	}
	updates := map[string]interface{}{
		"stock_levels": gorm.Expr("?::jsonb", string(levels)),
		"updated_at":   gorm.Expr("now()"),
	}
	if update.InventoryQuantity != nil {
		updates["inventory_quantity"] = *update.InventoryQuantity
	}
	if update.FulfillmentType != nil {
		updates["fulfillment_type"] = *update.FulfillmentType
	}
	return s.db.WithContext(ctx).Table("product_variants").
		Where("shopify_variant_id = ?", variantID).Updates(updates).Error
}
