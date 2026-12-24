package director_tools

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMoneyLabel_NamesTheVenueCurrency(t *testing.T) {
	assert.Equal(t, "$1,234.50", MoneyLabel("USD", 1234.5))
	assert.Equal(t, "$1,234.50", MoneyLabel("", 1234.5))
	assert.Equal(t, "EUR 1,234.50", MoneyLabel("EUR", 1234.5))

	drawer := map[string]any{"open": true, "expected_cash": 80.0}
	for _, spanish := range []bool{true, false} {
		s := liveFloorSummary(ToolEnv{Currency: "ARS"}, spanish, 4, 1, 3, 0, 2, 40600, 0, drawer)
		assert.Contains(t, s, "ARS 406.00")
		assert.NotContains(t, s, "$")
	}
}
