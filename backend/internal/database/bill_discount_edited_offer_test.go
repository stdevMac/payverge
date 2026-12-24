package database

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	editedOfferDrink    = "00000000-0000-4000-8000-00000000a001"
	editedOfferOther    = "00000000-0000-4000-8000-00000000a002"
	editedOfferDiscount = "00000000-0000-4000-8000-00000000d001"
	editedOfferSecond   = "00000000-0000-4000-8000-00000000d002"
)

func drinksLine(id string, orderID *uint, price float64, qty int) BillItem {
	return BillItem{
		ID: id, MenuItemID: "drink", Name: "Drink", Price: price, Quantity: qty,
		Subtotal: price * float64(qty), ItemType: "menu_item", OrderID: orderID,
	}
}

func editOffer(t *testing.T, offer *Offer, changes map[string]interface{}) {
	t.Helper()
	require.NoError(t, db.Model(&Offer{}).Where("id = ?", offer.ID).Updates(changes).Error)
}

func requireDiscount(t *testing.T, items []BillItem, id string, want float64) {
	t.Helper()
	line := findBillItem(items, id)
	require.NotNil(t, line)
	require.InDelta(t, -want, line.Subtotal, 0.001)
}

func TestAdjustBillItemKeepsTheTermsOfAnOfferEditedLater(t *testing.T) {
	t.Run("percentage", func(t *testing.T) {
		setupOrderTestDB(t)
		biz := helperBusiness(t, 0, 0)
		offer := helperOffer(t, biz.ID, "percentage", 50)
		bill := helperBill(t, biz, []BillItem{
			drinksLine(editedOfferDrink, nil, 10, 9),
			drinksLine(editedOfferOther, nil, 10, 1),
			offerDiscountLine(editedOfferDiscount, offer.ID, nil, 50),
		}, 50)
		editOffer(t, offer, map[string]interface{}{"discount_value": 10})

		_, items, err := AdjustBillItem(bill.ID, editedOfferOther, "manager", nil, true, "spilled")
		require.NoError(t, err)
		requireDiscount(t, items, editedOfferDiscount, 45)

		// A second change starts from the kept terms, not from the new ones.
		_, items, err = AdjustBillItem(bill.ID, editedOfferDrink, "manager", intPtr(4), false, "")
		require.NoError(t, err)
		requireDiscount(t, items, editedOfferDiscount, 20)
	})

	t.Run("now targets another dish", func(t *testing.T) {
		setupOrderTestDB(t)
		biz := helperBusiness(t, 0, 0)
		offer := helperOffer(t, biz.ID, "percentage", 50)
		bill := helperBill(t, biz, []BillItem{
			drinksLine(editedOfferDrink, nil, 10, 10),
			offerDiscountLine(editedOfferDiscount, offer.ID, nil, 50),
		}, 50)
		editOffer(t, offer, map[string]interface{}{"applicable_to": "item", "target_id": "steak"})

		_, items, err := AdjustBillItem(bill.ID, editedOfferDrink, "manager", intPtr(9), false, "")
		require.NoError(t, err)
		requireDiscount(t, items, editedOfferDiscount, 45)
	})

	t.Run("amount per plate", func(t *testing.T) {
		setupOrderTestDB(t)
		biz := helperBusiness(t, 0, 0)
		offer := helperOffer(t, biz.ID, "fixed", 3)
		editOffer(t, offer, map[string]interface{}{"applicable_to": "item", "target_id": "drink"})
		bill := helperBill(t, biz, []BillItem{
			drinksLine(editedOfferDrink, nil, 10, 2),
			offerDiscountLine(editedOfferDiscount, offer.ID, nil, 6),
		}, 14)
		editOffer(t, offer, map[string]interface{}{"discount_value": 1})

		_, items, err := AdjustBillItem(bill.ID, editedOfferDrink, "manager", intPtr(3), false, "")
		require.NoError(t, err)
		requireDiscount(t, items, editedOfferDiscount, 9)
	})
}

func TestAdjustBillItemLeavesTheDiscountsOfOtherOrders(t *testing.T) {
	setupOrderTestDB(t)
	biz := helperBusiness(t, 0, 0)
	offer := helperOffer(t, biz.ID, "percentage", 50)
	first, second := uint(901), uint(902)
	bill := helperBill(t, biz, []BillItem{
		drinksLine(editedOfferDrink, &first, 10, 2),
		offerDiscountLine(editedOfferDiscount, offer.ID, &first, 10),
		drinksLine(editedOfferOther, &second, 10, 4),
		offerDiscountLine(editedOfferSecond, offer.ID, &second, 20),
	}, 30)
	editOffer(t, offer, map[string]interface{}{"discount_value": 10})

	_, items, err := AdjustBillItem(bill.ID, editedOfferDrink, "manager", intPtr(1), false, "")
	require.NoError(t, err)
	requireDiscount(t, items, editedOfferDiscount, 5)
	requireDiscount(t, items, editedOfferSecond, 20)
}
