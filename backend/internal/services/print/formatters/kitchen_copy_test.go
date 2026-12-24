package formatters

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Paper and the kitchen screen must name an allergen alike.
func TestAllergenLabels_MatchTheKitchenScreen(t *testing.T) {
	for lang, dir := range map[string]string{"en": "en", "es": "es", "es-AR": "es"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "frontend", "src", "i18n", "messages", dir, "businessDashboard.json"))
		if err != nil {
			t.Skipf("frontend messages not available: %v", err)
		}
		var messages struct {
			Dashboard struct {
				MenuBuilder struct {
					Items struct {
						AllergenNames map[string]string `json:"allergenNames"`
					} `json:"items"`
				} `json:"menuBuilder"`
			} `json:"dashboard"`
		}
		if err := json.Unmarshal(raw, &messages); err != nil {
			t.Fatal(err)
		}
		names := messages.Dashboard.MenuBuilder.Items.AllergenNames
		if len(names) == 0 {
			t.Fatalf("%s: no allergenNames found", dir)
		}
		for id, want := range names {
			if got := AllergenLabels(lang, []string{id}); !slices.Equal(got, []string{want}) {
				t.Errorf("AllergenLabels(%q, %q) = %q, want %q", lang, id, got, want)
			}
		}
	}
}

func TestAllergenLabels_KeepsUnknownValues(t *testing.T) {
	got := AllergenLabels("es", []string{"SO2", "Kiwi de la casa"})
	if !slices.Equal(got, []string{"Dióxido de azufre", "Kiwi de la casa"}) {
		t.Fatalf("got %q", got)
	}
}

func TestLocalizeOrderNote(t *testing.T) {
	cases := []struct{ lang, note, want string }{
		{"es", "Table 4 - Additional Items", "Mesa 4 - Artículos adicionales"},
		{"es-AR", "Table 4 - Initial Order", "Mesa 4 - Pedido inicial"},
		{"es", "Counter 2 - Initial Order", "Barra 2 - Pedido inicial"},
		{"es", "Patio A - Additional Items", "Patio A - Artículos adicionales"},
		{"es", "Tablecloth Corner - Initial Order", "Tablecloth Corner - Pedido inicial"},
		{"en", "Table 4 - Additional Items", "Table 4 - Additional Items"},
		{"es", "No onions, Additional Items later", "No onions, Additional Items later"},
		{"es", " - Additional Items", " - Additional Items"},
		{"es", "sin sal ", "sin sal "},
		{"es", "", ""},
	}
	for _, c := range cases {
		if got := LocalizeOrderNote(c.lang, c.note); got != c.want {
			t.Errorf("LocalizeOrderNote(%q, %q) = %q, want %q", c.lang, c.note, got, c.want)
		}
	}
}
