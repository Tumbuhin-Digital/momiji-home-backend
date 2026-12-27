package checkout

import (
	"context"

	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/cart"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/shared/apierror"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/warehouse"
)

// FreeStock is what may be sold as ship ready once pre-orders are taken into account.
type FreeStock interface {
	InventoryReader
	// Active is false while variant statuses are set by hand.
	Active(ctx context.Context) bool
	// WarehouseStock splits the free units per warehouse; ok is false while not active.
	WarehouseStock(ctx context.Context, variantIDs []string) (stock map[string]warehouse.Stock, ok bool, err error)
}

// freeStockCart moves cart lines both ways between ship ready and pre-order.
type freeStockCart interface {
	ReconcileWithFreeStock(ctx context.Context, userID, sessionID *string, freeStock map[string]int) (*cart.ReconcileShipReadyResult, error)
}

func (s *service) SetFreeStock(stock FreeStock) {
	s.freeStock = stock
}

func (s *service) statusFollowsStock(ctx context.Context) bool {
	return s.freeStock != nil && s.freeStock.Active(ctx)
}

// RefreshCart brings a cart in line with current stock when checkout opens, so the customer
// sees the right amounts before filling in the form. It returns what changed, or nil.
func (s *service) RefreshCart(ctx context.Context, userID, sessionID *string) (*cart.ShipReadyInventoryDepletionEvent, error) {
	if !s.statusFollowsStock(ctx) {
		return nil, nil
	}
	res, err := s.cartService.GetCartResponse(ctx, userID, sessionID)
	if err != nil {
		return nil, apierror.ErrInternal
	}
	return s.reconcileShipReadyInventory(ctx, userID, sessionID, append(append([]cart.CartItem{}, res.ShipReady...), res.PreOrder...))
}
