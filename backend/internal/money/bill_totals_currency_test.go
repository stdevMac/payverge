package money

import (
	"math"
	"math/rand"
	"testing"
)

// centRoundedShare is the rule every currency used before whole-unit currencies
// got their own rounding. Currencies with a minor unit must still match it.
func centRoundedShare(cents int64, ratePercent float64) int64 {
	return (cents*int64(math.Round(ratePercent*1000)) + 50000) / 100000
}

func randomBillInputs(r *rand.Rand) (subtotal int64, tax, service float64) {
	return r.Int63n(50_000_000), float64(r.Intn(100_001)) / 1000, float64(r.Intn(100_001)) / 1000
}

func TestBillTotalsCents_MinorUnitCurrenciesDoNotMove(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	currencies := []string{"USD", "EUR", "ARS", "MXN", "BRL", "UYU", "HUF", "TWD", "BHD", "KWD", "TND", "JOD", ""}
	for range 200_000 {
		subtotal, taxRate, serviceRate := randomBillInputs(r)
		wantTax, wantService := centRoundedShare(subtotal, taxRate), centRoundedShare(subtotal, serviceRate)
		currency := currencies[r.Intn(len(currencies))]
		tax, service, total := BillTotalsCents(subtotal, taxRate, serviceRate, currency)
		if tax != wantTax || service != wantService || total != subtotal+wantTax+wantService {
			t.Fatalf("%s %d at %g%%/%g%%: got (%d, %d, %d), want (%d, %d, %d)", currency, subtotal, taxRate, serviceRate,
				tax, service, total, wantTax, wantService, subtotal+wantTax+wantService)
		}
		bps := r.Int63n(10_001)
		if got, want := BasisPointsCents(subtotal, bps, currency), (subtotal*bps+5000)/10000; got != want {
			t.Fatalf("%s %d at %d bps: got %d, want %d", currency, subtotal, bps, got, want)
		}
	}
}

func TestBillTotalsCents_WholeUnitCurrenciesStayWhole(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	currencies := []string{"COP", "cop"}
	for code := range zeroDecimalCurrencies {
		currencies = append(currencies, code)
	}
	for range 200_000 {
		subtotal, taxRate, serviceRate := randomBillInputs(r)
		subtotal -= subtotal % 100
		currency := currencies[r.Intn(len(currencies))]
		tax, service, total := BillTotalsCents(subtotal, taxRate, serviceRate, currency)
		if tax%100 != 0 || service%100 != 0 || total%100 != 0 || total != subtotal+tax+service {
			t.Fatalf("%s %d at %g%%/%g%%: rows (%d, %d, %d) are not whole or do not add up", currency, subtotal, taxRate, serviceRate, tax, service, total)
		}
		for _, row := range [][2]int64{{tax, int64(math.Round(taxRate * 1000))}, {service, int64(math.Round(serviceRate * 1000))}} {
			// Never more than half a unit from the exact share.
			if diff := row[0]*100000 - subtotal*row[1]; diff > 50*100000 || diff < -50*100000 {
				t.Fatalf("%s %d: %d is more than half a unit off", currency, subtotal, row[0])
			}
		}
	}
}

func TestBillTotalsCents_WholeUnitRounding(t *testing.T) {
	for _, tc := range []struct {
		currency              string
		subtotal              int64
		taxRate, serviceRate  float64
		wantTax, wantS, total int64
	}{
		{"JPY", 100500, 10, 0, 10100, 0, 110600},        // 100.5 rounds up
		{"CLP", 999000, 19, 10, 189800, 99900, 1288700}, // 1898.1 and 999
		{"COP", 1235000, 8, 10, 98800, 123500, 1457300},
		{"KRW", 100, 49.999, 0, 0, 0, 100}, // rounded once: 0.49999 is not 0.50 then 1
	} {
		tax, service, total := BillTotalsCents(tc.subtotal, tc.taxRate, tc.serviceRate, tc.currency)
		if tax != tc.wantTax || service != tc.wantS || total != tc.total {
			t.Errorf("%s %d: got (%d, %d, %d), want (%d, %d, %d)", tc.currency, tc.subtotal, tax, service, total, tc.wantTax, tc.wantS, tc.total)
		}
	}
}

func TestRoundToChargeableCents(t *testing.T) {
	for _, tc := range []struct {
		cents int64
		code  string
		want  int64
	}{{33349, "JPY", 33300}, {33350, "COP", 33400}, {33350, "USD", 33350}, {33355, "BHD", 33355}} {
		if got := RoundToChargeableCents(tc.cents, tc.code); got != tc.want {
			t.Errorf("RoundToChargeableCents(%d, %s) = %d, want %d", tc.cents, tc.code, got, tc.want)
		}
	}
}

func BenchmarkBillTotalsCents(b *testing.B) {
	for _, currency := range []string{"USD", "JPY"} {
		b.Run(currency, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				_, _, _ = BillTotalsCents(210000, 8.875, 10, currency)
			}
		})
	}
	b.Run("cent-rule-before", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			_, _ = centRoundedShare(210000, 8.875), centRoundedShare(210000, 10)
		}
	})
}
