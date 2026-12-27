package database

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// The fee (500) and tip (300) of a delivery are only in the total of its bill.
// Whatever recomputes that total has to keep them.
const testDeliveryCharges = 800

func addTestDelivery(t *testing.T, bill *Bill, orderID *uint, fee, tip int64) *DeliveryOrder {
	t.Helper()
	delivery := &DeliveryOrder{
		BusinessID: bill.BusinessID, BillID: bill.ID, OrderID: orderID,
		DeliveryNumber: fmt.Sprintf("D-%s-%d", t.Name(), bill.ID), CustomerName: "Guest", CustomerPhone: "1",
		Status: DeliveryStatusConfirmed, DeliveryFee: fee, DriverTip: tip,
	}
	require.NoError(t, db.Create(delivery).Error)
	require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).
		Update("total_amount", gorm.Expr("total_amount + ?", fee+tip)).Error)
	return delivery
}

// deliveryBill is a 40.00 delivery bill at a venue without tax, as guest
// checkout writes it: its lines name no order.
func deliveryBill(t *testing.T) (*Business, *Bill, *DeliveryOrder) {
	t.Helper()
	setupOrderTestDB(t)
	biz := helperBusiness(t, 0, 0)
	bill := helperBill(t, biz, []BillItem{
		{ID: "11111111-1111-4111-8111-111111111111", Name: "Pasta", Price: 20, Quantity: 1, Subtotal: 20, ItemType: "menu_item"},
		{ID: "22222222-2222-4222-8222-222222222222", Name: "Pizza", Price: 20, Quantity: 1, Subtotal: 20, ItemType: "menu_item"},
	}, 40)
	order := helperOrder(t, biz, bill, []OrderItem{{ID: "o1", MenuItemName: "Pasta", Price: 20, Quantity: 1, Subtotal: 20}})
	require.NoError(t, db.Model(order).Update("created_by", "guest_delivery").Error)
	return biz, bill, addTestDelivery(t, bill, &order.ID, 500, 300)
}

// sameLineIDs gives the order of deliveryBill the id of its line on the bill, as
// guest checkout does.
func sameLineIDs(t *testing.T, delivery *DeliveryOrder) {
	t.Helper()
	require.NoError(t, db.Model(&Order{}).Where("id = ?", *delivery.OrderID).
		Update("items", gorm.Expr("REPLACE(items, 'o1', ?)", "11111111-1111-4111-8111-111111111111")).Error)
}

func requireStoredTotal(t *testing.T, billID uint, want int64) Bill {
	t.Helper()
	var stored Bill
	require.NoError(t, db.First(&stored, billID).Error)
	require.Equal(t, want, stored.TotalAmount)
	return stored
}

func TestEditingDeliveryBillKeepsFeeAndTip(t *testing.T) {
	const pasta, pizza = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"

	t.Run("quantity", func(t *testing.T) {
		_, bill, _ := deliveryBill(t)
		two := 2
		_, _, err := AdjustBillItem(bill.ID, pasta, "staff", &two, false, "")
		require.NoError(t, err)
		requireStoredTotal(t, bill.ID, 6000+testDeliveryCharges)
		var event BillHistoryEvent
		require.NoError(t, db.Where("bill_id = ? AND event_type = ?", bill.ID, BillHistoryEventItemQtyUpdated).First(&event).Error)
		require.EqualValues(t, 6000+testDeliveryCharges, event.Details["total_after"])
	})
	t.Run("void, down to the last dish", func(t *testing.T) {
		_, bill, _ := deliveryBill(t)
		_, _, err := AdjustBillItem(bill.ID, pasta, "staff", nil, true, "changed mind")
		require.NoError(t, err)
		requireStoredTotal(t, bill.ID, 2000+testDeliveryCharges)
		_, _, err = AdjustBillItem(bill.ID, pizza, "staff", nil, true, "changed mind")
		require.NoError(t, err)
		requireStoredTotal(t, bill.ID, testDeliveryCharges)
	})
	t.Run("add", func(t *testing.T) {
		biz, bill, _ := deliveryBill(t)
		_, _, err := UpdateBillWithHistoryFn(bill.ID, appendItemMutation(biz, BillItem{Name: "Cola", Price: 10, Quantity: 1, Subtotal: 10}))
		require.NoError(t, err)
		requireStoredTotal(t, bill.ID, 5000+testDeliveryCharges)
	})
	t.Run("after the tax rate changed", func(t *testing.T) {
		biz, bill, _ := deliveryBill(t)
		require.NoError(t, db.Model(biz).Update("tax_rate", 10).Error)
		two := 2
		_, _, err := AdjustBillItem(bill.ID, pasta, "staff", &two, false, "")
		require.NoError(t, err)
		requireStoredTotal(t, bill.ID, 6600+testDeliveryCharges) // tax is on the food only
	})
	t.Run("with a points discount above the food left", func(t *testing.T) {
		_, bill, _ := deliveryBill(t)
		require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Updates(map[string]interface{}{
			"loyalty_discount_cents": 3000, "total_amount": 1000 + testDeliveryCharges,
		}).Error)
		_, _, err := AdjustBillItem(bill.ID, pasta, "staff", nil, true, "changed mind")
		require.NoError(t, err)
		requireStoredTotal(t, bill.ID, testDeliveryCharges)
	})
	for _, status := range []DeliveryStatus{DeliveryStatusCancelled, DeliveryStatusFailed} {
		t.Run(string(status)+" delivery charges nothing", func(t *testing.T) {
			_, bill, delivery := deliveryBill(t)
			require.NoError(t, db.Model(delivery).Update("status", status).Error)
			two := 2
			_, _, err := AdjustBillItem(bill.ID, pasta, "staff", &two, false, "")
			require.NoError(t, err)
			requireStoredTotal(t, bill.ID, 6000)
		})
	}
	t.Run("a fee already lost to an older version is not charged again", func(t *testing.T) {
		_, bill, _ := deliveryBill(t)
		require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).Update("total_amount", 4000).Error)
		two := 2
		_, _, err := AdjustBillItem(bill.ID, pasta, "staff", &two, false, "")
		require.NoError(t, err)
		requireStoredTotal(t, bill.ID, 6000)
	})
}

// Staff can send a delivery from a check that also takes other orders.
func TestOrdersOnCheckWithDeliveryKeepItsFee(t *testing.T) {
	setupOrderTestDB(t)
	biz := helperBusiness(t, 0, 0)
	bill := helperBill(t, biz, nil, 0)
	addTestDelivery(t, bill, nil, 500, 0)

	order := helperOrder(t, biz, bill, []OrderItem{{ID: "o1", MenuItemName: "Steak", Price: 20, Quantity: 1, Subtotal: 20}})
	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "staff", ""))
	requireStoredTotal(t, bill.ID, 2500)

	other := helperOrder(t, biz, bill, []OrderItem{{ID: "o2", MenuItemName: "Soup", Price: 10, Quantity: 1, Subtotal: 10}})
	require.NoError(t, UpdateOrderStatus(other.ID, OrderStatusApproved, "staff", ""))
	requireStoredTotal(t, bill.ID, 3500)

	require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "staff", "out of stock"))
	requireStoredTotal(t, bill.ID, 1500)

	// Voiding the last dish of the other order cancels it.
	stored := requireStoredTotal(t, bill.ID, 1500)
	items, err := parseBillSnapshotTx(db, bill.ID, stored.Items)
	require.NoError(t, err)
	require.Len(t, items, 1)
	_, _, change, err := AdjustBillItemWithOrderChange(bill.ID, items[0].ID, "staff", nil, true, "changed mind")
	require.NoError(t, err)
	require.True(t, change.OrderCancelled)
	require.Equal(t, BillStatusOpen, requireStoredTotal(t, bill.ID, 500).Status)
}

// Settling after a refund: a paid delivery that was called off owes nothing,
// one that is still going keeps its fee.
func TestSettlingRefundedDeliveryBill(t *testing.T) {
	settle := func(t *testing.T, bill *Bill, paid, left int64) (total int64) {
		t.Helper()
		require.NoError(t, db.Model(&Bill{}).Where("id = ?", bill.ID).
			Updates(map[string]interface{}{"paid_amount": paid, "status": BillStatusPaid}).Error)
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			var locked Bill
			if err := tx.First(&locked, bill.ID).Error; err != nil {
				return err
			}
			if _, _, err := settleBillTx(tx, &locked, left, changeRefund); err != nil {
				return err
			}
			total = locked.TotalAmount
			return nil
		}))
		return total
	}
	t.Run("live", func(t *testing.T) {
		_, bill, _ := deliveryBill(t)
		require.EqualValues(t, 4800, settle(t, bill, 4800, 1000))
	})
	t.Run("called off", func(t *testing.T) {
		_, bill, delivery := deliveryBill(t)
		sameLineIDs(t, delivery)
		require.NoError(t, db.Model(delivery).Update("status", DeliveryStatusCancelled).Error)
		require.Zero(t, settle(t, bill, 4800, 0))
	})
}

func TestMergeTableChecksKeepsDeliveryFee(t *testing.T) {
	for _, fromSource := range []bool{true, false} {
		t.Run(fmt.Sprintf("from source %v", fromSource), func(t *testing.T) {
			biz, source, target := setupFloorLoyaltyDB(t)
			srcBill, err := SeatWalkIn(SeatWalkInInput{BusinessID: biz.ID, TableID: source.ID, Actor: "host"})
			require.NoError(t, err)
			tgtBill, err := SeatWalkIn(SeatWalkInInput{BusinessID: biz.ID, TableID: target.ID, Actor: "host"})
			require.NoError(t, err)
			for _, seed := range []struct {
				bill  *Bill
				id    string
				cents int64
			}{{srcBill, "src", 2000}, {tgtBill, "tgt", 1000}} {
				insertFloorItem(t, seed.bill.ID, seed.id, seed.id, float64(seed.cents)/100, float64(seed.cents)/100, 1)
				require.NoError(t, db.Model(&Bill{}).Where("id = ?", seed.bill.ID).
					Updates(map[string]interface{}{"subtotal": seed.cents, "total_amount": seed.cents}).Error)
			}
			from := tgtBill
			if fromSource {
				from = srcBill
			}
			delivery := addTestDelivery(t, from, nil, 500, 300)

			merged, _, err := MergeTableChecks(MergeTablesInput{
				BusinessID: biz.ID, SourceTableID: source.ID, TargetTableID: target.ID, Actor: "host",
			})
			require.NoError(t, err)
			require.EqualValues(t, 3000+testDeliveryCharges, merged.TotalAmount)
			var moved DeliveryOrder
			require.NoError(t, db.First(&moved, delivery.ID).Error)
			require.Equal(t, merged.ID, moved.BillID, "paying the merged check must release the delivery")
		})
	}
}
