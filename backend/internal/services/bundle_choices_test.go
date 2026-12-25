package services

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	bundleDoneness = database.MenuItemOption{ID: "opt-medium", Name: "Medium", IsRequired: true}
	bundleSauce    = database.MenuItemOption{ID: "opt-sauce", Name: "Pepper sauce", PriceChange: 2}
)

// seedSteakNight adds a bundle of two steaks, which need a doneness, and a beer.
func seedSteakNight(t *testing.T, service *GuestCheckoutService, table database.Table) database.Bundle {
	t.Helper()
	saveTestMenu(t, service, table.BusinessID,
		database.MenuItem{ID: "steak", Name: "Steak", Price: 20, IsAvailable: true,
			Options: []database.MenuItemOption{bundleDoneness, bundleSauce}},
		database.MenuItem{ID: "beer", Name: "Beer", Price: 5, IsAvailable: true})
	refs, err := json.Marshal([]database.BundleItemRef{
		{MenuItemID: "steak", Name: "Steak", Quantity: 2}, {MenuItemID: "beer", Name: "Beer", Quantity: 1},
	})
	require.NoError(t, err)
	bundle := database.Bundle{BusinessID: table.BusinessID, Name: "Steak night", Price: 30, Items: string(refs), IsActive: true}
	require.NoError(t, service.db.Create(&bundle).Error)
	return bundle
}

func steakNightLine(bundle database.Bundle, quantity int, choices []BundleDishChoice) []PromotionInputLine {
	return []PromotionInputLine{{Name: bundle.Name, Quantity: quantity, ItemType: OrderItemTypeBundle,
		BundleID: &bundle.ID, BundleChoices: choices}}
}

func TestBundleChoicesReachThePriceTheKitchenAndTheBill(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	bundle := seedSteakNight(t, service, table)
	line := steakNightLine(bundle, 2, []BundleDishChoice{
		// Guests send the option in their language; the id decides.
		{MenuItemID: "steak", Options: []database.MenuItemOption{{ID: "opt-medium", Name: "Al punto"}}},
		{MenuItemID: "steak", Options: []database.MenuItemOption{bundleDoneness, {ID: "opt-sauce", PriceChange: -50}}},
	})

	result, err := service.Checkout(context.Background(), GuestCheckoutInput{
		TableCode: table.TableCode, ClientRequestID: "steak-night", Items: line})
	require.NoError(t, err)
	assert.EqualValues(t, 6400, result.Quote.SubtotalCents, "two bundles of 30, each with one sauce of 2 at the menu's price")
	assert.EqualValues(t, 6400, result.Bill.Subtotal)

	var order database.Order
	require.NoError(t, service.db.First(&order, result.Order.ID).Error)
	require.NoError(t, database.HydrateOrderSnapshotForWire(&order))
	var lines []database.OrderItem
	require.NoError(t, json.Unmarshal([]byte(order.Items), &lines))
	require.Len(t, lines, 4)
	assert.Equal(t, 32.0, lines[0].Price)
	assert.Equal(t, 64.0, lines[0].Subtotal)
	assert.Equal(t, 2, lines[1].Quantity)
	assert.Equal(t, []database.MenuItemOption{bundleDoneness}, lines[1].Options)
	assert.Equal(t, 2, lines[2].Quantity)
	assert.Equal(t, []database.MenuItemOption{bundleDoneness, bundleSauce}, lines[2].Options)
	assert.Zero(t, lines[2].Subtotal)
	assert.Equal(t, "Beer", lines[3].MenuItemName)
	assert.Empty(t, lines[3].Options)

	billLines := PromotionLinesToBillItems(lines)
	assert.Equal(t, []database.MenuItemOption{bundleDoneness, bundleSauce}, billLines[2].Options)
}

func TestSameChoicesInABundleStayOneKitchenLine(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	bundle := seedSteakNight(t, service, table)
	medium := BundleDishChoice{MenuItemID: "steak", Options: []database.MenuItemOption{bundleDoneness}}
	projection, err := service.QuoteForTable(context.Background(), table.TableCode,
		steakNightLine(bundle, 1, []BundleDishChoice{medium, medium, medium}), "")
	require.NoError(t, err)
	require.Len(t, projection.Quote.Lines, 3)
	assert.Equal(t, 2, projection.Quote.Lines[1].Quantity)
}

func TestBundleRefusesAMissingChoiceOnlyFromPagesThatOfferIt(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	bundle := seedSteakNight(t, service, table)
	medium := BundleDishChoice{MenuItemID: "steak", Options: []database.MenuItemOption{bundleDoneness}}

	for name, choices := range map[string][]BundleDishChoice{
		"nothing chosen": {}, "one of two": {medium},
	} {
		t.Run(name, func(t *testing.T) {
			var invalid *OrderValidationError
			_, err := service.QuoteForTable(context.Background(), table.TableCode, steakNightLine(bundle, 1, choices), "")
			require.ErrorAs(t, err, &invalid)
			assert.Equal(t, OrderErrCodeOptionRequired, invalid.Code)
			_, err = service.Checkout(context.Background(), GuestCheckoutInput{
				TableCode: table.TableCode, ClientRequestID: "missing " + name, Items: steakNightLine(bundle, 1, choices)})
			require.ErrorAs(t, err, &invalid)
			assert.Equal(t, OrderErrCodeOptionRequired, invalid.Code)
		})
	}

	// A page from before the update cannot ask, so the kitchen is told to.
	result, err := service.Checkout(context.Background(), GuestCheckoutInput{
		TableCode: table.TableCode, ClientRequestID: "old-page", Items: steakNightLine(bundle, 1, nil)})
	require.NoError(t, err)
	require.NoError(t, database.HydrateOrderSnapshotForWire(&result.Order))
	var lines []database.OrderItem
	require.NoError(t, json.Unmarshal([]byte(result.Order.Items), &lines))
	assert.Equal(t, "Not chosen: Medium", lines[1].SpecialRequests)
	assert.Empty(t, lines[2].SpecialRequests)
}

func TestDeliveryBundleChoices(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	bundle := seedSteakNight(t, service, table)
	InvalidatePricingCache(table.BusinessID)
	delivery := &DeliveryService{db: service.db}
	price := func(choices []BundleDishChoice) (PromotionResult, error) {
		result, _, err := delivery.priceDeliveryItems(table.BusinessID, []DeliveryCheckoutItemInput{{
			MenuItemName: bundle.Name, Quantity: 1, Price: 30, ItemType: OrderItemTypeBundle,
			BundleID: &bundle.ID, BundleChoices: choices}}, "")
		return result, err
	}

	var invalid *OrderValidationError
	_, err := price([]BundleDishChoice{})
	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, OrderErrCodeOptionRequired, invalid.Code)
	assert.Contains(t, err.Error(), "'Medium' must be chosen for 'Steak night'", "the guest has the bundle in the cart, not the steak")

	sauced := BundleDishChoice{MenuItemID: "steak", Options: []database.MenuItemOption{bundleDoneness, bundleSauce}}
	priced, err := price([]BundleDishChoice{sauced, sauced})
	require.NoError(t, err)
	assert.Equal(t, 34.0, PromotionLinesSubtotal(priced.Lines))
	assert.Equal(t, []database.MenuItemOption{bundleDoneness, bundleSauce}, priced.Lines[1].Options)

	priced, err = price(nil)
	require.NoError(t, err)
	assert.Equal(t, "Not chosen: Medium", priced.Lines[1].SpecialRequests)
}
