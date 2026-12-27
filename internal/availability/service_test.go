package availability

import (
	"context"
	"errors"
	"testing"

	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/platform/shopify"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/warehouse"
)

type memStore struct {
	rows  map[string]*variantRow
	in    reservedInput
	saves int
}

func (m *memStore) ListVariants(_ context.Context, ids []string) ([]variantRow, error) {
	var out []variantRow
	for id, row := range m.rows {
		if ids == nil {
			out = append(out, *row)
			continue
		}
		for _, want := range ids {
			if want == id {
				out = append(out, *row)
			}
		}
	}
	return out, nil
}
func (m *memStore) LoadReservedInput(context.Context, []string) (reservedInput, error) {
	return m.in, nil
}
func (m *memStore) SaveVariant(_ context.Context, id string, u variantUpdate) error {
	m.saves++
	if u.InventoryQuantity != nil {
		m.rows[id].InventoryQuantity = *u.InventoryQuantity
	}
	if u.FulfillmentType != nil {
		m.rows[id].FulfillmentType = *u.FulfillmentType
	}
	return nil
}

type memShopify struct {
	stock map[string]shopify.VariantLocationStock
	err   error
}

func (m memShopify) GetVariantStockAtLocations(context.Context, []string, []string) (map[string]shopify.VariantLocationStock, error) {
	return m.stock, m.err
}
func (m memShopify) GetVariantsInventory(_ context.Context, ids []string) (map[string]int, error) {
	out := make(map[string]int)
	for _, id := range ids {
		out[id] = map[string]int{"v1": 99, "u1": 7}[id]
	}
	return out, nil
}

type memResolver struct {
	warehouse.Resolver
	disconnected bool
}

func (r memResolver) ResolveOrigin(_, _ string) string { return "west" }
func (r memResolver) GetOrigin(_ context.Context, code string) (warehouse.Origin, error) {
	if r.disconnected && code == "west" {
		return warehouse.Origin{}, nil
	}
	return warehouse.Origin{ShopifyLocationID: "loc-" + code}, nil
}

func fixture(mode Mode, west int, reserved int, status string) (*memStore, *memShopify, *Service) {
	store := &memStore{
		rows: map[string]*variantRow{
			"v1": {ShopifyVariantID: "v1", FulfillmentType: status, InventoryTracked: true, InventoryQuantity: 1},
			"u1": {ShopifyVariantID: "u1", FulfillmentType: "ship_ready", InventoryQuantity: 7},
		},
		in: reservedInput{Lines: []preorderLine{{ID: "l", OrderID: "o", ShopifyVariantID: "v1", Quantity: reserved}}},
	}
	shop := &memShopify{stock: map[string]shopify.VariantLocationStock{
		"v1": {Tracked: true, Available: map[string]int{"loc-west": west, "loc-east": 0}},
		"u1": {Tracked: false},
	}}
	return store, shop, NewService(mode, store, shop, shop, memResolver{})
}

func TestRefresh_StatusFollowsFreeStock(t *testing.T) {
	for _, tc := range []struct {
		name           string
		west, reserved int
		from, want     string
		wantFree       int
	}{
		{"container arrives with units left over", 30, 20, "pre_order", "ship_ready", 10},
		{"all units belong to pre-orders", 20, 20, "ship_ready", "pre_order", 0},
		{"one unit is enough", 1, 0, "pre_order", "ship_ready", 1},
		{"inactive is only changed by an admin", 30, 0, "inactive", "inactive", 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, _, svc := fixture(ModeOn, tc.west, tc.reserved, tc.from)
			if err := svc.RefreshAll(context.Background()); err != nil {
				t.Fatal(err)
			}
			if v := store.rows["v1"]; v.FulfillmentType != tc.want || v.InventoryQuantity != tc.wantFree {
				t.Fatalf("got %s %d, want %s %d", v.FulfillmentType, v.InventoryQuantity, tc.want, tc.wantFree)
			}
			if u := store.rows["u1"]; u.FulfillmentType != "ship_ready" || u.InventoryQuantity != 7 {
				t.Fatalf("an untracked variant must not change, got %+v", u)
			}
		})
	}
}

func TestRefresh_ShopifyFailureChangesNothing(t *testing.T) {
	store, shop, svc := fixture(ModeOn, 0, 0, "ship_ready")
	shop.err = errors.New("shopify down")
	if err := svc.Refresh(context.Background(), []string{"v1"}); err == nil || store.saves != 0 {
		t.Fatalf("expected an error and no change, got %v, %d saves", err, store.saves)
	}
}

func TestRefresh_DryRunOnlyRecordsLevels(t *testing.T) {
	store, _, svc := fixture(ModeDryRun, 30, 0, "pre_order")
	if err := svc.RefreshAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := store.rows["v1"]; store.saves != 1 || v.FulfillmentType != "pre_order" || v.InventoryQuantity != 1 {
		t.Fatalf("a dry run must not change what customers see, got %+v (%d saves)", v, store.saves)
	}
}

func TestInactiveServiceUsesShopifyTotals(t *testing.T) {
	ctx := context.Background()
	_, _, off := fixture(ModeOff, 5, 0, "pre_order")
	_, _, disconnected := fixture(ModeOn, 5, 0, "pre_order")
	disconnected.resolver = memResolver{disconnected: true}
	for name, svc := range map[string]*Service{"off": off, "warehouse not connected": disconnected} {
		got, err := svc.GetVariantsInventory(ctx, []string{"v1"})
		if err != nil || got["v1"] != 99 || svc.Active(ctx) {
			t.Fatalf("%s: got %v, %v", name, got, err)
		}
	}
	_, _, on := fixture(ModeOn, 5, 2, "pre_order")
	got, err := on.GetVariantsInventory(ctx, []string{"v1", "u1"})
	if err != nil || got["v1"] != 3 || got["u1"] != 7 {
		t.Fatalf("on: got %v, %v", got, err)
	}
}
