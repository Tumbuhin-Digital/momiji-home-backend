package webhook

import (
	"context"
	"errors"
	"testing"

	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/platform/shopify"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/product"
)

const inventoryTestVariant = "gid://shopify/ProductVariant/1"

type inventoryShopClient struct {
	shopify.Client
	totals map[string]int
	err    error
}

func (c inventoryShopClient) GetVariantsInventory(context.Context, []string) (map[string]int, error) {
	return c.totals, c.err
}

func runInventoryWebhook(t *testing.T, client inventoryShopClient, available int) (*product.ProductVariant, error) {
	t.Helper()
	variant := &product.ProductVariant{
		ShopifyVariantID:       inventoryTestVariant,
		ShopifyInventoryItemID: "gid://shopify/InventoryItem/9",
		FulfillmentType:        "ship_ready",
		InventoryQuantity:      10,
		InventoryTracked:       true,
	}
	store := &product.MockProductStore{Variants: map[string]*product.ProductVariant{inventoryTestVariant: variant}}
	svc := &service{productStore: store, shopClient: client}
	err := svc.HandleInventoryUpdate(context.Background(), ShopifyInventoryLevelWebhook{InventoryItemID: 9, Available: available})
	return variant, err
}

func TestHandleInventoryUpdate_UsesTotalAcrossLocations(t *testing.T) {
	// One location is empty, another still holds 10.
	v, err := runInventoryWebhook(t, inventoryShopClient{totals: map[string]int{inventoryTestVariant: 10}}, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v.InventoryQuantity != 10 || v.FulfillmentType != "ship_ready" {
		t.Fatalf("expected 10 ship_ready, got %d %s", v.InventoryQuantity, v.FulfillmentType)
	}
}

func TestHandleInventoryUpdate_TotalOutOfStockBecomesPreOrder(t *testing.T) {
	// One location reports stock, but others are oversold and the total is zero.
	v, err := runInventoryWebhook(t, inventoryShopClient{totals: map[string]int{inventoryTestVariant: 0}}, 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v.InventoryQuantity != 0 || v.FulfillmentType != "pre_order" {
		t.Fatalf("expected 0 pre_order, got %d %s", v.InventoryQuantity, v.FulfillmentType)
	}
}

func TestHandleInventoryUpdate_ShopifyFailureKeepsStock(t *testing.T) {
	v, err := runInventoryWebhook(t, inventoryShopClient{err: errors.New("shopify down")}, 0)
	if err == nil {
		t.Fatal("expected an error so Shopify retries the webhook")
	}
	if v.InventoryQuantity != 10 || v.FulfillmentType != "ship_ready" {
		t.Fatalf("stock must not change, got %d %s", v.InventoryQuantity, v.FulfillmentType)
	}
}

func TestHandleInventoryUpdate_VariantMissingInShopifyKeepsStock(t *testing.T) {
	v, err := runInventoryWebhook(t, inventoryShopClient{totals: map[string]int{}}, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v.InventoryQuantity != 10 {
		t.Fatalf("stock must not change, got %d", v.InventoryQuantity)
	}
}
