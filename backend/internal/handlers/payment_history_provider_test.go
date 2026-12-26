package handlers

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/database/dbtest"
)

// The payment history adds up to the ledger for a bill that was paid through a
// provider checkout, before and after a refund at the provider.
func TestPaymentHistoryOfAProviderPaymentAddsUpToTheLedger(t *testing.T) {
	setupHandlerTestDB(t)
	require.NoError(t, dbtest.EnsurePaymentEventsView(database.GetDB()))
	business := createTestBusiness(t)
	bill := database.Bill{BusinessID: business.ID, BillNumber: "HISTORY-1", Items: "[]", TotalAmount: 5000, Status: database.BillStatusOpen}
	require.NoError(t, database.GetDB().Create(&bill).Error)
	require.NoError(t, database.GetDB().Create(&database.AlternativePayment{
		BillID: bill.ID, ParticipantAddr: "pi_history", PaymentMethod: "stripe", Amount: 5000, BillAmountCents: 5000,
		TipAmountCents: 500, Status: database.AltPaymentStatusPending,
	}).Error)

	compare := func(want int64) {
		t.Helper()
		var rows []database.PaymentEvent
		require.NoError(t, database.PaymentEventsQuery(database.GetDB()).Where("business_id = ?", business.ID).Find(&rows).Error)
		require.Len(t, rows, 1)
		require.Equal(t, "payments", rows[0].SourceTable)
		require.Equal(t, want, rows[0].AmountCents+rows[0].TipCents)
		// Days around now: SQLite compares times as text, whatever their zone.
		events, err := database.GetRecognizedPaymentEvents(business.ID, time.Now().AddDate(0, 0, -2), time.Now().AddDate(0, 0, 2))
		require.NoError(t, err)
		var ledger int64
		for _, event := range events {
			ledger += event.AmountCents + event.TipCents
		}
		require.Equal(t, want, ledger)
	}

	_, applied, err := NewPluginHandlers(nil, nil).updateBillPaymentStatus(bill.ID, "pi_history", 5000, 500, "USD", "stripe", nil)
	require.NoError(t, err)
	require.True(t, applied)
	compare(5500)

	refunded, err := database.ApplyPluginRefundCumulative("plugin_pi_history", 2000)
	require.NoError(t, err)
	require.EqualValues(t, 2000, refunded)
	compare(3500)
}
