package order

import (
	"context"
	"testing"
	"time"

	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/customer"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/platform/shipstation"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/warehouse"
)

type originRateClient struct{ shipstation.Client }

func (originRateClient) GetRates(context.Context, shipstation.RateRequest) ([]shipstation.Rate, error) {
	return []shipstation.Rate{{ServiceCode: "ups_ground", ShippingAmount: shipstation.Money{Currency: "USD", Amount: 20}}}, nil
}

// originZipStore knows the ZIPs of the test addresses.
type originZipStore struct{ *updateShippingWarehouseStore }

func (originZipStore) GetUSZipStateAbbr(_ context.Context, zip string) (string, bool) {
	state, ok := map[string]string{"10001": "NY", "91761": "CA"}[zip]
	return state, ok
}

type originResolver struct {
	warehouse.Resolver
	asked string
}

func (r *originResolver) GetOrigin(_ context.Context, code string) (warehouse.Origin, error) {
	r.asked = code
	return warehouse.Origin{Code: code, Name: "W", Address1: "1 St", City: "Ontario", State: "CA", Zip: "91761", Country: "US", GroundServiceCode: "ups_ground"}, nil
}

func changeOriginFixture() (*updateShippingWarehouseStore, []PackingItemDTO) {
	price := 50.0
	first, last, phone := "Jane", "Doe", "+15551234567"
	return &updateShippingWarehouseStore{
		order: &Order{
			ID:              "order-1",
			ShippingAddress: &customer.Address{FirstName: &first, LastName: &last, Phone: &phone, Address1: "1 Main St", City: "New York", Province: "NY", Zip: "10001", Country: "US"},
			Items: []OrderItem{
				{ID: "line-1", Type: "pre_order", ShopifyVariantID: "var-1", Quantity: 2, FulfillmentStep: 1},
			},
		},
		shipment: &PreorderShipment{ID: "ship-1", OrderID: "order-1", WarehouseOrigin: "west", FinalShippingPrice: &price},
	}, []PackingItemDTO{{LineItemID: "line-1", BoxCount: 2}}
}

func TestUpdatePreorderShipping_ChangesWarehouse(t *testing.T) {
	store, packing := changeOriginFixture()
	svc := &service{store: store}
	dto, err := svc.UpdatePreorderShipping(context.Background(), "", "order-1", UpdatePreorderShippingRequest{
		FinalShippingPrice: 70, Packing: packing, WarehouseOrigin: "east",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !store.upsertedShipment.OriginChanged || dto.WarehouseOrigin != "east" || *dto.FinalShippingPrice != "70.00" {
		t.Fatalf("expected the group in east at 70.00, got %+v", dto)
	}
}

func TestUpdatePreorderShipping_SameWarehouseIsNotAChange(t *testing.T) {
	store, packing := changeOriginFixture()
	svc := &service{store: store}
	if _, err := svc.UpdatePreorderShipping(context.Background(), "", "order-1", UpdatePreorderShippingRequest{
		FinalShippingPrice: 70, Packing: packing, WarehouseOrigin: "west",
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if store.upsertedShipment.OriginChanged {
		t.Fatal("expected no warehouse change")
	}
}

func TestPreorderShipping_WarehouseLockedAfterBalanceRequest(t *testing.T) {
	now := time.Now()
	orderEdit := BalanceMethodOrderEdit
	for name, lock := range map[string]func(*PreorderShipment){
		"invoice sent":         func(s *PreorderShipment) { s.InvoiceSentAt = &now },
		"order edit in flight": func(s *PreorderShipment) { s.BalanceMethod = &orderEdit },
	} {
		t.Run(name, func(t *testing.T) {
			store, packing := changeOriginFixture()
			lock(store.shipment)
			svc := &service{store: store}
			if _, err := svc.UpdatePreorderShipping(context.Background(), "", "order-1", UpdatePreorderShippingRequest{
				FinalShippingPrice: 70, Packing: packing, WarehouseOrigin: "east",
			}); err == nil {
				t.Fatal("expected saving another warehouse to be rejected")
			}
			if _, err := svc.CalculatePreorderShipping(context.Background(), "", "order-1", CalculatePreorderShippingRequest{
				Packing: packing, WarehouseOrigin: "east",
			}); err != errWarehouseOriginLocked {
				t.Fatalf("expected the warehouse to be locked, got %v", err)
			}
			if store.upsertedShipment != nil {
				t.Fatal("nothing may be saved")
			}
		})
	}
}

func TestCalculatePreorderShipping_OtherWarehouseIsOnlyAQuote(t *testing.T) {
	store, packing := changeOriginFixture()
	resolver := &originResolver{}
	svc := &service{store: originZipStore{store}, shipstationClient: originRateClient{}, warehouseResolver: resolver}

	res, err := svc.CalculatePreorderShipping(context.Background(), "", "order-1", CalculatePreorderShippingRequest{
		Packing: packing, WarehouseOrigin: "east",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resolver.asked != "east" || res.EstimatedShipping == "" {
		t.Fatalf("expected a rate from east, asked %q", resolver.asked)
	}
	if store.upsertedShipment != nil {
		t.Fatal("a quote must not change the saved shipment")
	}

	if _, err := svc.CalculatePreorderShipping(context.Background(), "", "order-1", CalculatePreorderShippingRequest{Packing: packing}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resolver.asked != "west" || store.upsertedShipment == nil {
		t.Fatalf("expected the saved warehouse to be rated and saved, asked %q", resolver.asked)
	}
}
