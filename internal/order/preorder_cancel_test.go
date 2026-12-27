package order

import (
	"context"
	"errors"
	"testing"

	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/shared/apierror"
)

type cancelStore struct {
	*balanceEditStore
	cancelled int
}

func (s *cancelStore) UpdateItemStatusByType(_ context.Context, _, _, status string) error {
	s.cancelled++
	for i := range s.order.Items {
		s.order.Items[i].ItemStatus = status
	}
	return nil
}

func errorCode(err error) string {
	var appErr *apierror.AppError
	if errors.As(err, &appErr) {
		return appErr.Code
	}
	return ""
}

func TestCancelOrder_BilledPreOrderMustBeCancelledInShopifyFirst(t *testing.T) {
	base, editor, svc := balanceEditFixture()
	store := &cancelStore{balanceEditStore: base}
	svc.store = store
	method := BalanceMethodOrderEdit
	store.shipment.BalanceMethod = &method
	cancel := func() error { return svc.CancelOrder(context.Background(), "", "order-1", "pre_order", "test") }

	if err := cancel(); errorCode(err) != "cancel_in_shopify_first" || store.cancelled != 0 {
		t.Fatalf("expected cancel_in_shopify_first and no change, got %v (%d updates)", err, store.cancelled)
	}

	editor.before.Cancelled = true
	if err := cancel(); err != nil || store.cancelled != 1 {
		t.Fatalf("expected the order cancelled, got %v (%d updates)", err, store.cancelled)
	}
	if _, err := svc.RequestSecondPayment(context.Background(), "", "order-1", RequestSecondPaymentRequest{}); errorCode(err) != "order_cancelled" {
		t.Fatalf("a cancelled pre-order must not be billed, got %v", err)
	}
}

func TestCancelOrder_UnbilledPreOrderNeedsNoShopifyStep(t *testing.T) {
	base, _, svc := balanceEditFixture()
	store := &cancelStore{balanceEditStore: base}
	svc.store = store
	if err := svc.CancelOrder(context.Background(), "", "order-1", "pre_order", "test"); err != nil || store.cancelled != 1 {
		t.Fatalf("expected the order cancelled, got %v (%d updates)", err, store.cancelled)
	}
}
