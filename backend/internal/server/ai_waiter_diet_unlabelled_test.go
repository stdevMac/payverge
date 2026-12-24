package server

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/assistantcontract"
	"github.com/stdevmac/payverge/backend/internal/locales"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// withoutDietaryTags is a menu whose dishes nobody has labelled yet.
func withoutDietaryTags(snapshot WaiterMenuSnapshot) WaiterMenuSnapshot {
	snapshot.dietaryTagsByKey = nil
	return snapshot
}

// An unlabelled menu is not an empty one: say the labels are missing and send
// the guest to the staff. Never name a dish, which would read as "this is safe".
func TestFinalizeWaiterV2_UnlabelledDietAsksTheStaff(t *testing.T) {
	for _, tt := range []struct{ locale, message string }{
		{"en", "Vegetarian options?"},
		{"en", "What do you have that's vegan?"},
		{"es", "¿Opciones vegetarianas?"},
		{"es-AR", "¿Tienen algo vegano?"},
		{"it", "Opzioni vegetariane?"},
		{"sv", "Finns det vegetariska alternativ?"},
		{"no", "Har dere vegetariske alternativer?"},
	} {
		t.Run(tt.locale+" "+tt.message, func(t *testing.T) {
			response, err := FinalizeWaiterV2(WaiterFinalizeInput{
				ResponseID: "waiter-diet-unlabelled", Locale: tt.locale, Mode: "ordering",
				UserMessage: tt.message, ModelText: "The Classic Burger is vegetarian.",
				Snapshot: withoutDietaryTags(waiterV2TestSnapshot(t, tt.locale)),
			})
			require.NoError(t, err)
			requireValidWaiterV2(t, response)
			assert.Equal(t, services.DietNotLabelledMessage(tt.locale), response.Answer.Content)
			assert.Equal(t, assistantcontract.StatusComplete, response.Status)
			assert.Empty(t, response.Entities)
			assert.Empty(t, response.Actions)
		})
	}
}

// A diet that is also an allergen question keeps the stricter refusal.
func TestFinalizeWaiterV2_UnlabelledDietWithAllergenKeepsTheRefusal(t *testing.T) {
	snapshot := withoutDietaryTags(waiterV2TestSnapshot(t, "en"))
	for key, entity := range snapshot.RecommendableByKey {
		entity.Allergens = []string{"gluten"}
		snapshot.RecommendableByKey[key] = entity
	}
	for i := range snapshot.Entities {
		snapshot.Entities[i].Allergens = []string{"gluten"}
	}
	response, err := FinalizeWaiterV2(WaiterFinalizeInput{
		ResponseID: "waiter-diet-allergen", Locale: "en", Mode: "ordering",
		UserMessage: "Any vegan gluten free options?", Snapshot: snapshot,
	})
	require.NoError(t, err)
	assert.Contains(t, response.Answer.Content, services.AllergenDisclaimer("en"))
	assert.Empty(t, response.Entities)
}

// Vegan food is vegetarian, so a dish labelled only vegan answers the question.
func TestFinalizeWaiterV2_VeganLabelAnswersAVegetarianAsk(t *testing.T) {
	snapshot := waiterV2TestSnapshot(t, "en")
	burger := WaiterMenuEntityKey{Type: waiterMenuEntityTypeMenuItem, ID: "classic-burger"}
	snapshot.dietaryTagsByKey = map[WaiterMenuEntityKey]map[string]struct{}{burger: {"vegan": {}}}
	response, err := FinalizeWaiterV2(WaiterFinalizeInput{
		ResponseID: "waiter-vegan-is-vegetarian", Locale: "en", Mode: "ordering",
		UserMessage: "Vegetarian options?", Snapshot: snapshot,
	})
	require.NoError(t, err)
	require.Len(t, response.Entities, 1)
	assert.Equal(t, "menu_item:classic-burger", response.Entities[0].ID)
}

func TestDietNotLabelledMessageCoversEveryGuestLocale(t *testing.T) {
	seen := map[string]string{}
	for _, locale := range locales.GuestLocales() {
		message := services.DietNotLabelledMessage(locale.Canonical)
		require.NotEmpty(t, strings.TrimSpace(message), locale.Canonical)
		require.Empty(t, seen[message], "%s repeats the copy of %s", locale.Canonical, seen[message])
		seen[message] = locale.Canonical
	}
}
