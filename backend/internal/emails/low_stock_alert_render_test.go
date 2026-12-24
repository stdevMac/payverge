package emails

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// These alerts are switched in the inventory settings, not in the preferences of
// the person who gets them.
func TestLowStockAlertNamesTheRightSetting(t *testing.T) {
	for locale, want := range map[string]string{"eng": "inventory settings", "es": "inventario", "es_ar": "inventario"} {
		raw, err := os.ReadFile("../../email/templates/" + locale + "/low_stock_alert.html")
		require.NoError(t, err)
		text := strings.ToLower(string(raw))
		require.Contains(t, text, want)
		require.NotContains(t, text, "notification preferences")
		require.NotContains(t, text, "preferencias de notific")
	}
}
