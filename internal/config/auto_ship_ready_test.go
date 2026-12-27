package config

import "testing"

func TestParseAutoShipReady(t *testing.T) {
	for _, tc := range []struct{ value, method, want string }{
		{"", PreorderBalanceDraftOrder, "off"},
		{"off", PreorderBalanceOrderEdit, "off"},
		{"dry_run", PreorderBalanceDraftOrder, "dry_run"},
		{" ON ", PreorderBalanceOrderEdit, "on"},
	} {
		if got, err := parseAutoShipReady(tc.value, tc.method); err != nil || got != tc.want {
			t.Fatalf("%q with %s: got %q, %v", tc.value, tc.method, got, err)
		}
	}
	for _, tc := range []struct{ value, method string }{
		{"on", PreorderBalanceDraftOrder}, // would sell shipped units again
		{"yes", PreorderBalanceOrderEdit},
	} {
		if _, err := parseAutoShipReady(tc.value, tc.method); err == nil {
			t.Fatalf("%q with %s must be rejected", tc.value, tc.method)
		}
	}
}
