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
		{"es", "¿Le agregan sal a la empanada de carne?", "Empanada de carne"},
		{"es", "¿A la empanada de carne le agregan picante?", "Empanada de carne"},
		{"es", "La empanada de carne, ¿le agregás picante?", "Empanada de carne"},
		{"es", "¿Agregan sal a la empanada de carne?", "Empanada de carne"},
		{"es", "¿Se le puede agregar queso a la empanada de carne?", "Empanada de carne"},
		{"es", "¿Por qué le agregan azúcar a la empanada de carne?", "Empanada de carne"},
		{"es", "Hola, ¿y cómo es la empanada de carne para agregar?", "Empanada de carne"},
		{"en", "Do you put onions in the burger?", "Burger"},
		{"en", "Do you add sugar to the burger?", "Burger"},
		{"en", "Hi do they add sugar to the burger", "Burger"},
		{"en", "Is the burger made to order?", "Burger"},
		{"en", "The burger is made to order, right?", "Burger"},
		{"en", "Why do people order the burger?", "Burger"},
		{"en", "How do you order the burger?", "Burger"},
		{"en", "I'd like to know how much the burger is", "12.00"},
		{"en", "I would like to ask if you put onions in the burger", "Burger"},
		{"en", "Do most people order the burger or the chicken wings?", "Chicken Wings"},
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
		"Como entrada agregame una empanada de carne", "Como plato principal quiero pedir una empanada de carne",
		"¿Me podés sumar una empanada de carne?", "¿Me agregan una empanada de carne?", "Hola qué tal sumame una empanada de carne",
		"A mi pedido le agregás una empanada de carne?",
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

func TestFinalizeWaiterV2_EnglishCartRequestsStillOrder(t *testing.T) {
	for _, message := range []string{
		"Can I order the burger?", "Could you add a burger please", "I'd like the burger", "I would like to order a burger",
		"Please get me a burger", "How much is the burger? Add one", "Is the burger spicy? Add a burger anyway",
		"Can I get an order of the burger", "Put a burger on my order", "How about you add a burger",
	} {
		t.Run(message, func(t *testing.T) {
			assert.Equal(t, []string{"burger"}, cartTargets(askCartWords(t, "en", message)))
		})
	}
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

// A nut-free dish is no answer to "allergic to nuts and shellfish".
func TestFinalizeWaiterV2_OneUnfilterableAllergenIsEnough(t *testing.T) {
	item := func(id, name string, tags, allergens []string) database.MenuItem {
		return database.MenuItem{ID: id, Name: name, Price: 12, Currency: "USD", IsAvailable: true, DietaryTags: tags, Allergens: allergens}
	}
	categories := []database.MenuCategory{{ID: "mains", Name: "Mains", Items: []database.MenuItem{
		item("satay", "Satay", nil, []string{"treenuts"}),
		item("prawn-curry", "Prawn Curry", []string{"nut-free"}, []string{"crustaceans"}),
	}}}
	ask := func(locale, message string) assistantcontract.Response {
		snapshot, err := BuildWaiterMenuSnapshot(WaiterMenuSnapshotInput{
			Business: &database.Business{ID: 9, DefaultLanguage: "en", IsActive: true, KitchenEnabled: true, OrdersEnabled: true},
			Locale:   locale, Mode: "ordering", BusinessOpen: true,
			Categories: categories, SourceCategories: categories, HiddenItemIDs: map[string]bool{},
		})
		require.NoError(t, err)
		response, err := FinalizeWaiterV2(WaiterFinalizeInput{ResponseID: "waiter-two-allergens", Locale: locale, Mode: "ordering", UserMessage: message, Snapshot: snapshot})
		require.NoError(t, err)
		requireValidWaiterV2(t, response)
		return response
	}
	for _, tc := range []struct{ locale, message string }{
		{"en", "I'm allergic to nuts and shellfish, what should I order?"},
		{"en", "I'm allergic to nuts and shellfish, what do you recommend?"},
		{"en", "I'm allergic to nuts and shellfish"},
		{"en", "I'm allergic to nuts and soy, what should I order?"},
		{"en", "I have a nut and egg allergy, what can I eat?"},
		{"es", "Soy alérgico a las nueces y a los mariscos, ¿qué me recomiendas?"},
		{"es", "Soy alérgica al maní y al sésamo, ¿qué puedo pedir?"},
		{"de", "Ich bin allergisch gegen Erdnüsse und Krebstiere, was empfehlen Sie?"},
		{"zh", "我对花生和虾过敏，有什么推荐？"},
	} {
		response := ask(tc.locale, tc.message)
		assert.Empty(t, response.Entities, tc.message)
		assert.NotContains(t, response.Answer.Content, "Prawn", tc.message)
		assert.NotEmpty(t, response.Notices, tc.message)
	}
	// Nuts alone can be filtered.
	assert.Contains(t, ask("en", "I'm allergic to nuts, what should I order?").Answer.Content, "Prawn Curry")
	assert.Contains(t, ask("es", "Soy alérgico al maní, ¿qué me recomiendas?").Answer.Content, "Prawn Curry")
	assert.False(t, waiterNamesUntaggedAllergen("no", "Jeg er allergisk mot nøtter, vis meg menyen"))
}

func TestFinalizeWaiterV2_ShortAndPluralNamesInACartRequest(t *testing.T) {
	quantities := func(response assistantcontract.Response) map[string]int {
		out := map[string]int{}
		for _, action := range response.Actions {
			out[action.Target.ID] = *action.Target.Quantity
		}
		return out
	}
	for _, tc := range []struct {
		locale, message string
		want            map[string]int
		unclear         string
	}{
		{"es", "Agregame una empanada y una coke", map[string]int{"empanada": 1, "coke": 1}, ""},
		{"es", "Agregame dos empanadas y tres cokes", map[string]int{"empanada": 2, "coke": 3}, ""},
		{"en", "Add the wings and a coke", map[string]int{"wings": 1, "coke": 1}, ""},
		{"en", "Add wings, coke", map[string]int{"wings": 1, "coke": 1}, ""},
		{"en", "Add 2 burgers and a coke", map[string]int{"burger": 2, "coke": 1}, ""},
		{"en", "Add 2 burgers", map[string]int{"burger": 2}, ""},
		{"en", "Add a burger with a coke for table 4", map[string]int{"burger": 1, "coke": 1}, ""},
		{"en", "Add the coke to the order", map[string]int{"coke": 1}, ""},
		{"en", "How much is the burger? Add a coke", map[string]int{"coke": 1}, ""},
		{"en", "When you get a chance add a burger", map[string]int{"burger": 1}, ""},
		{"en", "Add a burger and a coke, and make it quick", map[string]int{"burger": 1, "coke": 1}, ""},
		{"en", "Add a burger and cheese", map[string]int{"burger": 1}, "cheese"},
		{"en", "Add a malbec and a coke", map[string]int{"coke": 1}, "malbec"},
		{"en", "Add a malbec by the glass and a coke", map[string]int{"malbec-glass": 1, "coke": 1}, ""},
		{"en", "Add a chicken burger and a coke", map[string]int{"coke": 1}, "chicken burger"},
		{"en", "Add 2 pizzas and a coke", map[string]int{"coke": 1}, "pizzas"},
		{"en", "Add 50 burgers and a coke", map[string]int{"coke": 1}, "burgers"},
		{"es-AR", "Sumame una pizza y una coke", map[string]int{"coke": 1}, "pizza"},
	} {
		t.Run(tc.message, func(t *testing.T) {
			response := askCartWords(t, tc.locale, tc.message)
			assert.Equal(t, tc.want, quantities(response))
			if tc.unclear == "" {
				assert.Equal(t, assistantcontract.StatusComplete, response.Status)
				assert.NotContains(t, response.Answer.Content, "\n")
				return
			}
			assert.Equal(t, assistantcontract.StatusNeedsClarification, response.Status)
			assert.Contains(t, response.Answer.Content, waiterUnclearDishAnswer(tc.locale, tc.unclear))
		})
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
