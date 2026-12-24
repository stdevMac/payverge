package server

import (
	"testing"

	"github.com/stdevmac/payverge/backend/internal/assistantcontract"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/llm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func cartWordsSnapshot(t *testing.T, locale string) WaiterMenuSnapshot {
	t.Helper()
	item := func(id, name string, price float64, tags ...string) database.MenuItem {
		return database.MenuItem{ID: id, Name: name, Price: price, Currency: "USD", IsAvailable: true, DietaryTags: tags}
	}
	categories := []database.MenuCategory{
		{ID: "platos", Name: "Platos", SortOrder: 1, Items: []database.MenuItem{
			item("empanada", "Empanada de carne", 4),
			item("granada", "Ensalada de granada", 9, "vegan"),
			item("burger", "Burger", 12),
			item("cheese-burger", "Cheese Burger", 14),
			item("wings", "Chicken Wings", 11),
		}},
		{ID: "bebidas", Name: "Bebidas", SortOrder: 2, Items: []database.MenuItem{
			item("coke", "Coke", 3),
			item("malbec-glass", "Malbec by the glass", 7),
			item("malbec-bottle", "Malbec bottle", 28),
		}},
	}
	snapshot, err := BuildWaiterMenuSnapshot(WaiterMenuSnapshotInput{
		Business: &database.Business{ID: 9, DefaultLanguage: "es", IsActive: true, KitchenEnabled: true, OrdersEnabled: true},
		Locale:   locale, Mode: "ordering", BusinessOpen: true,
		Categories: categories, SourceCategories: categories, HiddenItemIDs: map[string]bool{},
	})
	require.NoError(t, err)
	return snapshot
}

func askCartWords(t *testing.T, locale, message string) assistantcontract.Response {
	t.Helper()
	response, err := FinalizeWaiterV2(WaiterFinalizeInput{
		ResponseID: "waiter-cart-words", Locale: locale, Mode: "ordering",
		UserMessage: message, Snapshot: cartWordsSnapshot(t, locale),
	})
	require.NoError(t, err)
	requireValidWaiterV2(t, response)
	return response
}

func strayCokeCall() []llm.ToolCall {
	return []llm.ToolCall{{Name: "add_to_cart", Args: map[string]any{"menu_item_id": "coke", "quantity": float64(1)}}}
}

func cartTargets(response assistantcontract.Response) []string {
	ids := make([]string, 0, len(response.Actions))
	for _, action := range response.Actions {
		ids = append(ids, action.Target.ID)
	}
	return ids
}

// "anad" sits inside "empanada" and "granada", so a question about them put the
// dish in the cart.
func TestFinalizeWaiterV2_DishQuestionsAreNotCartRequests(t *testing.T) {
	for _, tc := range []struct{ locale, message, want string }{
		{"es", "¿Cuánto sale la empanada de carne?", "4.00"},
		{"es-AR", "¿Cuánto sale la empanada de carne?", "4.00"},
		{"es", "¿Qué va bien con la empanada de carne?", "Empanada de carne"},
		{"es", "¿Qué lleva la empanada de carne?", "Empanada de carne"},
		{"es", "La ensalada de granada, ¿tiene azúcar añadida?", "Ensalada de granada"},
		{"es", "¿Cuánto cuesta la ensalada de granada para consumo acá?", "9.00"},
		{"es", "¿Qué le pone a la empanada de carne?", "Empanada de carne"},
		{"en", "What do you put in the burger?", "Burger"},
		{"en", "Should I order the burger or the chicken wings?", "Chicken Wings"},
	} {
		t.Run(tc.locale+" "+tc.message, func(t *testing.T) {
			response := askCartWords(t, tc.locale, tc.message)
			assert.Empty(t, response.Actions)
			assert.Contains(t, response.Answer.Content, tc.want)
			assert.False(t, waiterNeedsModel(tc.locale, tc.message, cartWordsSnapshot(t, tc.locale)))
		})
	}
}

func TestFinalizeWaiterV2_SpanishCartVerbsStillOrder(t *testing.T) {
	for _, message := range []string{
		"Agregame una empanada de carne", "Agregá una empanada de carne", "Añade una empanada de carne",
		"Añádeme una empanada de carne", "Sumame una empanada de carne", "Sumá una empanada de carne",
		"¿Me podés sumar una empanada de carne?", "Quiero que me agregues una empanada de carne",
		"¿Cuánto sale la empanada de carne? Agregame una", "Qué tal, sumame una empanada de carne",
	} {
		t.Run(message, func(t *testing.T) {
			assert.Equal(t, []string{"empanada"}, cartTargets(askCartWords(t, "es-AR", message)))
		})
	}
}

// "order" inside a request for advice asked the guest for a dish name instead of
// recommending one.
func TestFinalizeWaiterV2_AdviceWithOrderWordsRecommends(t *testing.T) {
	for _, tc := range []struct{ locale, message string }{
		{"en", "What should I order?"},
		{"en", "What can I order?"},
		{"en", "What can I order that's vegan?"},
		{"en", "I'd like to order something vegan"},
		{"es", "¿Qué puedo pedir?"},
		{"es", "Quiero pedir algo vegano, ¿qué me recomiendas?"},
	} {
		t.Run(tc.message, func(t *testing.T) {
			snapshot := cartWordsSnapshot(t, tc.locale)
			response, err := FinalizeWaiterV2(WaiterFinalizeInput{
				ResponseID: "waiter-advice", Locale: tc.locale, Mode: "ordering", UserMessage: tc.message,
				ValidatedCalls: strayCokeCall(), Snapshot: snapshot,
			})
			require.NoError(t, err)
			requireValidWaiterV2(t, response)
			assert.Empty(t, response.Actions)
			assert.Equal(t, assistantcontract.StatusComplete, response.Status)
			assert.NotEmpty(t, response.Entities)
			assert.False(t, waiterNeedsModel(tc.locale, tc.message, snapshot))
		})
	}
	assert.Contains(t, askCartWords(t, "en", "What can I order that's vegan?").Answer.Content, "granada")

	// A real cart verb without a dish still asks which one.
	response := askCartWords(t, "en", "Add something vegan")
	assert.Equal(t, assistantcontract.StatusNeedsClarification, response.Status)
}

// Advice must not list dishes past an allergy the menu cannot filter on.
func TestFinalizeWaiterV2_AdviceKeepsUnfilterableAllergyRefusal(t *testing.T) {
	for _, message := range []string{
		"I'm allergic to shellfish, what should I order?",
		"I'm allergic to shellfish, what do you recommend?",
	} {
		response := askCartWords(t, "en", message)
		assert.Empty(t, response.Entities, message)
		assert.NotEmpty(t, response.Notices, message)
	}
}

func TestFinalizeWaiterV2_SeveralDishesInOneCartRequest(t *testing.T) {
	assert.Equal(t, []string{"burger", "coke"}, cartTargets(askCartWords(t, "en", "Add a burger and a coke")))
	assert.Equal(t, []string{"cheese-burger", "coke"}, cartTargets(askCartWords(t, "en", "Add a cheese burger and a coke")))
	assert.Equal(t, []string{"burger", "cheese-burger"}, cartTargets(askCartWords(t, "en", "Add a burger and a cheese burger")))

	assert.Equal(t, []string{"burger"}, cartTargets(askCartWords(t, "en", "Add a burger")))

	// Unclear names ask instead of adding dishes the guest did not name.
	for _, message := range []string{"Add a malbec", "Add a chicken burger"} {
		response := askCartWords(t, "en", message)
		assert.Empty(t, response.Actions, message)
		assert.Equal(t, assistantcontract.StatusNeedsClarification, response.Status, message)
	}
}
