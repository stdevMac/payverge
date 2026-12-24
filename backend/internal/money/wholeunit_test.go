package money

import "testing"

func TestChargesWholeUnits(t *testing.T) {
	for code, want := range map[string]bool{
		"JPY": true, "krw": true, " CLP ": true, "PYG": true, "COP": true, "cop": true,
		"USD": false, "EUR": false, "ARS": false, "BHD": false, "": false,
	} {
		if got := ChargesWholeUnits(code); got != want {
			t.Errorf("ChargesWholeUnits(%q) = %v, want %v", code, got, want)
		}
	}
}

func TestFloorToChargeableCents(t *testing.T) {
	for _, tc := range []struct {
		cents int64
		code  string
		want  int64
	}{{33333, "JPY", 33300}, {33399, "COP", 33300}, {33333, "USD", 33333}, {99, "CLP", 0}, {500, "KRW", 500}} {
		if got := FloorToChargeableCents(tc.cents, tc.code); got != tc.want {
			t.Errorf("FloorToChargeableCents(%d, %s) = %d, want %d", tc.cents, tc.code, got, tc.want)
		}
	}
}
