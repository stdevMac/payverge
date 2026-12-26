package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// paidCardBill is a settled bill of 100.00 plus tip, paid by card yesterday.
func paidCardBill(t *testing.T, businessID uint, hash string, tip int64) *Bill {
	t.Helper()
	bill := &Bill{BusinessID: businessID, Status: BillStatusOpen, Subtotal: 10000, TotalAmount: 10000}
	require.NoError(t, CreateBill(bill, []BillItem{}))
	payment, _, err := ApplyConfirmedPayment(ConfirmedPaymentInput{BillID: bill.ID, PayerAddr: "p", Amount: 10000, TipAmount: tip,
		TxHash: hash, Status: PaymentStatusConfirmed, PaymentMethod: "stripe"}, nil)
	require.NoError(t, err)
	require.NotNil(t, payment)
	require.NoError(t, db.Model(&Payment{}).Where("tx_hash = ?", hash).
		UpdateColumns(map[string]any{"confirmed_at": time.Now().AddDate(0, 0, -1), "created_at": time.Now().AddDate(0, 0, -1)}).Error)
	return bill
}

func cardPaymentID(t *testing.T, hash string) uint {
	t.Helper()
	var payment Payment
	require.NoError(t, db.Where("tx_hash = ?", hash).First(&payment).Error)
	return payment.ID
}

// Whatever way the money of a settled bill went back, the receipt and the
// guest's page name the whole sum.
func TestSettledBillRefundCentsCountsEveryWayBack(t *testing.T) {
	ledger := setupPaymentLedgerTestDB(t)
	business := createPaymentLedgerBusiness(t, ledger)
	for name, tc := range map[string]struct {
		tip  int64
		run  func(t *testing.T, bill *Bill, hash string)
		want int64
	}{
		"at the provider in part, the rest by staff": {run: func(t *testing.T, bill *Bill, hash string) {
			_, err := ApplyPluginRefundCumulative(hash, 3000)
			require.NoError(t, err)
			_, _, err = RefundBillPayment(bill.ID, cardPaymentID(t, hash), "staff", "cold")
			require.NoError(t, err)
		}, want: 10000},
		"taken back in full without a total": {tip: 500, run: func(t *testing.T, _ *Bill, hash string) {
			require.NoError(t, ReversePluginPayment(hash))
		}, want: 10000},
		"lost in a dispute": {tip: 500, run: func(t *testing.T, _ *Bill, hash string) {
			_, err := SetPluginDisputedCents(hash, 10500)
			require.NoError(t, err)
		}, want: 10000},
		"lost in part in a dispute": {run: func(t *testing.T, _ *Bill, hash string) {
			_, err := SetPluginDisputedCents(hash, 4000)
			require.NoError(t, err)
		}, want: 4000},
		"dispute won": {run: func(t *testing.T, _ *Bill, hash string) {
			_, err := SetPluginDisputedCents(hash, 10000)
			require.NoError(t, err)
			_, err = SetPluginDisputedCents(hash, 0)
			require.NoError(t, err)
		}, want: 0},
		"refunded in part, the rest disputed and won": {run: func(t *testing.T, bill *Bill, hash string) {
			_, err := SetPluginDisputedCents(hash, 6000)
			require.NoError(t, err)
			_, _, err = RefundBillPayment(bill.ID, cardPaymentID(t, hash), "staff", "cold")
			require.NoError(t, err)
			_, err = SetPluginDisputedCents(hash, 0)
			require.NoError(t, err)
		}, want: 4000},
		"at the provider in full, in steps": {tip: 500, run: func(t *testing.T, _ *Bill, hash string) {
			for _, total := range []int64{3000, 10500} {
				_, err := ApplyPluginRefundCumulative(hash, total)
				require.NoError(t, err)
			}
		}, want: 10000},
		"by staff in full": {tip: 500, run: func(t *testing.T, bill *Bill, hash string) {
			_, _, err := RefundBillPayment(bill.ID, cardPaymentID(t, hash), "staff", "cold")
			require.NoError(t, err)
		}, want: 10000},
		"reversed in part, up to all of it": {run: func(t *testing.T, _ *Bill, hash string) {
			require.NoError(t, PartialReversePluginPayment(hash, 10000))
		}, want: 10000},
		"not at all": {run: func(*testing.T, *Bill, string) {}, want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			hash := "plugin_" + name
			bill := paidCardBill(t, business.ID, hash, tc.tip)
			tc.run(t, bill, hash)
			var settled Bill
			require.NoError(t, db.First(&settled, bill.ID).Error)
			got, err := SettledBillRefundCents(db, &settled)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			require.Equal(t, settled.TotalAmount-settled.PaidAmount, got)
		})
	}
}

// Two guests paid one share online: the bill never counted the second payment.
// Closing the bill short of its total is then no refund.
func TestSettledBillRefundCentsIgnoresDoublePaidShare(t *testing.T) {
	ledger := setupPaymentLedgerTestDB(t)
	business := createPaymentLedgerBusiness(t, ledger)
	bill := &Bill{BusinessID: business.ID, Status: BillStatusClosed, Subtotal: 10000, TotalAmount: 10000, PaidAmount: 5000}
	require.NoError(t, CreateBill(bill, []BillItem{}))
	require.NoError(t, db.Create(&Payment{BillID: bill.ID, Amount: 5000, TxHash: "plugin_first", Status: PaymentStatusConfirmed}).Error)
	require.NoError(t, db.Create(&Payment{BillID: bill.ID, Amount: 5000, TxHash: "plugin_second", Status: PaymentStatusReversed}).Error)
	require.NoError(t, db.Create(&AlternativePayment{BillID: bill.ID, Amount: 5000, ParticipantAddr: "second", PaymentMethod: "stripe",
		Status: AltPaymentStatusConfirmed, ResolutionReason: SplitShareDoublePaidReason}).Error)
	got, err := SettledBillRefundCents(db, bill)
	require.NoError(t, err)
	require.Zero(t, got)
}
