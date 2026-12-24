package database

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func pointsOf(t *testing.T, businessID, customerID uint) int {
	t.Helper()
	var row CustomerBusiness
	require.NoError(t, db.Where("customer_id = ? AND business_id = ?", customerID, businessID).First(&row).Error)
	return row.LoyaltyPoints
}

// Points redeemed on a bill that ends without being paid go back once, and the
// redemption leaves the bill.
func TestRedeemedPointsComeBackWhenTheBillEndsUnpaid(t *testing.T) {
	endings := map[string]func(biz *Business, table *Table, bill *Bill) error{
		"clear": func(biz *Business, table *Table, _ *Bill) error {
			_, err := ClearTable(ClearTableInput{BusinessID: biz.ID, TableID: table.ID, Actor: "s"})
			return err
		},
		"close": func(_ *Business, _ *Table, bill *Bill) error { return CloseBill(bill.ID) },
		"void": func(_ *Business, _ *Table, bill *Bill) error {
			_, err := VoidBill(bill.ID, "s", "empty")
			return err
		},
		"abandon": func(_ *Business, _ *Table, bill *Bill) error {
			// Only a bill that still owes something is abandoned.
			if err := db.Model(bill).Updates(map[string]interface{}{"subtotal": 4000, "total_amount": 3500}).Error; err != nil {
				return err
			}
			return AbandonUnpaidOpenBill(bill.ID, "s", "left")
		},
	}
	for name, end := range endings {
		t.Run(name, func(t *testing.T) {
			biz, table, _ := setupFloorLoyaltyDB(t)
			bill, err := SeatWalkIn(SeatWalkInInput{BusinessID: biz.ID, TableID: table.ID, Actor: "host"})
			require.NoError(t, err)
			customer := seedLoyaltyCustomer(t, biz.ID, 1, 500)
			setBillLoyalty(t, bill.ID, 500, 500, &customer)

			require.NoError(t, end(biz, table, bill))
			require.Equal(t, 1000, pointsOf(t, biz.ID, customer))
			var ended Bill
			require.NoError(t, db.First(&ended, bill.ID).Error)
			require.Zero(t, ended.LoyaltyPointsRedeemed)
			require.Zero(t, ended.LoyaltyDiscountCents)
			require.Nil(t, ended.LoyaltyRedeemedByCustomerID)
			require.Equal(t, ended.Subtotal, ended.TotalAmount, "the total no longer has the discount")

			require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return ReturnRedeemedPointsTx(tx, &ended) }))
			require.Equal(t, 1000, pointsOf(t, biz.ID, customer))
		})
	}
}

// 40.00 and 5.00 of food with 30.00 of points on it, then the 40.00 dish goes.
func TestPointsDiscountShrinksWithTheFood(t *testing.T) {
	setup := func(t *testing.T) (*Business, *Bill, uint, *Order) {
		setupOrderTestDB(t)
		require.NoError(t, db.AutoMigrate(&CustomerBusiness{}))
		biz := helperBusiness(t, 0, 0)
		bill := helperBill(t, biz, []BillItem{{ID: "11111111-1111-4111-8111-111111111111", Name: "Soup", Price: 5, Quantity: 1, Subtotal: 5, ItemType: "menu_item"}}, 5)
		order := helperOrder(t, biz, bill, []OrderItem{{ID: "o1", MenuItemName: "Steak", Price: 40, Quantity: 1, Subtotal: 40}})
		require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "s", ""))
		customer := seedLoyaltyCustomer(t, biz.ID, 1, 2000)
		setBillLoyalty(t, bill.ID, 3000, 3000, &customer)
		require.NoError(t, db.Model(bill).Update("total_amount", 1500).Error)
		return biz, bill, customer, order
	}
	check := func(t *testing.T, biz *Business, bill *Bill, customer uint) {
		var left Bill
		require.NoError(t, db.First(&left, bill.ID).Error)
		require.EqualValues(t, 500, left.LoyaltyDiscountCents)
		require.Equal(t, 500, left.LoyaltyPointsRedeemed)
		require.Zero(t, left.TotalAmount)
		require.Equal(t, 4500, pointsOf(t, biz.ID, customer))

		// The points paid for the soup, so the bill is closed, not voided.
		require.NoError(t, CloseBill(bill.ID))
		require.NoError(t, db.First(&left, bill.ID).Error)
		require.Equal(t, BillStatusClosed, left.Status)
		require.Equal(t, 4500, pointsOf(t, biz.ID, customer))
	}
	t.Run("line voided", func(t *testing.T) {
		biz, bill, customer, order := setup(t)
		var line BillItem
		require.NoError(t, db.Where("order_id = ?", order.ID).First(&line).Error)
		_, _, err := AdjustBillItem(bill.ID, line.ID, "s", nil, true, "mistake")
		require.NoError(t, err)
		check(t, biz, bill, customer)
	})
	t.Run("order cancelled", func(t *testing.T) {
		biz, bill, customer, order := setup(t)
		require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "s", "out"))
		check(t, biz, bill, customer)
	})
}
