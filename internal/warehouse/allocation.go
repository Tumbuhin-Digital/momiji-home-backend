package warehouse

// Allocation is a number of units of one variant that ship from one warehouse.
type Allocation struct {
	VariantID string `json:"variant_id"`
	Warehouse string `json:"warehouse"`
	Quantity  int    `json:"quantity"`
}

// AllocationsAttribute carries the allocations from checkout to the paid order.
const AllocationsAttribute = "ship_ready_origins"

// Demand is what a cart needs of one variant.
type Demand struct {
	VariantID string
	Quantity  int
}

// Stock is a variant's free units per warehouse. A warehouse is missing from Available when
// Shopify does not keep the variant there, so nothing can ship from it.
type Stock struct {
	Tracked   bool
	Available map[string]int
}

// Allocate decides where ship-ready units ship from. One shipment comes first: if a single
// warehouse holds everything it ships everything, and preferred wins a tie. Otherwise each
// variant ships whole from one warehouse where possible, and is divided only when neither
// warehouse has enough. Variants without known stock can ship from anywhere.
func Allocate(demands []Demand, stock map[string]Stock, preferred string) []Allocation {
	other := CodeEast
	if preferred == CodeEast {
		other = CodeWest
	}

	limited := func(d Demand) (Stock, bool) {
		st, known := stock[d.VariantID]
		return st, known && st.Tracked
	}
	for _, code := range []string{preferred, other} {
		complete := true
		for _, d := range demands {
			if st, ok := limited(d); ok && st.Available[code] < d.Quantity {
				complete = false
				break
			}
		}
		if complete {
			out := make([]Allocation, 0, len(demands))
			for _, d := range demands {
				out = append(out, Allocation{VariantID: d.VariantID, Warehouse: code, Quantity: d.Quantity})
			}
			return out
		}
	}

	var out []Allocation
	add := func(variantID, code string, qty int) {
		if qty > 0 {
			out = append(out, Allocation{VariantID: variantID, Warehouse: code, Quantity: qty})
		}
	}
	for _, d := range demands {
		st, ok := limited(d)
		switch {
		case !ok || st.Available[preferred] >= d.Quantity:
			add(d.VariantID, preferred, d.Quantity)
		case st.Available[other] >= d.Quantity:
			add(d.VariantID, other, d.Quantity)
		default:
			fromPreferred := max(st.Available[preferred], 0)
			fromOther := min(max(st.Available[other], 0), d.Quantity-fromPreferred)
			// Units neither warehouse has go to one that at least keeps the variant.
			if missing := d.Quantity - fromPreferred - fromOther; missing > 0 {
				_, preferredKeeps := st.Available[preferred]
				_, otherKeeps := st.Available[other]
				if !preferredKeeps && otherKeeps {
					fromOther += missing
				} else {
					fromPreferred += missing
				}
			}
			add(d.VariantID, preferred, fromPreferred)
			add(d.VariantID, other, fromOther)
		}
	}
	return out
}
