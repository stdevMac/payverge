package services

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func saveTestMenu(t *testing.T, service *GuestCheckoutService, businessID uint, items ...database.MenuItem) {
	t.Helper()
	raw, err := json.Marshal([]database.MenuCategory{{ID: "mains", Name: "Mains", Items: items}})
	require.NoError(t, err)
	require.NoError(t, service.db.Model(&database.Menu{}).Where("business_id = ?", businessID).
		Update("categories", string(raw)).Error)
	InvalidatePricingCache(businessID)
}

func menuLine(id, name string, options ...database.MenuItemOption) PromotionInputLine {
	return PromotionInputLine{Name: name, MenuItemID: id, Quantity: 1, ItemType: OrderItemTypeMenuItem, Options: options}
}

// The quote must name a switched-off dish like checkout does, or the cart only
// says that something went wrong.
func TestQuoteNamesManuallyDisabledDish(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	saveTestMenu(t, service, table.BusinessID,
		database.MenuItem{ID: "burger", Name: "Burger", Price: 9.99, IsAvailable: false},
		database.MenuItem{ID: "soup", Name: "Soup", Price: 5, IsAvailable: true})
	refs, err := json.Marshal([]database.BundleItemRef{{MenuItemID: "burger", Name: "Burger", Quantity: 1}})
	require.NoError(t, err)
	bundle := database.Bundle{BusinessID: table.BusinessID, Name: "Burger Deal", Price: 8.99, Items: string(refs), IsActive: true}
	require.NoError(t, service.db.Create(&bundle).Error)
	InvalidatePricingCache(table.BusinessID)
	want := []ItemNotOrderableDetail{{MenuItemID: "burger", Reason: OrderabilityManualDisabled}}

	for name, items := range map[string][]PromotionInputLine{
		"dish": {menuLine("soup", "Soup"), menuLine("burger", "Burger")},
		"bundle": {{Name: bundle.Name, MenuItemID: fmt.Sprintf("bundle:%d", bundle.ID),
			Quantity: 1, ItemType: OrderItemTypeBundle, BundleID: &bundle.ID}},
	} {
		t.Run(name, func(t *testing.T) {
			var blocked *ItemNotOrderableError
			_, err := service.QuoteForTable(context.Background(), table.TableCode, items, "")
			require.ErrorAs(t, err, &blocked)
			assert.Equal(t, want, blocked.Items)

			_, err = service.QuoteForBusiness(context.Background(), table.BusinessID, items, "")
			require.ErrorAs(t, err, &blocked)
			assert.Equal(t, want, blocked.Items)

			_, err = service.Checkout(context.Background(), GuestCheckoutInput{
				TableCode: table.TableCode, ClientRequestID: "off-" + name, Items: items})
			require.ErrorAs(t, err, &blocked)
			assert.Equal(t, want, blocked.Items)
		})
	}

	// A dish that is not on the menu at all keeps its own code, for staff too.
	unknown := []PromotionInputLine{menuLine("gone", "Gone")}
	var invalid *OrderValidationError
	_, err = service.QuoteForTable(context.Background(), table.TableCode, unknown, "")
	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, OrderErrCodeItemNotFound, invalid.Code)
	_, err = service.QuoteForBusiness(context.Background(), table.BusinessID, unknown, "")
	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, OrderErrCodeItemNotFound, invalid.Code)
}

func TestGuestsMustChooseRequiredOptions(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	doneness := database.MenuItemOption{ID: "opt-cooked", Name: "Tell us how it is cooked", IsRequired: true}
	cheese := database.MenuItemOption{ID: "opt-cheese", Name: "Cheese", PriceChange: 1}
	saveTestMenu(t, service, table.BusinessID, database.MenuItem{ID: "burger", Name: "Burger", Price: 9.99,
		IsAvailable: true, Options: []database.MenuItemOption{doneness, cheese}})
	checkout := func(id string, line PromotionInputLine) error {
		_, err := service.Checkout(context.Background(), GuestCheckoutInput{
			TableCode: table.TableCode, ClientRequestID: id, Items: []PromotionInputLine{line}})
		return err
	}

	for i, line := range []PromotionInputLine{menuLine("burger", "Burger"), menuLine("burger", "Burger", cheese)} {
		var invalid *OrderValidationError
		_, err := service.QuoteForTable(context.Background(), table.TableCode, []PromotionInputLine{line}, "")
		require.ErrorAs(t, err, &invalid)
		assert.Equal(t, OrderErrCodeOptionRequired, invalid.Code)
		require.ErrorAs(t, checkout(fmt.Sprintf("missing-%d", i), line), &invalid)
		assert.Equal(t, OrderErrCodeOptionRequired, invalid.Code)

		_, err = service.QuoteForBusiness(context.Background(), table.BusinessID, []PromotionInputLine{line}, "")
		require.NoError(t, err, "staff may enter what was agreed at the table")
	}

	// Guests may send only the name, or a translated name with the id.
	require.NoError(t, checkout("by-id", menuLine("burger", "Burger", database.MenuItemOption{ID: doneness.ID, Name: "Punto"})))
	require.NoError(t, checkout("by-name", menuLine("burger", "Burger", database.MenuItemOption{Name: doneness.Name})))
}
