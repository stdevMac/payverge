package database

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Staff bills have lines without an order. After a merge, an offer still covers
// only the dishes of the bill it was given on.
func TestMergedBillKeepsEachOfferOnItsOwnDishes(t *testing.T) {
	line := func(name string, price float64) BillItem {
		return BillItem{ID: uuid.NewString(), MenuItemID: name, Name: name, ItemType: "menu_item", Price: price, Quantity: 1, Subtotal: price}
	}
	discount := func(offer *Offer, amount float64) BillItem {
		return BillItem{ID: uuid.NewString(), Name: offer.Name, ItemType: "discount", SourceOfferID: &offer.ID, Price: -amount, Quantity: 1, Subtotal: -amount}
	}
	two := 2
	for _, tc := range []struct {
		name            string
		kind            string
		value           float64
		steak, salad    float64 // discount on each bill, 0 is no offer
		change          string
		quantity        *int
		wantTotal       int64
		wantOfferCounts int
	}{
		{"offer on both, more of the target", "percentage", 10, 10, 5, "Salad", &two, 20000 - 1000 - 1000, 2},
		{"offer on both, more of the source", "percentage", 10, 10, 5, "Steak", &two, 25000 - 2000 - 500, 2},
		{"offer on both, a dish removed", "percentage", 10, 10, 5, "Salad", nil, 10000 - 1000, 1},
		{"offer on the source only", "percentage", 10, 10, 0, "Steak", &two, 25000 - 2000, 1},
		{"offer on the target only", "percentage", 10, 0, 5, "Steak", &two, 25000 - 500, 1},
		{"fixed offer on the target only, its dish removed", "fixed", 5, 0, 5, "Salad", nil, 10000, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			biz, source, target := setupFloorLoyaltyDB(t)
			require.NoError(t, db.AutoMigrate(&Offer{}))
			offer := &Offer{BusinessID: biz.ID, Name: "Promo", DiscountType: tc.kind, DiscountValue: tc.value, ApplicableTo: "all", IsActive: true}
			require.NoError(t, db.Create(offer).Error)
			open := func(table *Table, dish BillItem, off float64) {
				items := []BillItem{dish}
				if off > 0 {
					items = append(items, discount(offer, off))
				}
				bill := &Bill{BusinessID: biz.ID, TableID: table.ID, BillNumber: "B-" + dish.Name, Status: BillStatusOpen}
				applyBillTotals(bill, items, biz)
				require.NoError(t, CreateBill(bill, items))
			}
			require.NoError(t, db.First(biz, biz.ID).Error)
			open(source, line("Steak", 100), tc.steak)
			open(target, line("Salad", 50), tc.salad)

			merged, _, err := MergeTableChecks(MergeTablesInput{BusinessID: biz.ID, SourceTableID: source.ID, TargetTableID: target.ID, Actor: "host"})
			require.NoError(t, err)
			items, err := billItemsForBillSnapshot(merged.ID, merged.Items)
			require.NoError(t, err)
			for _, item := range items {
				if item.Name == tc.change {
					reason := ""
					if tc.quantity == nil {
						reason = "wrong dish"
					}
					merged, items, err = AdjustBillItem(merged.ID, item.ID, "s", tc.quantity, tc.quantity == nil, reason)
					require.NoError(t, err)
					break
				}
			}
			require.Equal(t, tc.wantTotal, merged.TotalAmount)
			offers := 0
			for _, item := range items {
				if item.ItemType == "discount" {
					offers++
				}
			}
			require.Equal(t, tc.wantOfferCounts, offers)
		})
	}
}

// Three tables pushed together: the lines keep the bill they came from.
func TestMergedTwiceKeepsOffersApart(t *testing.T) {
	biz, first, second := setupFloorLoyaltyDB(t)
	require.NoError(t, db.AutoMigrate(&Offer{}))
	third := &Table{BusinessID: biz.ID, TableCode: "T3-" + t.Name(), Name: "Table 3", Capacity: 4, IsActive: true}
	require.NoError(t, db.Create(third).Error)
	require.NoError(t, db.First(biz, biz.ID).Error)
	offer := &Offer{BusinessID: biz.ID, Name: "Promo", DiscountType: "percentage", DiscountValue: 10, ApplicableTo: "all", IsActive: true}
	require.NoError(t, db.Create(offer).Error)
	var dish string
	for i, table := range []*Table{first, second, third} {
		items := []BillItem{
			{ID: uuid.NewString(), MenuItemID: "d", Name: "Dish", ItemType: "menu_item", Price: 100, Quantity: 1, Subtotal: 100},
			{ID: uuid.NewString(), Name: "Promo", ItemType: "discount", SourceOfferID: &offer.ID, Price: -10, Quantity: 1, Subtotal: -10},
		}
		if i == 0 {
			dish = items[0].ID
		}
		bill := &Bill{BusinessID: biz.ID, TableID: table.ID, BillNumber: table.Name, Status: BillStatusOpen}
		applyBillTotals(bill, items, biz)
		require.NoError(t, CreateBill(bill, items))
	}
	for _, pair := range [][2]uint{{first.ID, second.ID}, {second.ID, third.ID}} {
		_, _, err := MergeTableChecks(MergeTablesInput{BusinessID: biz.ID, SourceTableID: pair[0], TargetTableID: pair[1], Actor: "host"})
		require.NoError(t, err)
	}
	var merged Bill
	require.NoError(t, db.Where("table_id = ? AND status = ?", third.ID, BillStatusOpen).First(&merged).Error)
	require.Equal(t, int64(27000), merged.TotalAmount)
	three := 3
	updated, _, err := AdjustBillItem(merged.ID, dish, "s", &three, false, "")
	require.NoError(t, err)
	require.Equal(t, int64(50000-3000-2000), updated.TotalAmount)
}
