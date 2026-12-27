// Package availability decides what may be sold as ship ready: Shopify's stock in the connected
// warehouses minus the pre-order units that stock still has to cover. The variant status, the
// cart and checkout all use its numbers. See docs/prd/pengingat-ship-ready.md.
package availability

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/platform/shopify"
	"github.com/tumbuhindigi-sys/momiji-home-backend/internal/warehouse"
)

// Mode is the AUTO_SHIP_READY setting.
type Mode string

const (
	ModeOff    Mode = "off"
	ModeDryRun Mode = "dry_run" // calculate and show, but change nothing customers see
	ModeOn     Mode = "on"

	statusShipReady = "ship_ready"
	statusPreOrder  = "pre_order"
	statusInactive  = "inactive"

	// shopifyChunk keeps one stock query well under Shopify's cost limit.
	shopifyChunk   = 50
	refreshTimeout = 20 * time.Second
)

// ErrNotConnected means a warehouse has no Shopify location, so stock per warehouse is unknown.
var ErrNotConnected = errors.New("both warehouses must be connected to a Shopify location")

// InventoryReader reads Shopify's total stock per variant.
type InventoryReader interface {
	GetVariantsInventory(ctx context.Context, variantIDs []string) (map[string]int, error)
}

type Service struct {
	mode     Mode
	store    Store
	totals   InventoryReader
	reader   shopify.LocationStockReader
	resolver warehouse.Resolver

	// refreshing runs one refresh at a time, so an older reading never overwrites a newer one.
	refreshing sync.Mutex
	announced  map[string]string // dry run: the change last logged per variant
}

func NewService(mode Mode, store Store, totals InventoryReader, reader shopify.LocationStockReader, resolver warehouse.Resolver) *Service {
	return &Service{mode: mode, store: store, totals: totals, reader: reader, resolver: resolver, announced: make(map[string]string)}
}

func (s *Service) Mode() Mode { return s.mode }

// Active reports whether statuses follow stock. Until both warehouses are connected the app
// keeps working as if the setting were off.
func (s *Service) Active(ctx context.Context) bool {
	if s == nil || s.mode != ModeOn {
		return false
	}
	_, err := s.locations(ctx)
	return err == nil
}

// locations maps Shopify location ID to warehouse code.
func (s *Service) locations(ctx context.Context) (map[string]string, error) {
	if s.reader == nil || s.resolver == nil {
		return nil, ErrNotConnected
	}
	out := make(map[string]string, 2)
	for _, code := range []string{warehouse.CodeEast, warehouse.CodeWest} {
		origin, err := s.resolver.GetOrigin(ctx, code)
		if err != nil {
			return nil, err
		}
		if origin.ShopifyLocationID == "" {
			return nil, ErrNotConnected
		}
		out[origin.ShopifyLocationID] = code
	}
	return out, nil
}

// levels calculates current stock from Shopify and the open pre-orders. Variants that Shopify
// does not know or does not track are left out.
func (s *Service) levels(ctx context.Context, variantIDs []string) (map[string]Levels, error) {
	codes, err := s.locations(ctx)
	if err != nil {
		return nil, err
	}
	locationIDs := make([]string, 0, len(codes))
	for id := range codes {
		locationIDs = append(locationIDs, id)
	}
	out := make(map[string]Levels, len(variantIDs))
	if len(variantIDs) == 0 {
		return out, nil
	}

	in, err := s.store.LoadReservedInput(ctx, variantIDs)
	if err != nil {
		return nil, fmt.Errorf("load pre-order commitments: %w", err)
	}
	reserved := reservedUnits(in, s.resolver.ResolveOrigin(warehouse.SegmentPreOrder, ""))

	for start := 0; start < len(variantIDs); start += shopifyChunk {
		chunk := variantIDs[start:min(start+shopifyChunk, len(variantIDs))]
		stock, err := s.reader.GetVariantStockAtLocations(ctx, chunk, locationIDs)
		if err != nil {
			return nil, err
		}
		for id, st := range stock {
			if !st.Tracked {
				continue
			}
			byWarehouse := make(map[string]int, len(st.Available))
			for locationID, qty := range st.Available {
				byWarehouse[codes[locationID]] = qty
			}
			out[id] = newLevels(byWarehouse, reserved[id])
		}
	}
	return out, nil
}

// GetVariantsInventory returns what may be sold as ship ready. While statuses do not follow
// stock it is Shopify's own total, as before.
func (s *Service) GetVariantsInventory(ctx context.Context, variantIDs []string) (map[string]int, error) {
	if !s.Active(ctx) {
		return s.totals.GetVariantsInventory(ctx, variantIDs)
	}
	levels, err := s.levels(ctx, variantIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(levels))
	var untracked []string
	for _, id := range variantIDs {
		if l, ok := levels[id]; ok {
			out[id] = l.Free()
		} else {
			untracked = append(untracked, id)
		}
	}
	if len(untracked) > 0 {
		totals, err := s.totals.GetVariantsInventory(ctx, untracked)
		if err != nil {
			return nil, err
		}
		for id, qty := range totals {
			out[id] = qty
		}
	}
	return out, nil
}

// WarehouseStock returns free units per warehouse; ok is false while statuses do not follow stock.
func (s *Service) WarehouseStock(ctx context.Context, variantIDs []string) (stock map[string]warehouse.Stock, ok bool, err error) {
	if !s.Active(ctx) {
		return nil, false, nil
	}
	levels, err := s.levels(ctx, variantIDs)
	if err != nil {
		return nil, true, err
	}
	stock = make(map[string]warehouse.Stock, len(levels))
	for id, l := range levels {
		stock[id] = l.stock()
	}
	return stock, true, nil
}

// Refresh recalculates the given variants and saves the result. On failure nothing changes.
func (s *Service) Refresh(ctx context.Context, variantIDs []string) error {
	if s == nil || s.mode == ModeOff || len(variantIDs) == 0 {
		return nil
	}
	return s.refresh(ctx, variantIDs)
}

// RefreshAll recalculates every variant. It backs up the events that refresh single variants.
func (s *Service) RefreshAll(ctx context.Context) error {
	if s == nil || s.mode == ModeOff {
		return nil
	}
	return s.refresh(ctx, nil)
}

// RefreshVariants is Refresh for callers that cannot act on a failure: the periodic refresh
// catches up. It outlives the caller's request.
func (s *Service) RefreshVariants(ctx context.Context, variantIDs []string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
	defer cancel()
	if err := s.Refresh(ctx, variantIDs); err != nil && !errors.Is(err, ErrNotConnected) {
		slog.WarnContext(ctx, "stock levels not refreshed; the periodic refresh will retry",
			slog.Any("variant_ids", variantIDs), slog.Any("error", err))
	}
}

func (s *Service) refresh(ctx context.Context, variantIDs []string) error {
	s.refreshing.Lock()
	defer s.refreshing.Unlock()

	rows, err := s.store.ListVariants(ctx, variantIDs)
	if err != nil {
		return err
	}
	tracked := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.InventoryTracked {
			tracked = append(tracked, row.ShopifyVariantID)
		}
	}
	levels, err := s.levels(ctx, tracked)
	if err != nil {
		return err
	}

	var failed error
	for _, row := range rows {
		l, ok := levels[row.ShopifyVariantID]
		if !ok || !row.InventoryTracked {
			continue
		}
		free, status := l.Free(), l.status()
		update := variantUpdate{Levels: l}
		changes := row.FulfillmentType != statusInactive && row.FulfillmentType != status
		if s.mode == ModeOn {
			update.InventoryQuantity = &free
			if changes {
				update.FulfillmentType = &status
			}
			if !changes && row.InventoryQuantity == free && l.equalsJSON(row.StockLevels) {
				continue
			}
		} else if !changes && l.equalsJSON(row.StockLevels) {
			continue
		}
		if changes {
			s.logChange(ctx, row, l, status)
		}
		if err := s.store.SaveVariant(ctx, row.ShopifyVariantID, update); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

func (s *Service) logChange(ctx context.Context, row variantRow, l Levels, status string) {
	message := "variant status follows stock"
	if s.mode == ModeDryRun {
		if s.announced[row.ShopifyVariantID] == status {
			return
		}
		s.announced[row.ShopifyVariantID] = status
		message = "dry run: variant status would change"
	}
	east, west := l[warehouse.CodeEast], l[warehouse.CodeWest]
	slog.InfoContext(ctx, message,
		slog.String("variant_id", row.ShopifyVariantID),
		slog.String("from", row.FulfillmentType), slog.String("to", status),
		slog.Int("shopify", east.Shopify+west.Shopify),
		slog.Int("reserved", east.Reserved+west.Reserved),
		slog.Int("free", l.Free()))
}

func (l Levels) status() string {
	if l.Free() >= 1 {
		return statusShipReady
	}
	return statusPreOrder
}

func (l Levels) equalsJSON(raw []byte) bool {
	var other Levels
	if len(raw) == 0 || json.Unmarshal(raw, &other) != nil || len(other) != len(l) {
		return false
	}
	for code, level := range l {
		if other[code] != level {
			return false
		}
	}
	return true
}
