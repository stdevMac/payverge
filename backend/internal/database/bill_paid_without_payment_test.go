package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// A bill whose total falls to what is collected gets the same end as one that a
// payment completes.
func TestBillPaidWithoutPaymentRunsThePaidSteps(t *testing.T) {
	setup := func(t *testing.T, paid int64) (*Business, *Bill, *Order, *int) {
		setupOrderTestDB(t)
		require.NoError(t, db.AutoMigrate(&BillSplitShare{}, &AlternativePayment{}))
		biz := helperBusiness(t, 20, 0)
		bill := helperBill(t, biz, nil, 0)
		for _, price := range []float64{100, 5} {
			order := helperOrder(t, biz, bill, []OrderItem{{ID: "o1", MenuItemName: "Dish", Price: price, Quantity: 1, Subtotal: price}})
			if price == 100 {
				require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "s", ""))
				continue
			}
			require.NoError(t, db.Model(bill).Updates(map[string]interface{}{"paid_amount": paid, "status": BillStatusPartial}).Error)
			require.NoError(t, db.Create(&BillSplitShare{BillID: bill.ID, Status: BillSplitShareStatusHeld, AmountCents: 100}).Error)
			require.NoError(t, db.Create(&AlternativePayment{BillID: bill.ID, ParticipantAddr: "g", Amount: 100,
				PaymentMethod: PaymentMethodCash, Status: AltPaymentStatusPending}).Error)
			calls := 0
			SetBillPaidInTxHook(func(_ *gorm.DB, b *Bill, _, _ *uint) error {
				calls++
				require.NotNil(t, b.ClosedAt)
				require.Equal(t, paid, b.PaidAmount)
				return nil
			})
			t.Cleanup(func() { SetBillPaidInTxHook(nil) })
			return biz, bill, order, &calls
		}
		return nil, nil, nil, nil
	}
	check := func(t *testing.T, bill *Bill, calls *int) {
		var paid Bill
		require.NoError(t, db.First(&paid, bill.ID).Error)
		require.Equal(t, BillStatusPaid, paid.Status)
		require.NotNil(t, paid.ClosedAt)
		require.NotNil(t, paid.SettledAt)
		require.WithinDuration(t, *paid.ClosedAt, *paid.SettledAt, time.Second)
		require.Equal(t, 1, *calls)
		var share BillSplitShare
		require.NoError(t, db.Where("bill_id = ?", bill.ID).First(&share).Error)
		require.Equal(t, BillSplitShareStatusReleased, share.Status)
		var request AlternativePayment
		require.NoError(t, db.Where("bill_id = ?", bill.ID).First(&request).Error)
		require.Equal(t, AltPaymentStatusExpired, request.Status)
	}
	t.Run("unpaid order cancelled", func(t *testing.T) {
		_, bill, order, calls := setup(t, 12000)
		require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "s", ""))
		require.Zero(t, *calls)
		require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusOrderCancelled, "s", "out"))
		check(t, bill, calls)
	})
	t.Run("approved after the tax was lowered", func(t *testing.T) {
		biz, bill, order, calls := setup(t, 11500)
		require.NoError(t, db.Model(biz).Update("tax_rate", 0).Error)
		require.NoError(t, UpdateOrderStatus(order.ID, OrderStatusApproved, "s", ""))
		check(t, bill, calls)
	})
}

// A merge ends the source bill, so nobody can pay the requests and shares on it.
func TestMergeTableChecksReleasesWhatGuestsReservedOnTheSource(t *testing.T) {
	biz, source, target := setupFloorLoyaltyDB(t)
	require.NoError(t, db.AutoMigrate(&BillSplitShare{}, &AlternativePayment{}))
	bills := map[string]*Bill{}
	for name, table := range map[string]*Table{"source": source, "target": target} {
		bill, err := SeatWalkIn(SeatWalkInInput{BusinessID: biz.ID, TableID: table.ID, Actor: "host"})
		require.NoError(t, err)
		insertFloorItem(t, bill.ID, name, "Dish", 20, 20, 1)
		require.NoError(t, db.Create(&BillSplitShare{BillID: bill.ID, Status: BillSplitShareStatusHeld, AmountCents: 500}).Error)
		require.NoError(t, db.Create(&AlternativePayment{BillID: bill.ID, ParticipantAddr: "g", Amount: 500,
			PaymentMethod: PaymentMethodCash, Status: AltPaymentStatusPending}).Error)
		bills[name] = bill
	}
	_, _, err := MergeTableChecks(MergeTablesInput{BusinessID: biz.ID, SourceTableID: source.ID, TargetTableID: target.ID, Actor: "host"})
	require.NoError(t, err)
	for name, want := range map[string][2]string{
		"source": {string(BillSplitShareStatusReleased), string(AltPaymentStatusExpired)},
		"target": {string(BillSplitShareStatusHeld), string(AltPaymentStatusPending)},
	} {
		var share BillSplitShare
		require.NoError(t, db.Where("bill_id = ?", bills[name].ID).First(&share).Error)
		var request AlternativePayment
		require.NoError(t, db.Where("bill_id = ?", bills[name].ID).First(&request).Error)
		require.Equal(t, want, [2]string{string(share.Status), string(request.Status)}, name)
	}
}
