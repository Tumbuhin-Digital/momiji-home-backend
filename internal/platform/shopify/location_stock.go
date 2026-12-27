package shopify

import (
	"context"
	"fmt"
	"strings"
)

// VariantLocationStock is a variant's available units per location. A location is missing
// when Shopify does not keep the variant there.
type VariantLocationStock struct {
	Tracked   bool
	Available map[string]int
}

// LocationStockReader reads stock per location.
type LocationStockReader interface {
	GetVariantStockAtLocations(ctx context.Context, variantIDs, locationIDs []string) (map[string]VariantLocationStock, error)
}

func (c *clientImpl) GetVariantStockAtLocations(ctx context.Context, variantIDs, locationIDs []string) (map[string]VariantLocationStock, error) {
	out := make(map[string]VariantLocationStock, len(variantIDs))
	if len(variantIDs) == 0 || len(locationIDs) == 0 {
		return out, nil
	}

	vars := map[string]interface{}{"ids": variantIDs}
	var params, levels strings.Builder
	for i, id := range locationIDs {
		fmt.Fprintf(&params, ", $l%d: ID!", i)
		fmt.Fprintf(&levels, " l%d: inventoryLevel(locationId: $l%d) { quantities(names: [\"available\"]) { quantity } }", i, i)
		vars[fmt.Sprintf("l%d", i)] = id
	}
	query := fmt.Sprintf(`query VariantStockAtLocations($ids: [ID!]!%s) {
		  nodes(ids: $ids) { ... on ProductVariant { id inventoryItem { tracked } } }
		  stock: nodes(ids: $ids) { ... on ProductVariant { id inventoryItem {%s } } }
		}`, params.String(), levels.String())

	type level struct {
		Quantities []struct {
			Quantity int `json:"quantity"`
		} `json:"quantities"`
	}
	var data struct {
		Nodes []*struct {
			ID            string `json:"id"`
			InventoryItem struct {
				Tracked bool `json:"tracked"`
			} `json:"inventoryItem"`
		} `json:"nodes"`
		Stock []*struct {
			ID            string            `json:"id"`
			InventoryItem map[string]*level `json:"inventoryItem"`
		} `json:"stock"`
	}
	if err := c.runAdminGraphQL(ctx, "stock at locations", query, vars, &data); err != nil {
		return nil, err
	}
	for _, n := range data.Nodes {
		if n != nil && n.ID != "" {
			out[n.ID] = VariantLocationStock{Tracked: n.InventoryItem.Tracked, Available: make(map[string]int)}
		}
	}
	for _, n := range data.Stock {
		if n == nil || n.ID == "" {
			continue
		}
		for i, id := range locationIDs {
			if lv := n.InventoryItem[fmt.Sprintf("l%d", i)]; lv != nil && len(lv.Quantities) > 0 {
				out[n.ID].Available[id] = lv.Quantities[0].Quantity
			}
		}
	}
	return out, nil
}
