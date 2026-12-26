package services

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A USDC quote lives longer than the payment window. The sweep must not cancel
// the order while a transfer for one may still arrive.
func TestExpire_WaitsForOpenCryptoQuote(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	require.NoError(t, svc.db.AutoMigrate(&database.CryptoPaymentQuote{}))
	bill, _, delivery := seedExpiredUnpaidPrepayAccept(t, svc, businessID)
	now := time.Now().UTC()
	quote := database.CryptoPaymentQuote{BillID: bill.ID, BusinessID: businessID, ChainID: 8453,
		SettlementAddress: "0x1111111111111111111111111111111111111111", PaymentMethod: "usdc_payment",
		BaseMicrounits: 1, OffsetMicrounits: 1, ExactMicrounits: 2, Status: database.CryptoPaymentQuoteStatusActive,
		IssuedAt: now.Add(-10 * time.Minute), ExpiresAt: now.Add(20 * time.Minute)}
	require.NoError(t, svc.db.Create(&quote).Error)

	sweep := func(status database.CryptoPaymentQuoteStatus, expiresAt time.Time) database.DeliveryStatus {
		t.Helper()
		require.NoError(t, svc.db.Model(&quote).UpdateColumns(map[string]any{"status": status, "expires_at": expiresAt}).Error)
		require.NoError(t, svc.ExpireUnpaidDeliveries())
		var stored database.DeliveryOrder
		require.NoError(t, svc.db.First(&stored, delivery.ID).Error)
		return stored.Status
	}
	grace := database.CryptoQuoteLateTransferGrace
	require.Equal(t, database.DeliveryStatusConfirmed, sweep(database.CryptoPaymentQuoteStatusActive, now.Add(20*time.Minute)))
	require.Equal(t, database.DeliveryStatusConfirmed, sweep(database.CryptoPaymentQuoteStatusActive, now.Add(-grace/2)))
	require.Equal(t, database.DeliveryStatusConfirmed, sweep(database.CryptoPaymentQuoteStatusExpired, now.Add(-grace/2)),
		"a quote swept to expired still settles a transfer mined in the grace")

	// A payment that did arrive is still reconciled while the quote is open.
	require.NoError(t, svc.db.Model(&bill).UpdateColumn("paid_amount", 1700).Error)
	advanced, err := svc.ReconcilePaidDeliveries(0)
	require.NoError(t, err)
	require.Equal(t, 1, advanced)
}

func TestExpire_CancelsOnceCryptoQuoteCannotSettle(t *testing.T) {
	for name, set := range map[string]map[string]any{
		"past the grace and the report": {"expires_at": time.Now().UTC().Add(-database.CryptoQuoteLateTransferGrace - 4*time.Minute)},
		"used":                          {"status": database.CryptoPaymentQuoteStatusConsumed},
		"another bill":                  {"bill_id": 999999},
	} {
		t.Run(name, func(t *testing.T) {
			svc, businessID := newDeliveryTestService(t)
			require.NoError(t, svc.db.AutoMigrate(&database.CryptoPaymentQuote{}))
			bill, _, delivery := seedExpiredUnpaidPrepayAccept(t, svc, businessID)
			quote := database.CryptoPaymentQuote{BillID: bill.ID, BusinessID: businessID, ChainID: 8453,
				PaymentMethod: "usdc_payment", ExactMicrounits: 2, Status: database.CryptoPaymentQuoteStatusActive,
				ExpiresAt: time.Now().UTC().Add(20 * time.Minute)}
			require.NoError(t, svc.db.Create(&quote).Error)
			require.NoError(t, svc.db.Model(&quote).UpdateColumns(set).Error)
			require.NoError(t, svc.ExpireUnpaidDeliveries())
			var stored database.DeliveryOrder
			require.NoError(t, svc.db.First(&stored, delivery.ID).Error)
			require.Equal(t, database.DeliveryStatusCancelled, stored.Status)
		})
	}
}

// Staff cannot call off a delivery whose USDC may be on its way, since it could
// not be recorded any more. A quote whose wallet nobody opened does not stop them.
func TestStaffCancelWaitsForAnOpenedUSDCPayment(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	require.NoError(t, svc.db.AutoMigrate(&database.CryptoPaymentQuote{}, &database.BillHistoryEvent{}))
	bill, _, delivery := seedExpiredUnpaidPrepayAccept(t, svc, businessID)
	now, cents := time.Now().UTC(), int64(1700)
	quote := database.CryptoPaymentQuote{BillID: bill.ID, BusinessID: businessID, ChainID: 8453, BillCents: &cents, SubmittedAt: &now,
		PaymentMethod: "usdc_payment", ExactMicrounits: 2, Status: database.CryptoPaymentQuoteStatusActive,
		ExpiresAt: now.Add(20 * time.Minute)}
	require.NoError(t, svc.db.Create(&quote).Error)
	status := func() database.DeliveryStatus {
		var stored database.DeliveryOrder
		require.NoError(t, svc.db.First(&stored, delivery.ID).Error)
		return stored.Status
	}

	require.ErrorIs(t, svc.CancelDeliveryOrder(delivery.ID, "closed early", "staff:1"), database.ErrOnlineCheckoutInProgress)
	require.Equal(t, database.DeliveryStatusConfirmed, status())
	require.NoError(t, svc.db.Model(&quote).Update("submitted_at", nil).Error)
	require.NoError(t, svc.CancelDeliveryOrder(delivery.ID, "closed early", "staff:1"))
	require.Equal(t, database.DeliveryStatusCancelled, status())
}

// "Nothing was charged" may only be said to a guest who paid nothing.
func TestExpiredEmailStatesWhatTheGuestPaid(t *testing.T) {
	for _, tc := range []struct {
		locale string
		paid   int64
		table  uint
		want   string
		never  []string
	}{
		{"en", 0, 0, "Nothing was charged", []string{"We received"}},
		{"en", 50000, 0, "We received JPY 500 from you", []string{"Nothing was charged"}},
		{"es", 0, 0, "No se realizó ningún cargo", []string{"Recibimos"}},
		{"es", 50000, 0, "Recibimos JPY 500", []string{"ningún cargo"}},
		// The payments of a table's check are not the delivery guest's money.
		{"en", 50000, 7, "cancelled", []string{"We received", "Nothing was charged"}},
		{"en", 0, 7, "Nothing was charged", []string{"We received"}},
	} {
		db := setupHospitalityServiceTestDB(t)
		mails := &mockNotificationDispatcher{}
		svc := NewDeliveryService(db, newTestNotificationManager(mails))
		business := createTestHospitalityBusiness(t, db, "expired-mail")
		require.NoError(t, db.Model(business).UpdateColumn("default_currency", "JPY").Error)
		bill, order, delivery := seedDeliveryTripleWithEmail(t, svc, business.ID, 170000)
		_, err := svc.AcceptDeliveryByOrder(business.ID, order.ID, "staff:1", database.DeliveryPaymentOnline)
		require.NoError(t, err)
		require.NoError(t, db.Model(&delivery).UpdateColumns(map[string]any{
			"payment_expires_at": time.Now().UTC().Add(-time.Minute), "customer_locale": tc.locale}).Error)
		require.NoError(t, db.Model(&bill).UpdateColumns(map[string]any{"paid_amount": tc.paid, "table_id": tc.table}).Error)

		require.NoError(t, svc.ExpireUnpaidDeliveries())
		body := mails.notifications[len(mails.notifications)-1].Description
		require.Contains(t, body, tc.want)
		for _, never := range tc.never {
			require.False(t, strings.Contains(body, never), body)
		}
	}
}
