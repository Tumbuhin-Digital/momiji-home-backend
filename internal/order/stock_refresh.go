package order

import "context"

// StockRefresher recalculates what may be sold after a pre-order changed. It handles its own
// failures: a periodic refresh catches up.
type StockRefresher interface {
	RefreshVariants(ctx context.Context, variantIDs []string)
}

func (s *service) SetStockRefresher(r StockRefresher) {
	s.stockRefresher = r
}

func (s *service) refreshStock(ctx context.Context, items []OrderItem) {
	if s.stockRefresher != nil {
		s.stockRefresher.RefreshVariants(ctx, VariantIDs(items))
	}
}

// VariantIDs lists the distinct variants of the items.
func VariantIDs(items []OrderItem) []string {
	seen := make(map[string]bool, len(items))
	var out []string
	for _, it := range items {
		if it.ShopifyVariantID != "" && !seen[it.ShopifyVariantID] {
			seen[it.ShopifyVariantID] = true
			out = append(out, it.ShopifyVariantID)
		}
	}
	return out
}
