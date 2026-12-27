package product

import (
	"context"
	"testing"
)

type stubStockKeeper struct {
	store  *MockProductStore
	free   int
	active bool
}

func (s stubStockKeeper) Active(context.Context) bool          { return s.active }
func (s stubStockKeeper) RefreshAll(ctx context.Context) error { return nil }
func (s stubStockKeeper) Refresh(ctx context.Context, ids []string) error {
	for _, id := range ids {
		status := "pre_order"
		if s.free > 0 {
			status = "ship_ready"
		}
		_ = s.store.UpdateInventoryQuantity(ctx, id, s.free)
		_ = s.store.UpdateVariantFulfillmentType(ctx, id, status)
	}
	return nil
}

func TestUpdateVariantStatus_FollowsStock(t *testing.T) {
	ctx := context.Background()
	setup := func(active, tracked bool) (*ProductVariant, *service) {
		variant := &ProductVariant{ShopifyVariantID: "v1", FulfillmentType: "inactive", InventoryQuantity: 4, InventoryTracked: tracked}
		store := &MockProductStore{Variants: map[string]*ProductVariant{"v1": variant}}
		return variant, &service{store: store, stock: stubStockKeeper{store: store, free: 4, active: active}}
	}

	variant, svc := setup(true, true)
	if _, err := svc.UpdateVariantStatus(ctx, "v1", StatusAutomatic); err != nil || variant.FulfillmentType != "ship_ready" {
		t.Fatalf("automatic must give the status of the stock, got %s, %v", variant.FulfillmentType, err)
	}
	for _, status := range []string{"pre_order", "ship_ready"} {
		if _, err := svc.UpdateVariantStatus(ctx, "v1", status); err == nil {
			t.Fatalf("%s must be rejected while the status is automatic", status)
		}
	}
	if _, err := svc.UpdateVariantStatus(ctx, "v1", "inactive"); err != nil || variant.FulfillmentType != "inactive" {
		t.Fatalf("an admin must be able to stop selling, got %s, %v", variant.FulfillmentType, err)
	}

	variant, svc = setup(true, false)
	if _, err := svc.UpdateVariantStatus(ctx, "v1", "pre_order"); err != nil || variant.FulfillmentType != "pre_order" {
		t.Fatalf("an untracked product stays manual, got %s, %v", variant.FulfillmentType, err)
	}
	_, svc = setup(false, true)
	if _, err := svc.UpdateVariantStatus(ctx, "v1", StatusAutomatic); err == nil {
		t.Fatal("automatic must not be offered while statuses are set by hand")
	}
}
