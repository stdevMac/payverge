package services

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSanitizeMenuCategories_DropsBadPricesAndAllergens(t *testing.T) {
	cats := []database.MenuCategory{{
		Name: "Mains",
		Items: []database.MenuItem{
			{Name: "ok", Price: 12.5, Allergens: []string{"gluten", "bogus"}, DietaryTags: []string{"vegan", "nope"}},
			{Name: "zero", Price: 0},
			{Name: "negative", Price: -3},
			{Name: "huge", Price: MaxMenuItemPriceExclusive},
		},
	}}
	out, rep := SanitizeMenuCategories(cats, "USD")
	require.Len(t, out[0].Items, 1)
	assert.Equal(t, "ok", out[0].Items[0].Name)
	assert.Equal(t, []string{"gluten"}, out[0].Items[0].Allergens)
	assert.Equal(t, []string{"vegan"}, out[0].Items[0].DietaryTags)
	assert.Equal(t, 3, rep.DroppedItems)
	assert.Equal(t, 1, rep.DroppedAllergens)
	assert.Equal(t, 1, rep.DroppedDietaryTags)
}

// Prices are major currency units, so a normal dish in ARS, CLP or IDR is a five or
// six digit number and must survive the import.
func TestSanitizeMenuCategories_KeepsHighDenominationPrices(t *testing.T) {
	out, rep := SanitizeMenuCategories([]database.MenuCategory{{
		Name: "Parrilla",
		Items: []database.MenuItem{
			{Name: "Bife de chorizo", Price: 34000},
			{Name: "Nasi goreng", Price: 185000},
		},
	}}, "USD")
	require.Len(t, out[0].Items, 2)
	assert.Equal(t, 34000.0, out[0].Items[0].Price)
	assert.Zero(t, rep.DroppedItems)
	assert.Empty(t, rep.Dropped)
}

// Near-canonical extract/LLM IDs must rewrite to the frontend ALLERGENS set
// rather than silently disappearing (audit: peanuts/tree_nuts/sulfites).
func TestSanitizeMenuCategories_NormalizesNearCanonicalAllergens(t *testing.T) {
	cats := []database.MenuCategory{{
		Name: "Mains",
		Items: []database.MenuItem{{
			Name:  "Pad Thai",
			Price: 14.5,
			Allergens: []string{
				"peanuts", // → peanut
				"unicorn_dust",
				"gluten",
				"tree_nuts", // → treenuts
				"sulfites",  // → so2
				"peanut",    // already canonical; dedupe with peanuts
				"DAIRY",     // case fold
				"Soy",       // → soya
			},
			DietaryTags: []string{"gluten_free", "VEGAN", "keto"},
		}},
	}}
	out, rep := SanitizeMenuCategories(cats, "USD")
	require.Len(t, out[0].Items, 1)
	item := out[0].Items[0]
	assert.Equal(t, []string{"peanut", "gluten", "treenuts", "so2", "dairy", "soya"}, item.Allergens)
	assert.Equal(t, []string{"gluten-free", "vegan"}, item.DietaryTags)
	assert.Equal(t, 1, rep.DroppedAllergens, "only unicorn_dust is a true drop")
	assert.Equal(t, 1, rep.DroppedDietaryTags, "only keto is a true drop")
	assert.Equal(t, 0, rep.DroppedItems)
	require.NotEmpty(t, rep.Retained)
	assert.Contains(t, rep.Retained, MenuSanitizeDecision{
		CategoryIndex:  0,
		CategoryName:   "Mains",
		ItemIndex:      0,
		ItemName:       "Pad Thai",
		Field:          "allergens",
		Value:          "peanuts",
		CanonicalValue: "peanut",
		Reason:         "alias_normalized",
	})
	require.NotEmpty(t, rep.Dropped)
	assert.Contains(t, rep.Dropped, MenuSanitizeDecision{
		CategoryIndex: 0,
		CategoryName:  "Mains",
		ItemIndex:     0,
		ItemName:      "Pad Thai",
		Field:         "allergens",
		Value:         "unicorn_dust",
		Reason:        "unknown_enum_value",
	})
}

func TestDemoSeedMenuEnumsAreCanonical(t *testing.T) {
	raw, err := os.ReadFile("../../scripts/demo_seed.sql")
	require.NoError(t, err)

	menuBlock := regexp.MustCompile(`(?s)CREATE TEMP TABLE demo_seed_menu_items .*?SELECT jsonb_agg`).Find(raw)
	require.NotEmpty(t, menuBlock, "demo menu fixture block must remain discoverable")
	pairs := regexp.MustCompile(`(?:true|false),'(\[[^']*\])'(?:::jsonb)?,'(\[[^']*\])'(?:::jsonb)?`).FindAllSubmatch(menuBlock, -1)
	require.NotEmpty(t, pairs, "demo fixture must expose allergen/tag arrays")

	for _, pair := range pairs {
		var allergens, tags []string
		require.NoError(t, json.Unmarshal(pair[1], &allergens))
		require.NoError(t, json.Unmarshal(pair[2], &tags))
		for _, value := range allergens {
			assert.Equal(t, []string{value}, resolveAllergenIDs(value), "demo allergen %q is unknown or an alias", value)
		}
		for _, value := range tags {
			canonical, ok := resolveDietaryTagID(value)
			assert.True(t, ok, "demo dietary tag %q is unknown", value)
			assert.Equal(t, value, canonical, "demo dietary tag %q is an alias, not canonical", value)
		}
	}
}

func TestResolveAllergenIDs_Aliases(t *testing.T) {
	cases := map[string][]string{
		"peanut":       {"peanut"},
		"peanuts":      {"peanut"},
		" Peanuts ":    {"peanut"},
		"tree_nuts":    {"treenuts"},
		"tree-nuts":    {"treenuts"},
		"Tree Nuts":    {"treenuts"},
		"nuts":         {"treenuts", "peanut"},
		"Shellfish":    {"crustaceans", "mollusc"},
		"sulfites":     {"so2"},
		"sulphites":    {"so2"},
		"so2":          {"so2"},
		"unicorn_dust": nil,
		"":             nil,
	}
	for in, want := range cases {
		assert.Equal(t, want, resolveAllergenIDs(in), "in=%q", in)
	}
}

// "Shellfish" and "nuts" on a printed menu can mean either allergen, so the dish
// gets both, each once, and the report names both.
func TestSanitizeMenuCategories_WideAllergenKeepsEveryMeaning(t *testing.T) {
	out, r := SanitizeMenuCategories([]database.MenuCategory{{
		Name: "Mains",
		Items: []database.MenuItem{{
			Name: "Paella", Price: 12, Allergens: []string{"mollusc", "shellfish", "nuts"},
		}},
	}}, "EUR")

	assert.Equal(t, []string{"mollusc", "crustaceans", "treenuts", "peanut"}, out[0].Items[0].Allergens)
	assert.False(t, r.HasDrops())
	var fromAlias []string
	for _, d := range r.Retained {
		if d.Reason == "alias_normalized" {
			fromAlias = append(fromAlias, d.Value+"="+d.CanonicalValue)
		}
	}
	assert.Equal(t, []string{"shellfish=crustaceans", "nuts=treenuts", "nuts=peanut"}, fromAlias)
}

// bill_items.name is a varchar(255): a longer name would make every order that
// contains the item fail, so imports and generated menus shorten it.
func TestSanitizeMenuCategories_ShortensNamesBillItemsCannotHold(t *testing.T) {
	fits := strings.Repeat("é", MaxMenuItemNameLength)
	out, r := SanitizeMenuCategories([]database.MenuCategory{{
		Name:  "Mains",
		Items: []database.MenuItem{{Name: fits, Price: 5}, {Name: fits + "é", Price: 5}},
	}}, "USD")

	if got := out[0].Items[0].Name; got != fits {
		t.Fatalf("a %d-character name must be untouched, got %d", MaxMenuItemNameLength, len([]rune(got)))
	}
	if got := out[0].Items[1].Name; got != fits {
		t.Fatalf("want the name cut to %d characters, got %d", MaxMenuItemNameLength, len([]rune(got)))
	}
	if r.HasDrops() || len(r.Retained) != 1 || r.Retained[0].Reason != "name_shortened" {
		t.Fatalf("want one name_shortened decision and no drops, got %+v", r)
	}
}

func TestSanitizeMenuCategories_RoundsPricesToWhatIsCharged(t *testing.T) {
	menu := func() []database.MenuCategory {
		return []database.MenuCategory{{Items: []database.MenuItem{{
			Name: "Dish", Price: 12.255, Options: []database.MenuItemOption{{PriceChange: 0.5}},
		}}}}
	}
	kwd, _ := SanitizeMenuCategories(menu(), "KWD")
	require.Equal(t, 12.26, kwd[0].Items[0].Price)
	require.Equal(t, 0.5, kwd[0].Items[0].Options[0].PriceChange)
	jpy, _ := SanitizeMenuCategories(menu(), "JPY")
	require.Equal(t, 12.0, jpy[0].Items[0].Price)
	require.Equal(t, 1.0, jpy[0].Items[0].Options[0].PriceChange)
}
