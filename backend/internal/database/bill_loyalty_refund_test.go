package database

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// loyaltyRefundSetup is a paid bill of 100.00 whose guest earned 100 points and
// had 50 points and 40.00 of spending before it. Silver starts at 100.00.
func loyaltyRefundSetup(t *testing.T) (*Bill, *Payment, *CustomerBusiness) {
	t.Helper()
	setupReversalTestDB(t)
	require.NoError(t, db.AutoMigrate(&PaymentAdjustment{}, &CustomerBusiness{}, &CustomerVisit{}, &LoyaltyProgram{}, &LoyaltyTier{}, &Order{}))
	biz := helperBusiness(t, 0, 0)
	program := LoyaltyProgram{BusinessID: biz.ID, Enabled: true, PointsPerDollar: 1}
	require.NoError(t, db.Create(&program).Error)
	require.NoError(t, db.Create(&[]LoyaltyTier{
		{LoyaltyProgramID: program.ID, Name: "Bronze"},
		{LoyaltyProgramID: program.ID, Name: "Silver", MinLifetimeSpentCents: 10000, SortOrder: 1},
	}).Error)
	guest := &CustomerBusiness{CustomerID: 7, BusinessID: biz.ID, LoyaltyPoints: 150, TotalSpent: 140, VisitCount: 3, LoyaltyTier: "Silver", IsActive: true}
	require.NoError(t, db.Create(guest).Error)
	bill := helperBill(t, biz, nil, 100)
	require.NoError(t, db.Model(bill).Updates(map[string]interface{}{"paid_amount": 10000, "status": BillStatusPaid, "crm_customer_id": 7}).Error)
	require.NoError(t, db.Create(&CustomerVisit{CustomerBusinessID: guest.ID, BillID: &bill.ID, AmountSpent: 100, PointsEarned: 100}).Error)
	return bill, helperPayment(t, bill, 100, 0, "plugin_loyalty", PaymentStatusConfirmed), guest
}

func requireGuest(t *testing.T, id uint, points int, spent float64, visits int, tier string) {
	t.Helper()
	var guest CustomerBusiness
	require.NoError(t, db.First(&guest, id).Error)
	require.Equal(t, points, guest.LoyaltyPoints, "points")
	require.InDelta(t, spent, guest.TotalSpent, 0.001, "spent")
	require.Equal(t, visits, guest.VisitCount, "visits")
	require.Equal(t, tier, guest.LoyaltyTier, "tier")
}

func TestRefundTakesBackWhatTheVisitEarned(t *testing.T) {
	t.Run("in full by staff", func(t *testing.T) {
		bill, payment, guest := loyaltyRefundSetup(t)
		_, _, err := RefundBillPayment(bill.ID, payment.ID, "staff:1", "cold food")
		require.NoError(t, err)
		requireGuest(t, guest.ID, 50, 40, 2, "Bronze")
	})
	t.Run("in steps by the provider", func(t *testing.T) {
		_, payment, guest := loyaltyRefundSetup(t)
		for range 2 { // the provider repeats itself
			_, err := ApplyPluginRefundCumulative(payment.TxHash, 5000)
			require.NoError(t, err)
			requireGuest(t, guest.ID, 100, 90, 3, "Bronze")
		}
		_, err := ApplyPluginRefundCumulative(payment.TxHash, 10000)
		require.NoError(t, err)
		requireGuest(t, guest.ID, 50, 40, 2, "Bronze")
	})
	t.Run("a dispute that is won gives it back", func(t *testing.T) {
		_, payment, guest := loyaltyRefundSetup(t)
		_, err := SetPluginDisputedCents(payment.TxHash, 10000)
		require.NoError(t, err)
		requireGuest(t, guest.ID, 50, 40, 2, "Bronze")
		_, err = SetPluginDisputedCents(payment.TxHash, 0)
		require.NoError(t, err)
		requireGuest(t, guest.ID, 150, 140, 3, "Silver")
	})
	t.Run("points already spent stay spent", func(t *testing.T) {
		_, payment, guest := loyaltyRefundSetup(t)
		require.NoError(t, db.Model(guest).Update("loyalty_points", 30).Error)
		_, err := SetPluginDisputedCents(payment.TxHash, 10000)
		require.NoError(t, err)
		requireGuest(t, guest.ID, 0, 40, 2, "Bronze")
		_, err = SetPluginDisputedCents(payment.TxHash, 0)
		require.NoError(t, err)
		requireGuest(t, guest.ID, 30, 140, 3, "Silver") // only what was taken comes back
	})
	t.Run("a refund from before the upgrade is not taken", func(t *testing.T) {
		bill, payment, guest := loyaltyRefundSetup(t)
		require.NoError(t, db.Model(bill).Update("paid_amount", 6000).Error)
		require.NoError(t, db.Model(payment).Updates(map[string]interface{}{"amount": 6000, "provider_refunded_cents": 4000}).Error)
		require.NoError(t, db.Model(&CustomerVisit{}).Where("bill_id = ?", bill.ID).Update("refund_baseline_cents", 4000).Error)
		_, err := ApplyPluginRefundCumulative(payment.TxHash, 5000)
		require.NoError(t, err)
		requireGuest(t, guest.ID, 140, 130, 3, "Silver")
	})
}

// Points used on a bill come back when nothing is left paid on it.
func TestRefundInFullGivesBackTheUsedPoints(t *testing.T) {
	setup := func(t *testing.T) (*Bill, *Payment, *CustomerBusiness) {
		bill, payment, guest := loyaltyRefundSetup(t)
		require.NoError(t, db.Model(bill).Updates(map[string]interface{}{
			"crm_customer_id": nil, "subtotal": 12000, "loyalty_discount_cents": 2000,
			"loyalty_points_redeemed": 200, "loyalty_redeemed_by_customer_id": 7,
		}).Error)
		return bill, payment, guest
	}
	events := func(t *testing.T, bill *Bill, kind string) (n int64) {
		require.NoError(t, db.Model(&BillHistoryEvent{}).Where("bill_id = ? AND event_type = ?", bill.ID, kind).Count(&n).Error)
		return n
	}
	t.Run("not after half, once after all", func(t *testing.T) {
		bill, payment, guest := setup(t)
		_, err := ApplyPluginRefundCumulative(payment.TxHash, 5000)
		require.NoError(t, err)
		requireGuest(t, guest.ID, 150, 140, 3, "Silver")
		for range 2 {
			_, err = ApplyPluginRefundCumulative(payment.TxHash, 10000)
			require.NoError(t, err)
			requireGuest(t, guest.ID, 350, 140, 3, "Silver")
		}
		require.EqualValues(t, 1, events(t, bill, BillHistoryEventPointsReturned))
		var refunded Bill
		require.NoError(t, db.First(&refunded, bill.ID).Error)
		require.EqualValues(t, 200, refunded.LoyaltyPointsReturned)
		require.Equal(t, 200, refunded.LoyaltyPointsRedeemed)
		require.EqualValues(t, 10000, refunded.TotalAmount, "the receipt stays as it was paid")

		require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return ReturnRedeemedPointsTx(tx, &refunded) }))
		requireGuest(t, guest.ID, 350, 140, 3, "Silver")
	})
	t.Run("used again when the dispute is won", func(t *testing.T) {
		bill, payment, guest := setup(t)
		_, err := SetPluginDisputedCents(payment.TxHash, 10000)
		require.NoError(t, err)
		requireGuest(t, guest.ID, 350, 140, 3, "Silver")
		_, err = SetPluginDisputedCents(payment.TxHash, 0)
		require.NoError(t, err)
		requireGuest(t, guest.ID, 150, 140, 3, "Silver")
		require.EqualValues(t, 1, events(t, bill, BillHistoryEventPointsRetaken))
	})
	t.Run("a payment undone on an open bill keeps the discount", func(t *testing.T) {
		bill, payment, guest := setup(t)
		require.NoError(t, UndoPluginPayment(payment.TxHash))
		requireGuest(t, guest.ID, 150, 140, 3, "Silver")
		require.Zero(t, events(t, bill, BillHistoryEventPointsReturned))
	})
}
