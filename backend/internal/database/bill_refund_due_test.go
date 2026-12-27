package database

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// A 30.00 bill with a 12.00 and an 18.00 order.
func billOfTwoOrders(t testing.TB) (*Business, *Bill, []*Order) {
	t.Helper()
	setupOrderTestDB(t)
	biz := helperBusiness(t, 0, 0)
	bill := helperBill(t, biz, nil, 0)
	var orders []*Order
	for i, price := range []float64{12, 18} {
		order := helperOrder(t, biz, bill, []OrderItem{{ID: fmt.Sprintf("o%d", i), MenuItemName: "Dish", Price: price, Quantity: 1, Subtotal: price}})
		require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "s", ""))
		orders = append(orders, order)
	}
	return biz, bill, orders
}

func refundDue(t testing.TB, billID uint) int64 {
	t.Helper()
	var bill Bill
	require.NoError(t, db.First(&bill, billID).Error)
	due, err := BillRefundDueCents(db, &bill)
	require.NoError(t, err)
	return due
}

func TestBillRefundDueCents(t *testing.T) {
	for name, tc := range map[string]struct {
		paid   int64
		status BillStatus
		want   int64
	}{
		"paid in full":        {3000, BillStatusPaid, 1200},
		"paid in part, over":  {2000, BillStatusPartial, 200},
		"paid in part, under": {1000, BillStatusPartial, 0},
		"unpaid":              {0, BillStatusOpen, 0},
	} {
		t.Run(name, func(t *testing.T) {
			_, bill, orders := billOfTwoOrders(t)
			require.NoError(t, db.Model(bill).Updates(map[string]interface{}{"paid_amount": tc.paid, "status": tc.status}).Error)
			require.Zero(t, refundDue(t, bill.ID), "nothing is cancelled yet")
			require.NoError(t, UpdateOrderStatus(orders[0].ID, OrderStatusOrderCancelled, "s", "out"))
			require.Equal(t, tc.want, refundDue(t, bill.ID))
		})
	}

	t.Run("a called-off delivery", func(t *testing.T) {
		_, bill, delivery := deliveryBill(t)
		sameLineIDs(t, delivery)
		require.NoError(t, db.Model(bill).Updates(map[string]interface{}{"paid_amount": 4800, "status": BillStatusPaid}).Error)
		require.Zero(t, refundDue(t, bill.ID))
		require.NoError(t, db.Model(delivery).Update("status", DeliveryStatusFailed).Error)
		require.EqualValues(t, 4800, refundDue(t, bill.ID))
	})

	t.Run("a voided bill owes nothing", func(t *testing.T) {
		due, err := BillRefundDueCents(nil, &Bill{PaidAmount: 500, Status: BillStatusVoided})
		require.NoError(t, err)
		require.Zero(t, due)
	})
}

// The bill screen reads this again on every live event.
func TestBillRefundDueAccessShape(t *testing.T) {
	_, bill, _ := billOfTwoOrders(t)
	reads := func(paid int64, tableID uint) int {
		var stored Bill
		require.NoError(t, db.First(&stored, bill.ID).Error)
		stored.PaidAmount, stored.TableID = paid, tableID
		return countQueries(t, func() {
			_, err := BillRefundDueCents(db, &stored)
			require.NoError(t, err)
		})
	}
	require.Zero(t, reads(0, 0), "an unpaid bill")
	require.Equal(t, 1, reads(3000, 7), "a paid bill of a table, nothing cancelled: its orders")
	require.Equal(t, 2, reads(3000, 0), "one that may be a delivery's: its orders and the delivery")
}

func BenchmarkBillRefundDue(b *testing.B) {
	for _, name := range []string{"unpaid", "paid", "paid_with_a_cancelled_order"} {
		b.Run(name, func(b *testing.B) {
			_, bill, orders := billOfTwoOrders(b)
			if name != "unpaid" {
				require.NoError(b, db.Model(bill).Updates(map[string]interface{}{"paid_amount": 3000, "status": BillStatusPaid}).Error)
			}
			if name == "paid_with_a_cancelled_order" {
				require.NoError(b, UpdateOrderStatus(orders[0].ID, OrderStatusOrderCancelled, "s", "out"))
			}
			var stored Bill
			require.NoError(b, db.First(&stored, bill.ID).Error)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := BillRefundDueCents(db, &stored); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
