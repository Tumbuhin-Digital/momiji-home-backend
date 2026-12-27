package availability

import "github.com/tumbuhindigi-sys/momiji-home-backend/internal/warehouse"

// WarehouseLevel is one warehouse's part of a variant's stock.
type WarehouseLevel struct {
	Shopify  int `json:"shopify"`
	Reserved int `json:"reserved"`
	Free     int `json:"free"`
	// Stocked is false when Shopify does not keep the variant at this location.
	Stocked bool `json:"stocked"`
}

// Levels is a variant's stock per warehouse code.
type Levels map[string]WarehouseLevel

// newLevels subtracts pre-orders from the warehouse they ship from first. Units that warehouse
// cannot cover are held back from the other one, so they are not sold to someone else.
func newLevels(stock map[string]int, reserved map[string]int) Levels {
	out := make(Levels, 2)
	east := stock[warehouse.CodeEast] - reserved[warehouse.CodeEast]
	west := stock[warehouse.CodeWest] - reserved[warehouse.CodeWest]
	if east < 0 {
		west += east
		east = 0
	}
	if west < 0 {
		east = max(east+west, 0)
		west = 0
	}
	for code, free := range map[string]int{warehouse.CodeEast: east, warehouse.CodeWest: west} {
		units, stocked := stock[code]
		out[code] = WarehouseLevel{Shopify: units, Reserved: reserved[code], Free: free, Stocked: stocked}
	}
	return out
}

// Free is what may be sold as ship ready, never negative.
func (l Levels) Free() int {
	total := 0
	for _, w := range l {
		total += w.Free
	}
	return total
}

func (l Levels) stock() warehouse.Stock {
	available := make(map[string]int, len(l))
	for code, w := range l {
		if w.Stocked {
			available[code] = w.Free
		}
	}
	return warehouse.Stock{Tracked: true, Available: available}
}
