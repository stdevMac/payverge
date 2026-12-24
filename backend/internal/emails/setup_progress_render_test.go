package emails

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func newBodyCaptureServer(t *testing.T) (*EmailServer, *bodyCaptureProvider) {
	t.Helper()
	provider := &bodyCaptureProvider{}
	server, err := NewEmailServer(provider, "noreply@example.com", "updates@example.com", realTemplatesRoot(t))
	require.NoError(t, err)
	return server, provider
}

const testDashboardURL = "https://app.example/business/1/dashboard"

func TestSetupNudgeCountsMissingStepsAndOpensTheRightTab(t *testing.T) {
	server, provider := newBodyCaptureServer(t)
	for language, m := range map[string]struct{ one, two, later, address string }{
		"en":    {"One step left", "2 quick steps left", "After that, set up your tables", "address"},
		"es":    {"Falta un paso", "Faltan 2 pasos", "Después, crea tus mesas", "dirección"},
		"es-AR": {"Falta un paso", "Faltan 2 pasos", "Después, creá tus mesas", "dirección"},
	} {
		t.Run(language, func(t *testing.T) {
			send := func(step string, others ...string) string {
				require.NoError(t, server.SendSetupNudgeEmail([]string{"owner@bistro.example"}, "Alex", step, testDashboardURL, false, language, others...))
				return provider.body
			}

			body := send("menu", "tables")
			require.Contains(t, body, m.two)
			require.NotContains(t, body, m.one)
			require.Contains(t, body, m.later)
			require.Contains(t, body, testDashboardURL+"?tab=menu")

			body = send("tables")
			require.Contains(t, body, m.one)
			require.NotContains(t, body, m.later)
			require.Contains(t, body, testDashboardURL+"?tab=tables")

			body = send("menu", "profile")
			require.Contains(t, body, m.two)
			require.NotContains(t, body, m.later, "the tables already exist")

			body = send("profile")
			require.Contains(t, body, testDashboardURL+"?tab=settings")
			require.NotContains(t, body, "("+m.address)
			require.NotContains(t, body, m.address+",")
		})
	}
}

func TestGettingStartedListsOnlyWhatIsMissing(t *testing.T) {
	server, provider := newBodyCaptureServer(t)
	for language, m := range map[string]struct{ menu, tables, testOrder string }{
		"en":    {"Add your menu", "Set up your tables", "Place a test order"},
		"es":    {"Agrega tu menú", "Crea tus mesas", "Haz un pedido de prueba"},
		"es-AR": {"Agregá tu menú", "Creá tus mesas", "Hacé un pedido de prueba"},
	} {
		t.Run(language, func(t *testing.T) {
			send := func(missing ...string) string {
				require.NoError(t, server.SendGettingStartedEmail([]string{"owner@bistro.example"}, "Alex", testDashboardURL, language, true, missing...))
				return provider.body
			}

			body := send("menu", "tables")
			require.Contains(t, body, m.menu)
			require.Contains(t, body, m.tables)
			require.Contains(t, body, testDashboardURL+"?tab=menu")
			require.Contains(t, body, testDashboardURL+"?tab=tables")
			require.NotContains(t, body, m.testOrder)

			body = send("tables")
			require.NotContains(t, body, m.menu)
			require.Contains(t, body, m.tables)

			body = send()
			require.NotContains(t, body, m.menu)
			require.NotContains(t, body, m.tables)
			require.Contains(t, body, m.testOrder)
			require.NotContains(t, body, "/dashboard?tab=")
		})
	}
}

// Card providers are switched off by default in production, so the email must
// not send an owner looking for something this server does not have.
func TestGettingStartedMentionsCardsOnlyWhenOffered(t *testing.T) {
	server, provider := newBodyCaptureServer(t)
	for language, m := range map[string]struct{ cards, cash string }{
		"en":    {"Add cards", "cash"},
		"es":    {"Agrega tarjetas", "efectivo"},
		"es-AR": {"Agregá tarjetas", "efectivo"},
	} {
		t.Run(language, func(t *testing.T) {
			send := func(cardsOffered bool) string {
				require.NoError(t, server.SendGettingStartedEmail([]string{"owner@bistro.example"}, "Alex", testDashboardURL, language, cardsOffered))
				return provider.body
			}
			require.Contains(t, send(true), m.cards)
			body := send(false)
			require.Contains(t, body, m.cash)
			require.NotContains(t, body, "card")
			require.NotContains(t, body, "tarjeta")
		})
	}
}
