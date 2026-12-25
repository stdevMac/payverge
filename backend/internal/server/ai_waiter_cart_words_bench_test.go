package server

import (
	"fmt"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A guest turn the server answers without a model, on a 200-dish menu.
func BenchmarkFinalizeWaiterV2CartWords(b *testing.B) {
	items := []database.MenuItem{
		{ID: "burger", Name: "Burger", Price: 12, Currency: "USD", IsAvailable: true},
		{ID: "coke", Name: "Coke", Price: 3, Currency: "USD", IsAvailable: true},
	}
	for i := range 198 {
		items = append(items, database.MenuItem{ID: fmt.Sprintf("item-%d", i), Name: fmt.Sprintf("Roast platter number%d", i), Price: 9, Currency: "USD", IsAvailable: true})
	}
	categories := []database.MenuCategory{{ID: "all", Name: "All", Items: items}}
	snapshot, err := BuildWaiterMenuSnapshot(WaiterMenuSnapshotInput{
		Business: &database.Business{ID: 9, DefaultLanguage: "en", IsActive: true, KitchenEnabled: true, OrdersEnabled: true},
		Locale:   "en", Mode: "ordering", BusinessOpen: true,
		Categories: categories, SourceCategories: categories, HiddenItemIDs: map[string]bool{},
	})
	if err != nil {
		b.Fatal(err)
	}
	for name, message := range map[string]string{
		"question": "Do you put onions in the burger?",
		"price":    "How much are the burger and the coke?",
		"cart":     "Add a burger and a coke",
		"allergy":  "I'm allergic to nuts, what do you recommend?",
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := FinalizeWaiterV2(WaiterFinalizeInput{ResponseID: "bench", Locale: "en", Mode: "ordering", UserMessage: message, Snapshot: snapshot}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
