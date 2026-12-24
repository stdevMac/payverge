package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestMarketingHaystackHitsUnsellable_SharedWords(t *testing.T) {
	categories := []database.MenuCategory{{Items: []database.MenuItem{
		{ID: "1", Name: "Grilled Salmon"},
		{ID: "2", Name: "Grilled Chicken"},
		{ID: "3", Name: "Caesar Salad"},
		{ID: "4", Name: "Chicken Caesar Salad"},
		{ID: "5", Name: "Grilled Chicken Burger"},
		{ID: "6", Name: "Steak Plate"},
		{ID: "7", Name: "Jalapeño Poppers"},
	}}}
	target := "6"
	offers := []database.Offer{{ID: 1, Name: "Steak Plate Tuesday", TargetID: &target}}
	hidden := map[string]bool{"1": true, "3": true, "5": true, "6": true}
	bundles := []database.Bundle{{ID: 30, Name: "Surf Dinner", Items: `[{"menu_item_id":"1"}]`}}

	for text, want := range map[string]bool{
		"Grilled Chicken":                          false,
		"Our grilled chicken is back tonight.":     false,
		"Chicken Caesar Salad":                     false,
		"Only 1 order in the last 30 days, so try": false,
		"Jalapeño Poppers":                         false,
		"Chicken Caesar Salad\nChicken Caesar Salad is calling your name.\nChicken Caesar Salad": false,
		"Chicken Caesar Salad\nCaesar Salad":                                                     true,
		"Grilled Salmon":                                                                         true,
		"Come for the grilled salmon tonight":                                                    true,
		"Caesar Salad":                                                                           true,
		"Grilled Chicken Burger":                                                                 true,
		"Tonight's hero steak":                                                                   true,
		"Steak Plate Tuesday":                                                                    true,
		"Surf Dinner":                                                                            true,
	} {
		require.Equal(t, want, marketingHaystackHitsUnsellable(text, hidden, categories, bundles, offers), text)
	}
}
