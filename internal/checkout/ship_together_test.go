package checkout

import (
	"context"
	"testing"

	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/cart"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/preorderbatch"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/product"
)

type stubBatchPreviewer struct {
	result *preorderbatch.AllocateResult
	err    error
}

func (s *stubBatchPreviewer) PreviewAllocation(context.Context, string, int, *string, *string) (*preorderbatch.AllocateResult, error) {
	return s.result, s.err
}

func TestShipTogetherApplies(t *testing.T) {
	t.Parallel()

	ready := []cart.CartItem{{VariantID: "v1"}}
	if !shipTogetherApplies(true, ready) {
		t.Fatal("a cart with ship-ready items can be shipped later")
	}
	if shipTogetherApplies(true, nil) {
		t.Fatal("an all pre-order cart is an ordinary pre-order")
	}
	if shipTogetherApplies(false, ready) {
		t.Fatal("must stay off when not requested")
	}
}

type fixedCartService struct {
	cart.CartService
	res *cart.CartResponse
}

func (s fixedCartService) GetCartResponse(context.Context, *string, *string) (*cart.CartResponse, error) {
	return s.res, nil
}

type stubCheckoutStore struct{ StockLockStore }

func (stubCheckoutStore) UpsertCheckoutSession(context.Context, *CheckoutSession) error { return nil }

func draftHasAttr(shop *recordingManualShopClient, key, value string) bool {
	return draftAttr(shop.lastDraft.CustomAttributes, key) == value
}

// A cart of only ship-ready items bought as "ship later": every line is a 50% deposit, no
// stock is locked (stockLockService is nil and would panic), and the origin the browser
// sends is ignored in favour of the default warehouse.
func TestInitiateCheckout_ShipLaterWithOnlyShipReadyItems(t *testing.T) {
	shop := &recordingManualShopClient{}
	products := &stubProductService{variants: map[string]*product.VariantDTO{
		"gid://v/1": {ID: "gid://v/1", Title: "Shelf", WSPrice: "180.00", FulfillmentType: product.FulfillmentTypeShipReady, InventoryQuantity: 10, WeightKg: 4},
	}}
	svc := newManualOrderService(products, shop)
	svc.store = stubCheckoutStore{testZipStore()}
	svc.cartService = fixedCartService{res: &cart.CartResponse{ShipReady: []cart.CartItem{
		{VariantID: "gid://v/1", Title: "Shelf", Quantity: 2, UnitPrice: "180.00", Weight: 4, WeightUnit: "KILOGRAMS"},
	}}}

	_, err := svc.InitiateCheckout(context.Background(), nil, nil, InitiateCheckoutRequest{
		FirstName: "Jane", LastName: "Doe", Phone: "+15551234567", Address1: "1 Main St",
		City: "New York", State: "NY", Zip: "10001", Country: "US",
		ShippingMethod: "ups_ground", ShipTogether: true, Origin: "west",
	})
	if err != nil {
		t.Fatalf("InitiateCheckout error: %v", err)
	}
	if len(shop.lastDraft.LineItems) != 2 || shop.lastDraft.LineItems[0].VariantID != "" {
		t.Fatalf("expected a deposit line plus the shipping deposit, got %+v", shop.lastDraft.LineItems)
	}
	if shop.lastDraft.ShippingLine != nil {
		t.Fatal("ship-ready shipping must not be charged")
	}
	if !draftHasAttr(shop, "ship_together", "true") || !draftHasAttr(shop, "preorder_warehouse_origin", "east") {
		t.Fatalf("unexpected attributes: %+v", shop.lastDraft.CustomAttributes)
	}
}

func TestCreateManualOrder_ShipLaterKeepsAdminWarehouse(t *testing.T) {
	shop := &recordingManualShopClient{}
	svc := newManualOrderService(&stubProductService{variants: map[string]*product.VariantDTO{
		"gid://v/1": {ID: "gid://v/1", Title: "Shelf", WSPrice: "180.00", FulfillmentType: product.FulfillmentTypeShipReady, InventoryQuantity: 10, WeightKg: 4},
	}}, shop)

	_, err := svc.CreateManualOrder(context.Background(), ManualOrderRequest{
		Email: "jane@example.com", FirstName: "Jane", LastName: "Doe", Phone: "+15551234567",
		Address1: "1 Main St", City: "New York", State: "NY", Zip: "10001", Country: "US",
		ShippingMethod: "ups_ground", ShipTogether: true, Origin: "west",
		LineItems: []ManualOrderLineItem{{VariantID: "gid://v/1", Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("CreateManualOrder error: %v", err)
	}
	if !draftHasAttr(shop, "ship_together", "true") || !draftHasAttr(shop, "preorder_warehouse_origin", "west") {
		t.Fatalf("unexpected attributes: %+v", shop.lastDraft.CustomAttributes)
	}
}

func TestApplyShipTogetherSegments_ReclassifiesShipReady(t *testing.T) {
	t.Parallel()

	shipReady := []cart.CartItem{
		{VariantID: "v1", Quantity: 2, UnitPrice: "100.00", Title: "Ready"},
	}
	preOrder := []cart.CartItem{
		{VariantID: "v2", Quantity: 1, UnitPrice: "50.00", Title: "Pre"},
	}

	gotShip, gotPre := applyShipTogetherSegments(shipReady, preOrder, false)
	if len(gotShip) != 1 || len(gotPre) != 1 {
		t.Fatalf("unticked: expected segments unchanged, got ship=%d pre=%d", len(gotShip), len(gotPre))
	}

	gotShip, gotPre = applyShipTogetherSegments(shipReady, preOrder, true)
	if len(gotShip) != 0 {
		t.Fatalf("ticked: expected no ship-ready items, got %d", len(gotShip))
	}
	if len(gotPre) != 2 {
		t.Fatalf("ticked: expected 2 preorder items, got %d", len(gotPre))
	}

	lines := buildDraftLinesFromSegments(gotShip, gotPre)
	if len(lines) != 2 {
		t.Fatalf("expected 2 draft lines, got %d", len(lines))
	}
	for i, line := range lines {
		if line.VariantID != "" {
			t.Fatalf("line %d should be custom preorder (no variant id), got %q", i, line.VariantID)
		}
		hasPreorderType := false
		for _, attr := range line.CustomAttributes {
			if attr.Key == "type" && attr.Value == "preorder_dp" {
				hasPreorderType = true
			}
		}
		if !hasPreorderType {
			t.Fatalf("line %d missing preorder_dp attribute: %+v", i, line)
		}
	}
}

func TestApplyShipTogetherSegments_MergesSameVariant(t *testing.T) {
	t.Parallel()

	shipReady := []cart.CartItem{
		{VariantID: "v1", Quantity: 1, UnitPrice: "40.00", Title: "Same"},
	}
	preOrder := []cart.CartItem{
		{VariantID: "v1", Quantity: 3, UnitPrice: "40.00", Title: "Same"},
	}

	_, gotPre := applyShipTogetherSegments(shipReady, preOrder, true)
	if len(gotPre) != 1 {
		t.Fatalf("expected merged single line, got %d", len(gotPre))
	}
	if gotPre[0].Quantity != 4 {
		t.Fatalf("expected qty 4, got %d", gotPre[0].Quantity)
	}
	if gotPre[0].Subtotal != "160.00" {
		t.Fatalf("expected subtotal 160.00, got %q", gotPre[0].Subtotal)
	}
}

func TestFormatShipTogetherHoldNote(t *testing.T) {
	t.Parallel()

	got := formatShipTogetherHoldNote("September Batch")
	want := "DO NOT FULFIL ANY ITEM IN THIS ORDER UNTIL September Batch"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCollectCheckoutBatchNames(t *testing.T) {
	t.Parallel()

	previewer := &stubBatchPreviewer{
		result: &preorderbatch.AllocateResult{
			Allocations: []preorderbatch.BatchAllocationLine{
				{BatchName: "October Batch"},
				{BatchName: "September Batch"},
			},
		},
	}

	names, err := collectCheckoutBatchNames(
		context.Background(),
		previewer,
		[]cart.CartItem{{VariantID: "v1", Quantity: 2}},
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if names != "October Batch, September Batch" {
		t.Fatalf("got %q", names)
	}
}
