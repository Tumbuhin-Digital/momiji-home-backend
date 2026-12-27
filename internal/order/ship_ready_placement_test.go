package order

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/platform/shopify"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/warehouse"
)

const (
	eastLoc = "gid://shopify/Location/1"
	westLoc = "gid://shopify/Location/2"
)

func placementOrder(origins ...warehouse.Allocation) *Order {
	shopifyID, ready, deposit := "900", "gid://shopify/LineItem/11", "gid://shopify/LineItem/12"
	return &Order{
		ID: "order-1", ShopifyOrderID: &shopifyID, ShipReadyOrigins: origins,
		Items: []OrderItem{
			{Type: "ship_ready", ShopifyVariantID: "v1", ShopifyLineItemID: &ready, Quantity: 5},
			{Type: "pre_order", ShopifyVariantID: "v1", ShopifyLineItemID: &deposit, Quantity: 1},
		},
	}
}

func openFO(id, location string, lines ...shopify.FulfillmentOrderLineItemData) shopify.FulfillmentOrderData {
	return shopify.FulfillmentOrderData{ID: id, Status: "OPEN", AssignedLocationID: location, LineItems: lines}
}

func foLine(id, lineItemID string, qty int) shopify.FulfillmentOrderLineItemData {
	return shopify.FulfillmentOrderLineItemData{ID: id, LineItemID: lineItemID, VariantGID: "v1", TotalQuantity: qty, RemainingQuantity: qty}
}

func TestPlanShipReadyMoves(t *testing.T) {
	locations := map[string]string{warehouse.CodeEast: eastLoc, warehouse.CodeWest: westLoc}
	split := []warehouse.Allocation{{VariantID: "v1", Warehouse: "west", Quantity: 3}, {VariantID: "v1", Warehouse: "east", Quantity: 2}}
	move := func(qty int) []shipReadyMove {
		return []shipReadyMove{{"fo1", westLoc, []shopify.FulfillmentOrderLineQuantity{{ID: "l1", Quantity: qty}}}}
	}

	for name, tc := range map[string]struct {
		origins []warehouse.Allocation
		fos     []shopify.FulfillmentOrderData
		want    []shipReadyMove
	}{
		"moves only the units meant for the other location, and never the pre-order line": {
			split, []shopify.FulfillmentOrderData{openFO("fo1", eastLoc, foLine("l1", "11", 5), foLine("l2", "12", 1))}, move(3)},
		"already in place": {
			split, []shopify.FulfillmentOrderData{openFO("fo1", eastLoc, foLine("l1", "11", 2)), openFO("fo2", westLoc, foLine("l3", "11", 3))}, nil},
		"finishes a half-done placement": {
			split, []shopify.FulfillmentOrderData{openFO("fo1", eastLoc, foLine("l1", "11", 4)), openFO("fo2", westLoc, foLine("l3", "11", 1))}, move(2)},
		"shipped units count as placed": {
			[]warehouse.Allocation{{VariantID: "v1", Warehouse: "west", Quantity: 5}},
			[]shopify.FulfillmentOrderData{{ID: "fo2", Status: "CLOSED", AssignedLocationID: westLoc, LineItems: []shopify.FulfillmentOrderLineItemData{foLine("l3", "11", 5)}}}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := planShipReadyMoves(placementOrder(tc.origins...), locations, tc.fos); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

type placementStore struct {
	*updateShippingWarehouseStore
	placed int
}

func (s *placementStore) MarkShipReadyPlaced(context.Context, string) error {
	s.placed++
	now := time.Now()
	s.order.ShipReadyPlacedAt = &now
	return nil
}
func (s *placementStore) ListOrdersAwaitingShipReadyPlacement(context.Context, time.Time) ([]string, error) {
	return []string{"order-1"}, nil
}

type placementShop struct {
	shopify.Client
	fos []shopify.FulfillmentOrderData
}

func (s placementShop) FetchFulfillmentOrders(context.Context, string) ([]shopify.FulfillmentOrderData, error) {
	return s.fos, nil
}

type placementEditor struct {
	shopify.OrderEditor
	err   error
	moves int
}

func (e *placementEditor) MoveFulfillmentOrderLines(context.Context, string, string, []shopify.FulfillmentOrderLineQuantity) error {
	e.moves++
	return e.err
}

func TestPlaceShipReadyItems_RetriesUntilPlacedThenStops(t *testing.T) {
	store := &placementStore{updateShippingWarehouseStore: &updateShippingWarehouseStore{
		order: placementOrder(warehouse.Allocation{VariantID: "v1", Warehouse: "west", Quantity: 5}),
	}}
	editor := &placementEditor{err: errors.New("shopify down")}
	svc := &service{
		store: store, orderEditor: editor,
		shopClient:        placementShop{fos: []shopify.FulfillmentOrderData{openFO("fo1", eastLoc, foLine("l1", "11", 5))}},
		warehouseResolver: locationResolver{locations: map[string]string{"east": eastLoc, "west": westLoc}},
	}
	ctx := context.Background()

	if err := svc.PlaceShipReadyItems(ctx, "order-1"); err == nil || store.placed != 0 {
		t.Fatalf("a failed move must be reported and stay pending, err=%v placed=%d", err, store.placed)
	}
	editor.err = nil
	if err := svc.PlacePendingShipReadyItems(ctx); err != nil || store.placed != 1 {
		t.Fatalf("the retry must place the order, err=%v placed=%d", err, store.placed)
	}
	if err := svc.PlaceShipReadyItems(ctx, "order-1"); err != nil || editor.moves != 2 {
		t.Fatalf("a placed order must not be moved again, err=%v moves=%d", err, editor.moves)
	}
}
