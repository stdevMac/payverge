package ops_guides

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The words on the dashboard, so a renamed tab or button breaks this test and
// not the person following a guide.
func screenLabels(t *testing.T, locale, file string) func(path string) string {
	t.Helper()
	layers := []string{locale}
	if locale == "es-ar" { // es-AR only holds what differs from es
		layers = []string{"es", "es-ar"}
	}
	var trees []map[string]any
	for _, layer := range layers {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "frontend", "src", "i18n", "messages", layer, file+".json"))
		require.NoError(t, err)
		var tree map[string]any
		require.NoError(t, json.Unmarshal(raw, &tree))
		trees = append(trees, tree)
	}
	return func(path string) string {
		label := ""
		for _, tree := range trees {
			var node any = tree
			for _, key := range strings.Split(path, ".") {
				branch, _ := node.(map[string]any)
				node = branch[key]
			}
			if text, ok := node.(string); ok {
				label = text
			}
		}
		require.NotEmpty(t, label, "%s %s", file, path)
		return label
	}
}

func TestCatalog_GuidesUseTheWordsOnTheScreen(t *testing.T) {
	c := NewDefaultCatalog()
	tabKeys := map[string]string{
		"cash-register": "cashRegister", "ai-waiter": "aiWaiter",
		"director-console": "directorConsole", "business-page": "businessPage",
	}
	for _, locale := range []string{"en", "es", "es-AR"} {
		dashboard := screenLabels(t, strings.ToLower(locale), "businessDashboard")
		printers := screenLabels(t, strings.ToLower(locale), "printers")
		open := "Abrir "
		if locale == "en" {
			open = "Open "
		}
		for _, id := range RequiredGuideIDs {
			guide, ok := c.Get(locale, id)
			require.True(t, ok, id)
			key := guide.Tab
			if mapped, ok := tabKeys[key]; ok {
				key = mapped
			}
			assert.Equal(t, open+dashboard("tabs."+key), guide.DestinationLabel, "%s/%s", locale, id)
		}

		for id, buttons := range map[string][]string{
			"printers-connect": {
				printers("addPrinter"), printers("useOnThisBrowser"), printers("wizard.testTicket"),
			},
			"menu-add-item":    {dashboard("dashboard.menuBuilder.buttons.addItem")},
			"tables-create-qr": {dashboard("dashboard.tableManager.createTable"), dashboard("dashboard.tableManager.downloadQrTitle"), dashboard("dashboard.tableManager.card.showQr"), dashboard("dashboard.tableManager.printAll.button")},
			"kitchen-order-flow": {
				dashboard("dashboard.kitchenManager.buttons.startCooking"), dashboard("dashboard.kitchenManager.buttons.markReady"),
			},
			"staff-invite":    {dashboard("tabs.staff"), dashboard("dashboard.staffManagement.buttons.inviteStaff")},
			"schedule-build":  {dashboard("tabs.schedule")},
			"plugins-connect": {dashboard("tabs.plugins"), dashboard("dashboard.pluginManager.configure")},
			// Opening hours are edited in Storefront, not in Settings.
			"settings-update": {dashboard("tabs.settings"), dashboard("tabs.businessPage")},
			"counter-use":     {dashboard("tabs.counter"), dashboard("tabs.bills")},
		} {
			guide, _ := c.Get(locale, id)
			steps := strings.Join(guide.Steps, "\n")
			for _, button := range buttons {
				assert.Contains(t, steps, button, "%s/%s", locale, id)
			}
		}
	}
}
