package database

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func paymentHistory(t *testing.T, billID uint) []BillHistoryEvent {
	t.Helper()
	var events []BillHistoryEvent
	require.NoError(t, db.Where("bill_id = ? AND event_type = ?", billID, "payment.recorded").Find(&events).Error)
	return events
}

func TestCreateConfirmedAlternativePayment_NamesWhoTookIt(t *testing.T) {
	setupPaymentLedgerTestDB(t)
	biz := &Business{Name: "Drawer", IsActive: true}
	require.NoError(t, db.Create(biz).Error)
	bill := &Bill{BusinessID: biz.ID, BillNumber: "HIST-1", Status: BillStatusOpen, Items: "[]", TotalAmount: 30000}
	require.NoError(t, db.Create(bill).Error)

	take := func(key string, cents int64) error {
		_, _, err := CreateConfirmedAlternativePayment(&AlternativePayment{
			BillID: bill.ID, ParticipantAddr: "counter", Amount: cents, TipAmountCents: 250,
			PaymentMethod: PaymentMethodCash, ConfirmedBy: "staff:Ana Waiter", IdempotencyKey: key,
		}, nil)
		return err
	}
	require.NoError(t, take("one", 20000))
	require.NoError(t, take("one", 20000), "a repeated request")
	require.Error(t, take("two", 20000), "more than what is left")

	events := paymentHistory(t, bill.ID)
	require.Len(t, events, 1, "one event for one payment")
	require.Equal(t, "staff:Ana Waiter", events[0].Actor)
	require.Equal(t, biz.ID, events[0].BusinessID)
	require.Equal(t, "cash", events[0].Details["payment_method"])
	require.EqualValues(t, 200, events[0].Details["amount"])
	require.EqualValues(t, 2.5, events[0].Details["tip_amount"])
}

func TestConfirmPendingAlternativePayment_NamesWhoConfirmedIt(t *testing.T) {
	_, bill := setupPendingAlternativePaymentResolutionTest(t)
	payment := AlternativePayment{
		BillID: bill.ID, ParticipantAddr: "guest", Amount: 1000,
		PaymentMethod: PaymentMethodCard, Status: AltPaymentStatusPending,
	}
	require.NoError(t, db.Create(&payment).Error)

	_, _, err := ConfirmPendingAlternativePayment(bill.ID, payment.ID, "ana@resto.test", nil)
	require.NoError(t, err)
	_, _, err = ConfirmPendingAlternativePayment(bill.ID, payment.ID, "bob@resto.test", nil)
	require.ErrorIs(t, err, ErrAlternativePaymentAlreadyConfirmed)

	events := paymentHistory(t, bill.ID)
	require.Len(t, events, 1)
	require.Equal(t, "ana@resto.test", events[0].Actor)
	require.Equal(t, "card", events[0].Details["payment_method"])
}
