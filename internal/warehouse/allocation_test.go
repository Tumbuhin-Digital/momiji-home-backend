package warehouse

import (
	"reflect"
	"testing"
)

func TestAllocate(t *testing.T) {
	stock := func(east, west int) Stock {
		return Stock{Tracked: true, Available: map[string]int{CodeEast: east, CodeWest: west}}
	}
	for _, tc := range []struct {
		name      string
		demands   []Demand
		stock     map[string]Stock
		preferred string
		want      []Allocation
	}{
		{"both have it: preferred", []Demand{{"a", 2}}, map[string]Stock{"a": stock(5, 5)}, CodeWest,
			[]Allocation{{"a", CodeWest, 2}}},
		{"only the other has it", []Demand{{"a", 2}}, map[string]Stock{"a": stock(5, 1)}, CodeWest,
			[]Allocation{{"a", CodeEast, 2}}},
		{"one shipment beats the preferred warehouse", []Demand{{"a", 1}, {"b", 1}}, map[string]Stock{"a": stock(5, 5), "b": stock(5, 0)}, CodeWest,
			[]Allocation{{"a", CodeEast, 1}, {"b", CodeEast, 1}}},
		{"no complete warehouse: whole variants", []Demand{{"a", 1}, {"b", 1}, {"c", 1}}, map[string]Stock{"a": stock(0, 5), "b": stock(5, 0), "c": stock(5, 5)}, CodeEast,
			[]Allocation{{"a", CodeWest, 1}, {"b", CodeEast, 1}, {"c", CodeEast, 1}}},
		{"divide a variant as the last resort", []Demand{{"a", 5}}, map[string]Stock{"a": stock(2, 3)}, CodeWest,
			[]Allocation{{"a", CodeWest, 3}, {"a", CodeEast, 2}}},
		{"negative stock counts as none", []Demand{{"a", 2}}, map[string]Stock{"a": stock(-4, 1)}, CodeEast,
			[]Allocation{{"a", CodeEast, 1}, {"a", CodeWest, 1}}},
		{"missing units go where the variant is kept", []Demand{{"a", 3}}, map[string]Stock{"a": {Tracked: true, Available: map[string]int{CodeEast: 1}}}, CodeWest,
			[]Allocation{{"a", CodeEast, 3}}},
		{"untracked follows the rest", []Demand{{"a", 1}, {"u", 9}}, map[string]Stock{"a": stock(1, 0), "u": {}}, CodeWest,
			[]Allocation{{"a", CodeEast, 1}, {"u", CodeEast, 9}}},
		{"unknown stock: preferred", []Demand{{"x", 1}}, nil, CodeWest,
			[]Allocation{{"x", CodeWest, 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Allocate(tc.demands, tc.stock, tc.preferred); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
