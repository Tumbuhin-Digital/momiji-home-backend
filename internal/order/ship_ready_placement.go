package order

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/platform/shopify"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/warehouse"
)

// shipReadyPlacementWindow limits retries to recent orders: an older one has most likely been
// handled in Shopify by hand.
const shipReadyPlacementWindow = 24 * time.Hour

// ShipReadyPlacementStore tracks which orders already ship from their chosen warehouses. It is
// kept apart from Store so the many Store test doubles do not have to grow.
type ShipReadyPlacementStore interface {
	MarkShipReadyPlaced(ctx context.Context, orderID string) error
	ListOrdersAwaitingShipReadyPlacement(ctx context.Context, since time.Time) ([]string, error)
}

func (s *PostgresStore) MarkShipReadyPlaced(ctx context.Context, orderID string) error {
	return s.db.WithContext(ctx).Model(&Order{}).Where("id = ?", orderID).
		Update("ship_ready_placed_at", time.Now()).Error
}

func (s *PostgresStore) ListOrdersAwaitingShipReadyPlacement(ctx context.Context, since time.Time) ([]string, error) {
	var ids []string
	err := s.db.WithContext(ctx).Model(&Order{}).
		Where("ship_ready_placed_at IS NULL AND jsonb_typeof(ship_ready_origins) = 'array' AND created_at > ?", since).
		Order("created_at").Limit(50).Pluck("id", &ids).Error
	return ids, err
}

// PlaceShipReadyItems makes Shopify ship an order's ship-ready units from the warehouses
// chosen at checkout; Shopify otherwise picks a location by its own rules. It runs once per
// order, so a location an admin changes in Shopify afterwards is left alone.
func (s *service) PlaceShipReadyItems(ctx context.Context, orderID string) error {
	store, ok := s.store.(ShipReadyPlacementStore)
	if !ok || s.orderEditor == nil || s.warehouseResolver == nil {
		return nil
	}
	o, err := s.store.GetOrder(ctx, orderID, "")
	if err != nil {
		return err
	}
	if o == nil || o.ShopifyOrderID == nil || len(o.ShipReadyOrigins) == 0 || o.ShipReadyPlacedAt != nil {
		return nil
	}

	locations := make(map[string]string, 2)
	for _, a := range o.ShipReadyOrigins {
		if _, done := locations[a.Warehouse]; done {
			continue
		}
		origin, err := s.warehouseResolver.GetOrigin(ctx, a.Warehouse)
		if err != nil {
			return err
		}
		if origin.ShopifyLocationID == "" {
			return fmt.Errorf("warehouse %s is not connected to a Shopify location", a.Warehouse)
		}
		locations[a.Warehouse] = origin.ShopifyLocationID
	}

	fos, err := s.shopClient.FetchFulfillmentOrders(ctx, *o.ShopifyOrderID)
	if err != nil {
		return err
	}
	if len(fos) == 0 {
		return errors.New("shopify has not created the fulfillment orders yet")
	}
	var failed error
	for _, m := range planShipReadyMoves(o, locations, fos) {
		if err := s.orderEditor.MoveFulfillmentOrderLines(ctx, m.fulfillmentOrderID, m.locationID, m.lines); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	if failed != nil {
		return failed
	}
	return store.MarkShipReadyPlaced(ctx, orderID)
}

// PlacePendingShipReadyItems retries recent orders whose placement failed.
func (s *service) PlacePendingShipReadyItems(ctx context.Context) error {
	store, ok := s.store.(ShipReadyPlacementStore)
	if !ok {
		return nil
	}
	ids, err := store.ListOrdersAwaitingShipReadyPlacement(ctx, time.Now().Add(-shipReadyPlacementWindow))
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.PlaceShipReadyItems(ctx, id); err != nil {
			slog.WarnContext(ctx, "ship-ready items still not placed at their warehouse",
				slog.String("order_id", id), slog.Any("error", err))
		}
	}
	return nil
}

type shipReadyMove struct {
	fulfillmentOrderID string
	locationID         string
	lines              []shopify.FulfillmentOrderLineQuantity
}

// planShipReadyMoves lists the units that sit at another location than the chosen one. Units
// already in place, or already shipped from there, are left as they are.
func planShipReadyMoves(o *Order, locations map[string]string, fos []shopify.FulfillmentOrderData) []shipReadyMove {
	// Matched by order line, not by variant: the same variant can also be a pre-order.
	variantByLine := make(map[string]string)
	for _, it := range o.Items {
		if it.Type == "ship_ready" && it.ShopifyLineItemID != nil {
			variantByLine[shopify.GIDNumericID(*it.ShopifyLineItemID)] = it.ShopifyVariantID
		}
	}
	type target struct {
		locationID string
		missing    int
	}
	targets := make(map[string][]*target)
	for _, a := range o.ShipReadyOrigins {
		targets[a.VariantID] = append(targets[a.VariantID], &target{locations[a.Warehouse], a.Quantity})
	}

	type surplus struct {
		fulfillmentOrderID string
		lineID             string
		variantID          string
		quantity           int
	}
	var toMove []surplus
	for _, fo := range fos {
		if fo.Status == "CANCELLED" {
			continue
		}
		for _, li := range fo.LineItems {
			variantID, ok := variantByLine[shopify.GIDNumericID(li.LineItemID)]
			if !ok {
				continue
			}
			open := fo.Status == "OPEN"
			units := li.TotalQuantity
			if open {
				units = li.RemainingQuantity
			}
			for _, t := range targets[variantID] {
				if sameShopifyID(fo.AssignedLocationID, t.locationID) {
					keep := min(units, t.missing)
					t.missing -= keep
					units -= keep
				}
			}
			if open && units > 0 {
				toMove = append(toMove, surplus{fo.ID, li.ID, variantID, units})
			}
		}
	}

	var moves []shipReadyMove
	for _, u := range toMove {
		for _, t := range targets[u.variantID] {
			qty := min(u.quantity, t.missing)
			if qty <= 0 {
				continue
			}
			t.missing -= qty
			u.quantity -= qty
			line := shopify.FulfillmentOrderLineQuantity{ID: u.lineID, Quantity: qty}
			merged := false
			for i := range moves {
				if moves[i].fulfillmentOrderID == u.fulfillmentOrderID && moves[i].locationID == t.locationID {
					moves[i].lines = append(moves[i].lines, line)
					merged = true
					break
				}
			}
			if !merged {
				moves = append(moves, shipReadyMove{u.fulfillmentOrderID, t.locationID, []shopify.FulfillmentOrderLineQuantity{line}})
			}
		}
	}
	return moves
}

func shipReadyOriginsDTO(o *Order) *ShipReadyOriginsDTO {
	if len(o.ShipReadyOrigins) == 0 {
		return nil
	}
	titles := make(map[string]string)
	for _, it := range o.Items {
		if it.Type == "ship_ready" && it.Title != nil {
			titles[it.ShopifyVariantID] = *it.Title
		}
	}
	dto := &ShipReadyOriginsDTO{Placed: o.ShipReadyPlacedAt != nil}
	for _, a := range o.ShipReadyOrigins {
		dto.Items = append(dto.Items, ShipReadyOriginDTO{
			Title: titles[a.VariantID], Warehouse: warehouse.NormalizeCode(a.Warehouse), Quantity: a.Quantity,
		})
	}
	return dto
}
