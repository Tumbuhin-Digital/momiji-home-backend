package order

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/shared/apierror"
)

// PreOrderCancelled reports whether every pre-order item of the order is cancelled.
func PreOrderCancelled(o *Order) bool {
	if o == nil {
		return false
	}
	found := false
	for _, it := range o.Items {
		if it.Type != "pre_order" {
			continue
		}
		if it.ItemStatus != "cancelled" {
			return false
		}
		found = true
	}
	return found
}

// requireBalanceCancelledInShopify stops a pre-order from being cancelled only in the app once
// its balance was billed on the Shopify order. From then on Shopify holds the stock and keeps
// the payment link open, and only cancelling the order there returns the first and closes the
// second. Refunding is left to the admin, who decides the amount in Shopify.
func (s *service) requireBalanceCancelledInShopify(ctx context.Context, o *Order) error {
	shipments, err := s.store.GetPreorderShipments(ctx, o.ID)
	if err != nil {
		return apierror.ErrInternal
	}
	billed := false
	for i := range shipments {
		billed = billed || shipments[i].IsOrderEditBalance()
	}
	if !billed || o.ShopifyOrderID == nil || s.orderEditor == nil {
		return nil
	}
	state, err := s.orderEditor.GetOrderBalanceState(ctx, *o.ShopifyOrderID)
	if err != nil {
		slog.ErrorContext(ctx, "cancel pre-order: loading the Shopify order failed", "order_id", o.ID, "error", err)
		return errBalanceEdit("shopify_unavailable", "Shopify could not be checked, so nothing was cancelled. Try again.")
	}
	if state.Cancelled {
		return nil
	}
	return errBalanceEdit("cancel_in_shopify_first",
		fmt.Sprintf("The second payment for %s was already requested. Cancel the order in Shopify first, with Restock items on, so the stock is returned and the payment link stops working. Then cancel it here.", o.OrderNumber))
}
