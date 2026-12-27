package checkout

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/cart"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/platform/shopify"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/warehouse"
)

// shipReadyPlan is where a cart's ship-ready units ship from.
type shipReadyPlan struct {
	allocations []warehouse.Allocation
	// fromStock is false when stock per warehouse is unknown and everything is assumed to
	// ship from the ship-ready default; such a plan must not direct fulfillment.
	fromStock bool
}

// SetLocationStockReader enables choosing the ship-ready warehouse from stock per location.
func (s *service) SetLocationStockReader(reader shopify.LocationStockReader) {
	s.locationStock = reader
}

// shipReadyOrigin is the ship-ready warehouse set in Settings.
func (s *service) shipReadyOrigin() string {
	if s.warehouseResolver == nil {
		return warehouse.CodeEast
	}
	return s.warehouseResolver.ResolveOrigin(warehouse.SegmentShipReady, "")
}

func (s *service) planShipReady(ctx context.Context, userID, sessionID *string, items []cart.CartItem) shipReadyPlan {
	var demands []warehouse.Demand
	index := make(map[string]int, len(items))
	for _, item := range items {
		if i, ok := index[item.VariantID]; ok {
			demands[i].Quantity += item.Quantity
			continue
		}
		index[item.VariantID] = len(demands)
		demands = append(demands, warehouse.Demand{VariantID: item.VariantID, Quantity: item.Quantity})
	}

	preferred := s.shipReadyOrigin()
	stock, ok := s.stockPerWarehouse(ctx, userID, sessionID, demands)
	return shipReadyPlan{allocations: warehouse.Allocate(demands, stock, preferred), fromStock: ok}
}

// stockPerWarehouse reads free units per warehouse: Shopify's available stock minus what
// other open checkouts hold. ok is false when a warehouse is not connected to a Shopify
// location or Shopify cannot be read.
func (s *service) stockPerWarehouse(ctx context.Context, userID, sessionID *string, demands []warehouse.Demand) (map[string]warehouse.Stock, bool) {
	if len(demands) == 0 {
		return nil, false
	}
	variantIDs := make([]string, 0, len(demands))
	for _, d := range demands {
		variantIDs = append(variantIDs, d.VariantID)
	}
	out, ok := s.unlockedStockPerWarehouse(ctx, variantIDs)
	if !ok {
		return nil, false
	}

	locks, err := s.store.GetOtherLocksByWarehouse(ctx, variantIDs, userID, sessionID)
	if err != nil {
		slog.WarnContext(ctx, "stock locks per warehouse unavailable; using the ship-ready default", slog.Any("error", err))
		return nil, false
	}
	for variantID, stock := range out {
		for code := range stock.Available {
			stock.Available[code] -= locks[variantID][code]
		}
	}
	return out, true
}

// unlockedStockPerWarehouse is the stock per warehouse before other open checkouts are counted.
func (s *service) unlockedStockPerWarehouse(ctx context.Context, variantIDs []string) (map[string]warehouse.Stock, bool) {
	if s.freeStock != nil {
		stock, ok, err := s.freeStock.WarehouseStock(ctx, variantIDs)
		if err != nil {
			slog.WarnContext(ctx, "free stock per warehouse unavailable; using the ship-ready default", slog.Any("error", err))
			return nil, false
		}
		if ok {
			return stock, true
		}
	}

	if s.locationStock == nil || s.warehouseResolver == nil {
		return nil, false
	}
	codeByLocation := make(map[string]string, 2)
	locationIDs := make([]string, 0, 2)
	for _, code := range []string{warehouse.CodeEast, warehouse.CodeWest} {
		origin, err := s.warehouseResolver.GetOrigin(ctx, code)
		if err != nil || origin.ShopifyLocationID == "" {
			return nil, false
		}
		codeByLocation[origin.ShopifyLocationID] = code
		locationIDs = append(locationIDs, origin.ShopifyLocationID)
	}

	levels, err := s.locationStock.GetVariantStockAtLocations(ctx, variantIDs, locationIDs)
	if err != nil {
		slog.WarnContext(ctx, "stock per warehouse unavailable; using the ship-ready default", slog.Any("error", err))
		return nil, false
	}
	out := make(map[string]warehouse.Stock, len(levels))
	for variantID, level := range levels {
		available := make(map[string]int, len(level.Available))
		for locationID, qty := range level.Available {
			available[codeByLocation[locationID]] = qty
		}
		out[variantID] = warehouse.Stock{Tracked: level.Tracked, Available: available}
	}
	return out, true
}

// lockRequests holds the planned units, per warehouse when the plan is based on stock.
func (p shipReadyPlan) lockRequests() []LockRequest {
	out := make([]LockRequest, 0, len(p.allocations))
	for _, a := range p.allocations {
		req := LockRequest{ShopifyVariantID: a.VariantID, Quantity: a.Quantity}
		if p.fromStock {
			req.WarehouseOrigin = a.Warehouse
		}
		out = append(out, req)
	}
	return out
}

// applyToDraft records the plan on the draft so the paid order ships from these warehouses.
func (p shipReadyPlan) applyToDraft(ctx context.Context, attrs []shopify.AttributeInput) []shopify.AttributeInput {
	if !p.fromStock || len(p.allocations) == 0 {
		return removeDraftAttr(attrs, warehouse.AllocationsAttribute)
	}
	value, err := json.Marshal(p.allocations)
	if err != nil {
		slog.WarnContext(ctx, "failed to encode ship-ready origins", slog.Any("error", err))
		return removeDraftAttr(attrs, warehouse.AllocationsAttribute)
	}
	return upsertDraftAttr(attrs, warehouse.AllocationsAttribute, string(value))
}

// rateShipReady prices one shipment per warehouse and returns them as a single rate.
func (s *service) rateShipReady(ctx context.Context, items []cart.CartItem, plan shipReadyPlan, rateReq ShippingRatesRequest) ([]ShippingRateDTO, error) {
	byVariant := make(map[string]cart.CartItem, len(items))
	for _, item := range items {
		byVariant[item.VariantID] = item
	}
	var origins []string
	groups := make(map[string][]cart.CartItem)
	for _, a := range plan.allocations {
		item := byVariant[a.VariantID]
		item.Quantity = a.Quantity
		if _, seen := groups[a.Warehouse]; !seen {
			origins = append(origins, a.Warehouse)
		}
		groups[a.Warehouse] = append(groups[a.Warehouse], item)
	}

	var total *ShippingRateDTO
	for _, code := range origins {
		rates, err := s.calculateRatesForItems(ctx, groups[code], rateReq, code)
		if err != nil {
			return nil, err
		}
		if len(rates) == 0 {
			continue // only freight items ship from here
		}
		if total == nil {
			first := rates[0]
			total = &first
			continue
		}
		total.BaseCost = addMoney(total.BaseCost, rates[0].BaseCost)
		total.BufferAmount = addMoney(total.BufferAmount, rates[0].BufferAmount)
		total.Cost = addMoney(total.Cost, rates[0].Cost)
		if d := rates[0].DeliveryDays; d != nil && (total.DeliveryDays == nil || *d > *total.DeliveryDays) {
			total.DeliveryDays = d
		}
	}
	if total == nil {
		return []ShippingRateDTO{}, nil
	}
	total.Shipments = len(origins)
	total.Origins = origins
	return []ShippingRateDTO{*total}, nil
}

func addMoney(a, b string) string {
	x, _ := strconv.ParseFloat(a, 64)
	y, _ := strconv.ParseFloat(b, 64)
	return fmt.Sprintf("%.2f", x+y)
}
