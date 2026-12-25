package server

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWaiterMoneyLabelMatchesTheMenu(t *testing.T) {
	for _, tc := range []struct {
		code, locale string
		cents        int64
		want         string
	}{
		{"USD", "en", 1400, "$14.00"},
		{"", "en", 1400, "$14.00"},
		{"ARS", "en", 300000, "ARS 3,000.00"},
		{"ARS", "es-AR", 300000, "$ 3.000,00"},
		{"ARS", "es", 300000, "$ 3.000,00"},
		{"MXN", "es", 125050, "$1,250.50"},
		{"MXN", "en", 125050, "MX$1,250.50"},
		{"USD", "es", 1250, "12,50 US$"},
		{"EUR", "es", 1250, "12,50 €"},
		{"EUR", "de", 1234550, "12.345,50 €"},
		{"BRL", "pt", 1234550, "R$ 12.345,50"},
		{"PEN", "es", 1250, "S/ 12.50"},
		{"CLP", "es", 1250000, "$12.500"},
		{"JPY", "ja", 120000, "¥1,200"},
		{"TRY", "tr", 8550, "₺85,50"},
		{"AED", "en", 5000, "AED 50.00"},
		// Never an empty or broken amount.
		{"ZZZ", "en", 5000, "ZZZ 50.00"},
		{"USD", "", 5000, "$50.00"},
	} {
		got := strings.NewReplacer("\u00a0", " ", "\u202f", " ").Replace(waiterMoneyLabel(tc.cents, tc.code, tc.locale))
		assert.Equal(t, tc.want, got, "%s in %q", tc.code, tc.locale)
	}
	assert.Contains(t, waiterMoneyLabel(300000, "AED", "ar"), "3,000.00")
}
