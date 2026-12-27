package checkout

import (
	"context"
	"errors"
	"testing"

	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/cart"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/platform/shopify"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/product"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/warehouse"
)

type connectedResolver struct{ stubWarehouseResolver }

func (r connectedResolver) ResolveOrigin(segment, requested string) string {
	if segment == warehouse.SegmentShipReady {
		return warehouse.CodeEast
	}
	return r.stubWarehouseResolver.ResolveOrigin(segment, requested)
}

func (r connectedResolver) GetOrigin(ctx context.Context, code string) (warehouse.Origin, error) {
	origin, err := r.stubWarehouseResolver.GetOrigin(ctx, code)
	origin.Code, origin.ShopifyLocationID = code, "loc-"+code
	return origin, err
}

type stubLocationStock struct {
	stock map[string]shopify.VariantLocationStock
	err   error
}

func (s stubLocationStock) GetVariantStockAtLocations(context.Context, []string, []string) (map[string]shopify.VariantLocationStock, error) {
	return s.stock, s.err
}

type otherLocksStore struct {
	StockLockStore
	locks map[string]map[string]int
}

func (s otherLocksStore) GetOtherLocksByWarehouse(context.Context, []string, *string, *string) (map[string]map[string]int, error) {
	return s.locks, nil
}

func splitStockService() (*service, *recordingManualShopClient) {
	shop := &recordingManualShopClient{}
	svc := newManualOrderService(&stubProductService{variants: map[string]*product.VariantDTO{
		"v1": {ID: "v1", Title: "Shelf", WSPrice: "100.00", FulfillmentType: product.FulfillmentTypeShipReady, InventoryQuantity: 10, WeightKg: 4},
	}}, shop)
	svc.warehouseResolver = connectedResolver{}
	svc.locationStock = stubLocationStock{stock: map[string]shopify.VariantLocationStock{
		"v1": {Tracked: true, Available: map[string]int{"loc-east": 3, "loc-west": 4}},
	}}
	return svc, shop
}

func splitOrder(qty int) ManualOrderRequest {
	return ManualOrderRequest{
		Email: "jane@example.com", FirstName: "Jane", LastName: "Doe", Phone: "+15551234567",
		Address1: "1 Main St", City: "New York", State: "NY", Zip: "10001", Country: "US",
		LineItems: []ManualOrderLineItem{{VariantID: "v1", Quantity: qty}},
	}
}

func TestShipReadyOrigins_SplitCartIsRatedPerWarehouse(t *testing.T) {
	svc, shop := splitStockService()
	if _, err := svc.CreateManualOrder(context.Background(), splitOrder(5)); err != nil {
		t.Fatalf("CreateManualOrder error: %v", err)
	}
	want := `[{"variant_id":"v1","warehouse":"east","quantity":3},{"variant_id":"v1","warehouse":"west","quantity":2}]`
	if got := draftAttr(shop.lastDraft.CustomAttributes, warehouse.AllocationsAttribute); got != want {
		t.Fatalf("got origins %s, want %s", got, want)
	}

	req := ShippingRatesRequest{Name: "Jane Doe", Phone: "+15551234567", Address1: "1 Main St", City: "New York", State: "NY", Zip: "10001", Country: "US",
		Segment: "ship_ready", LineItems: []ShippingRateLineItem{{VariantID: "v1", Quantity: 1}}}
	one, err := svc.GetShippingRates(context.Background(), nil, nil, req)
	if err != nil {
		t.Fatalf("rates: %v", err)
	}
	req.LineItems[0].Quantity = 5
	two, err := svc.GetShippingRates(context.Background(), nil, nil, req)
	if err != nil {
		t.Fatalf("rates: %v", err)
	}
	// The stub carrier charges $12 per shipment, plus the 10% buffer.
	if one[0].Cost != "13.20" || one[0].Shipments != 1 || two[0].Cost != "26.40" || two[0].Shipments != 2 {
		t.Fatalf("unexpected rates: %+v / %+v", one[0], two[0])
	}
}

func TestShipReadyOrigins_UnitsHeldByOtherCheckoutsAreNotFree(t *testing.T) {
	svc, shop := splitStockService()
	svc.store = otherLocksStore{testZipStore(), map[string]map[string]int{"v1": {"east": 3}}}
	if _, err := svc.CreateManualOrder(context.Background(), splitOrder(1)); err != nil {
		t.Fatalf("CreateManualOrder error: %v", err)
	}
	if got := draftAttr(shop.lastDraft.CustomAttributes, warehouse.AllocationsAttribute); got != `[{"variant_id":"v1","warehouse":"west","quantity":1}]` {
		t.Fatalf("expected west, got %s", got)
	}
}

func TestShipReadyOrigins_UnknownStockUsesDefaultAndDirectsNothing(t *testing.T) {
	svc, _ := splitStockService()
	items := []cart.CartItem{{VariantID: "v1", Quantity: 5}}
	assertDefault := func(name string) {
		t.Helper()
		plan := svc.planShipReady(context.Background(), nil, nil, items)
		if plan.fromStock || len(plan.allocations) != 1 || plan.allocations[0].Warehouse != warehouse.CodeEast {
			t.Fatalf("%s: unexpected plan %+v", name, plan)
		}
		if attrs := plan.applyToDraft(context.Background(), nil); len(attrs) != 0 {
			t.Fatalf("%s: nothing may be recorded, got %+v", name, attrs)
		}
	}
	svc.locationStock = stubLocationStock{err: errors.New("shopify down")}
	assertDefault("shopify down")
	svc, _ = splitStockService()
	svc.warehouseResolver = stubWarehouseResolver{}
	assertDefault("warehouses not connected")
}
