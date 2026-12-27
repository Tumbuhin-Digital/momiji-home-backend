package availability

import (
	"reflect"
	"testing"
)

// The examples of docs/prd/pengingat-ship-ready.md, sections 4.1 and 4.4.
func TestNewLevels(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		west, east, preWest, preEast int
		freeWest, freeEast           int
	}{
		{"30 in stock, 20 ordered", 30, 0, 20, 0, 10, 0},
		{"exactly enough", 20, 0, 20, 0, 0, 0},
		{"not enough", 5, 0, 20, 0, 0, 0},
		{"nothing ordered", 27, 0, 0, 0, 27, 0},
		{"west covers its own", 20, 10, 20, 0, 0, 10},
		{"shortage holds back east", 5, 10, 20, 0, 0, 0},
		{"partial shortage holds back part of east", 5, 10, 8, 0, 0, 7},
		{"east shortage holds back west", 10, 2, 0, 5, 7, 0},
		{"oversold in Shopify", -4, 10, 0, 0, 0, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := newLevels(map[string]int{"west": tc.west, "east": tc.east}, map[string]int{"west": tc.preWest, "east": tc.preEast})
			if got["west"].Free != tc.freeWest || got["east"].Free != tc.freeEast || got.Free() != tc.freeWest+tc.freeEast {
				t.Fatalf("got west %d east %d, want %d %d", got["west"].Free, got["east"].Free, tc.freeWest, tc.freeEast)
			}
		})
	}
	if _, ok := newLevels(map[string]int{"west": 1}, nil).stock().Available["east"]; ok {
		t.Fatal("a location that does not keep the variant cannot ship it")
	}
}

func TestReservedUnits(t *testing.T) {
	line := func(qty int, status string) preorderLine {
		return preorderLine{ID: "l1", OrderID: "o1", ShopifyVariantID: "v1", Quantity: qty, ItemStatus: status}
	}
	checkout := groupShipment{ID: "s0", OrderID: "o1", Warehouse: "west"}
	west := func(n int) map[string]map[string]int { return map[string]map[string]int{"v1": {"west": n}} }
	none := map[string]map[string]int{}

	for name, tc := range map[string]struct {
		in   reservedInput
		want map[string]map[string]int
	}{
		"deposit paid, nothing billed": {
			reservedInput{Lines: []preorderLine{line(5, "pending_deposit")}, Shipments: []groupShipment{checkout}}, west(5)},
		"billed on the order: Shopify already deducted it": {
			reservedInput{Lines: []preorderLine{line(5, "waiting_payment")},
				Shipments:    []groupShipment{{ID: "s0", OrderID: "o1", Warehouse: "west", OrderEdit: true}},
				BalanceLines: []balanceLine{{"s0", "l1", 5}}}, none},
		"shipping billed units changes nothing": {
			reservedInput{Lines: []preorderLine{line(5, "shipped")},
				Shipments:    []groupShipment{checkout, {ID: "sA", OrderID: "o1", BatchID: "A", Warehouse: "west", OrderEdit: true}},
				Allocations:  []lineBatchQuantity{{"l1", "A", 3}, {"l1", "B", 2}},
				BalanceLines: []balanceLine{{"sA", "l1", 3}},
				Shipped:      []lineBatchQuantity{{"l1", "A", 1}}}, west(2)},
		"separate invoice: counts until it ships": {
			reservedInput{Lines: []preorderLine{line(5, "shipped")}, Shipments: []groupShipment{checkout},
				Shipped: []lineBatchQuantity{{"l1", "", 2}}}, west(3)},
		"shipment recorded without its batch": {
			reservedInput{Lines: []preorderLine{line(5, "shipped")}, Shipments: []groupShipment{checkout},
				Allocations: []lineBatchQuantity{{"l1", "A", 5}}, Shipped: []lineBatchQuantity{{"l1", "", 5}}}, none},
		"old order marked shipped without records": {
			reservedInput{Lines: []preorderLine{line(5, "delivered")}, Shipments: []groupShipment{checkout}}, none},
		"each group counts at its own warehouse": {
			reservedInput{Lines: []preorderLine{line(5, "paid")},
				Shipments:   []groupShipment{checkout, {ID: "sB", OrderID: "o1", BatchID: "B", Warehouse: "east"}},
				Allocations: []lineBatchQuantity{{"l1", "A", 3}, {"l1", "B", 2}}},
			map[string]map[string]int{"v1": {"west": 3, "east": 2}}},
		"no shipment row yet: the default warehouse": {
			reservedInput{Lines: []preorderLine{line(1, "paid")}}, west(1)},
	} {
		t.Run(name, func(t *testing.T) {
			if got := reservedUnits(tc.in, "west"); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
