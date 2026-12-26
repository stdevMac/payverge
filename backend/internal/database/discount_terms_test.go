package database

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdjustBillItemUsesTheStoredTermsOfAnOffer(t *testing.T) {
	dish := func(id string, price float64) BillItem {
		return BillItem{ID: id, MenuItemID: id, Name: id, Price: price, Quantity: 1, Subtotal: price, ItemType: "menu_item"}
	}
	for _, tc := range []struct {
		name  string
		terms DiscountTerms
		given float64
		edit  map[string]interface{}
		want  float64
	}{
		{"50 off the check stays 50", DiscountTerms{DiscountType: "fixed", DiscountValue: 50, ApplicableTo: "all"}, 50,
			map[string]interface{}{"discount_value": 20}, 50},
		{"half off, edited to 50 off, gives half", DiscountTerms{DiscountType: "percentage", DiscountValue: 50, ApplicableTo: "all"}, 100,
			map[string]interface{}{"discount_type": "fixed", "discount_value": 100}, 50},
		{"on one dish, moved to another", DiscountTerms{DiscountType: "percentage", DiscountValue: 10, ApplicableTo: "item", TargetID: editedOfferDrink}, 10,
			map[string]interface{}{"applicable_to": "item", "target_id": editedOfferOther}, 10},
	} {
		for _, deleted := range []bool{false, true} {
			t.Run(tc.name, func(t *testing.T) {
				setupOrderTestDB(t)
				biz := helperBusiness(t, 0, 0)
				offer := helperOffer(t, biz.ID, tc.terms.DiscountType, tc.terms.DiscountValue)
				discount := offerDiscountLine(editedOfferDiscount, offer.ID, nil, tc.given)
				discount.DiscountTerms = &tc.terms
				bill := helperBill(t, biz, []BillItem{dish(editedOfferDrink, 100), dish(editedOfferOther, 100), discount}, 200-tc.given)
				editOffer(t, offer, tc.edit)
				if deleted {
					require.NoError(t, db.Delete(offer).Error)
				}

				_, items, err := AdjustBillItem(bill.ID, editedOfferOther, "manager", nil, true, "spilled")
				require.NoError(t, err)
				requireDiscount(t, items, editedOfferDiscount, tc.want)
				require.Equal(t, tc.terms, *findBillItem(items, editedOfferDiscount).DiscountTerms, "kept for the next change")
			})
		}
	}
}

// 50% of 100 edited to 50 off gives the same 50, so the edit cannot be noticed
// from the amount.
func TestStoredTermsBeatAnEditThatGivesTheSameAmount(t *testing.T) {
	setupOrderTestDB(t)
	biz := helperBusiness(t, 0, 0)
	offer := helperOffer(t, biz.ID, "percentage", 50)
	discount := offerDiscountLine(editedOfferDiscount, offer.ID, nil, 50)
	discount.DiscountTerms = TermsOfOffer(*offer)
	bill := helperBill(t, biz, []BillItem{drinksLine(editedOfferDrink, nil, 50, 2), discount}, 50)
	editOffer(t, offer, map[string]interface{}{"discount_type": "fixed", "discount_value": 50})

	updated, items, err := AdjustBillItem(bill.ID, editedOfferDrink, "manager", intPtr(1), false, "")
	require.NoError(t, err)
	requireDiscount(t, items, editedOfferDiscount, 25)
	require.Equal(t, int64(2500), updated.TotalAmount)
}

func TestKeepStoredDiscountTerms(t *testing.T) {
	stored := []BillItem{{ID: "d", ItemType: "discount", DiscountTerms: &DiscountTerms{DiscountType: "percentage", DiscountValue: 10}}}
	made := &DiscountTerms{DiscountType: "percentage", DiscountValue: 100}
	items := []BillItem{
		{ID: "d", ItemType: "discount", DiscountTerms: made},
		{ID: "new", ItemType: "discount", DiscountTerms: made},
		{ID: "d", ItemType: "menu_item"},
	}
	KeepStoredDiscountTerms(items, stored)
	require.Equal(t, 10.0, items[0].DiscountTerms.DiscountValue)
	require.Nil(t, items[1].DiscountTerms)
	require.Nil(t, items[2].DiscountTerms)
}

// The terms follow the discount from the order to its bill, and from a staff
// bill to the order made from it.
func TestDiscountTermsFollowTheOrder(t *testing.T) {
	setupOrderTestDB(t)
	biz := helperBusiness(t, 0, 0)
	bill := &Bill{BusinessID: biz.ID, Status: BillStatusOpen}
	require.NoError(t, CreateBill(bill, nil))
	order := &Order{BillID: bill.ID, BusinessID: biz.ID, OrderNumber: "T-1", Status: OrderStatusPending,
		Items: `[{"id":"` + editedOfferDrink + `","menu_item_name":"Drink","price":10,"quantity":1,"subtotal":10},
			{"id":"` + editedOfferDiscount + `","item_type":"discount","menu_item_name":"Promo","price":-1,"quantity":1,"subtotal":-1,"source_offer_id":7,
			 "discount_terms":{"discount_type":"percentage","discount_value":10,"applicable_to":"all"}}]`}
	require.NoError(t, db.Create(order).Error)
	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "s", ""))
	var line BillItem
	require.NoError(t, db.Where("bill_id = ? AND item_type = ?", bill.ID, "discount").First(&line).Error)
	require.Equal(t, &DiscountTerms{DiscountType: "percentage", DiscountValue: 10, ApplicableTo: "all"}, line.DiscountTerms)

	line.OrderID = nil
	drink := drinksLine(editedOfferDrink, nil, 10, 1)
	out, _, _ := claimBillLines([]OrderItem{{MenuItemID: "drink", MenuItemName: "Drink", ItemType: "menu_item", Price: 10, Quantity: 1, Subtotal: 10}}, []BillItem{drink, line})
	require.Len(t, out, 2)
	require.Equal(t, line.DiscountTerms, out[1].DiscountTerms)
}
