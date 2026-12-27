package availability

import "github.com/tumbuhindigi-sys/momiji-home-backend/internal/warehouse"

// reservedInput is everything needed to count the pre-order units Shopify stock still has to
// cover. Batch IDs are empty for the unbatched group.
type reservedInput struct {
	Lines        []preorderLine
	Shipments    []groupShipment
	Allocations  []lineBatchQuantity
	BalanceLines []balanceLine
	Shipped      []lineBatchQuantity
}

type preorderLine struct {
	ID               string
	OrderID          string
	ShopifyVariantID string
	Quantity         int
	ItemStatus       string
}

type groupShipment struct {
	ID        string
	OrderID   string
	BatchID   string
	Warehouse string
	OrderEdit bool // the balance is billed on the Shopify order
}

type lineBatchQuantity struct {
	OrderLineItemID string
	BatchID         string
	Quantity        int
}

type balanceLine struct {
	ShipmentID      string
	OrderLineItemID string
	Quantity        int
}

// reservedUnits counts paid pre-order units per variant and warehouse that Shopify's stock does
// not reflect yet. A unit stops counting when Shopify deducted it (its balance was billed on
// the order) or, for balances billed by a separate invoice, when it shipped.
func reservedUnits(in reservedInput, defaultWarehouse string) map[string]map[string]int {
	type key struct{ a, b string }
	shipments := make(map[key]groupShipment)
	orderShipment := make(map[string]groupShipment) // the checkout row, which new groups inherit from
	for _, sh := range in.Shipments {
		shipments[key{sh.OrderID, sh.BatchID}] = sh
		if first, ok := orderShipment[sh.OrderID]; !ok || (sh.BatchID == "" && first.BatchID != "") {
			orderShipment[sh.OrderID] = sh
		}
	}
	batches := make(map[string][]lineBatchQuantity)
	for _, a := range in.Allocations {
		batches[a.OrderLineItemID] = append(batches[a.OrderLineItemID], a)
	}
	billed := make(map[key]int)
	for _, b := range in.BalanceLines {
		billed[key{b.ShipmentID, b.OrderLineItemID}] += b.Quantity
	}
	shipped := make(map[key]int)
	shippedTotal := make(map[string]int)
	for _, f := range in.Shipped {
		shipped[key{f.OrderLineItemID, f.BatchID}] += f.Quantity
		shippedTotal[f.OrderLineItemID] += f.Quantity
	}

	out := make(map[string]map[string]int)
	for _, line := range in.Lines {
		groups := batches[line.ID]
		unbatched := line.Quantity
		for _, g := range groups {
			unbatched -= g.Quantity
		}
		if unbatched > 0 {
			groups = append(append([]lineBatchQuantity{}, groups...), lineBatchQuantity{line.ID, "", unbatched})
		}

		left := make([]int, len(groups))
		origins := make([]string, len(groups))
		anyOrderEdit := false
		matchedShipped := 0
		for i, g := range groups {
			sh, ok := shipments[key{line.OrderID, g.BatchID}]
			origins[i] = defaultWarehouse
			if ok {
				origins[i] = warehouse.NormalizeCode(sh.Warehouse)
			} else if first, found := orderShipment[line.OrderID]; found {
				origins[i] = warehouse.NormalizeCode(first.Warehouse)
			}
			settled := shipped[key{line.ID, g.BatchID}]
			matchedShipped += settled
			if ok && sh.OrderEdit {
				anyOrderEdit = true
				settled = billed[key{sh.ID, line.ID}]
			}
			left[i] = max(g.Quantity-settled, 0)
		}

		// Shipments recorded without the right batch still shipped units of this line.
		if !anyOrderEdit {
			extra := shippedTotal[line.ID] - matchedShipped
			for i := range left {
				take := min(left[i], max(extra, 0))
				left[i] -= take
				extra -= take
			}
			// Old orders were marked shipped without recording what shipped.
			if shippedTotal[line.ID] == 0 && (line.ItemStatus == "shipped" || line.ItemStatus == "delivered") {
				continue
			}
		}

		for i, units := range left {
			if units == 0 {
				continue
			}
			if out[line.ShopifyVariantID] == nil {
				out[line.ShopifyVariantID] = make(map[string]int)
			}
			out[line.ShopifyVariantID][origins[i]] += units
		}
	}
	return out
}
