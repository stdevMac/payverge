package handlers

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/fiscal"
)

// trackSplitPayment opens a checkout for a share under paymentID.
func trackSplitPayment(t testing.TB, billID, shareID uint, paymentID string) {
	t.Helper()
	require.NoError(t, database.GetDB().Create(&database.AlternativePayment{
		BillID: billID, ParticipantAddr: paymentID, ParticipantName: pluginTrackerParticipantName("mercadopago", &shareID),
		Amount: 1000, BillAmountCents: 1000, PaymentMethod: "mercadopago", Status: database.AltPaymentStatusPending,
	}).Error)
}

// Two guests pay one share and the second payment would fill the bill. The bill
// must never be paid by it, not even until the refund: the invoice would go out
// and the last guest's own payment would be sent back.
func TestDoublePaidShareNeverFillsTheBill(t *testing.T) {
	bill, plugin := setupDoublePaidShare(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.BusinessFiscalSettings{}, &database.FiscalReceipt{}, &database.FiscalJob{}))
	seedPaymentRegressionFiscalSettings(t, bill.BusinessID)
	enableFiscalRuntimeControl(t, database.GetDB())
	database.SetBillPaidInTxHook(func(tx *gorm.DB, b *database.Bill, paymentID, altPaymentID *uint) error {
		return fiscal.EnqueueIssueJobInTx(tx, b, paymentID, altPaymentID, "system")
	})
	t.Cleanup(func() { database.SetBillPaidInTxHook(nil) })
	last := holdSplitShare(t, bill.ID, "guest-B", 1000)
	trackSplitPayment(t, bill.ID, last.ID, "705")

	// The last guest's payment lands right after the double payment is saved.
	ph := NewPluginHandlers(nil, nil)
	lastPaid, lastRunning := false, false
	var lastErr error
	const name = "test:last_guest_pays"
	queries := database.GetDB().Callback().Query()
	require.NoError(t, queries.Before("gorm:query").Register(name, func(tx *gorm.DB) {
		if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); inTx || lastPaid || lastRunning {
			return
		}
		var double int64
		lastRunning = true
		defer func() { lastRunning = false }()
		if database.GetDB().Model(&database.Payment{}).Where("tx_hash = ?", "plugin_704").Count(&double); double == 0 {
			return
		}
		lastPaid = true
		_, _, lastErr = ph.updateBillPaymentStatus(bill.ID, "705", 1000, 0, "USD", "mercadopago", nil)
	}))
	code := postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "704").Code
	require.NoError(t, queries.Remove(name))

	require.Equal(t, http.StatusOK, code)
	require.True(t, lastPaid, "the last guest never paid")
	require.NoError(t, lastErr, "the last guest's payment must be taken")
	require.Equal(t, 1, plugin.refundCalls)
	require.Equal(t, "704", plugin.lastRefundPaymentID)
	require.Equal(t, int64(2000), billPaidCents(t, bill.ID))
	double, err := database.GetPaymentByTxHash("plugin_704")
	require.NoError(t, err)
	require.Equal(t, database.PaymentStatusReversed, double.Status)
	settling, err := database.GetPaymentByTxHash("plugin_705")
	require.NoError(t, err)
	var jobs []database.FiscalJob
	require.NoError(t, database.GetDB().Where("bill_id = ?", bill.ID).Find(&jobs).Error)
	require.Len(t, jobs, 1)
	require.Equal(t, settling.ID, *jobs[0].PaymentID, "the invoice is for the bill the guests really paid")
}

// The first payment is on the bill but its share could not be closed yet. The
// second one is still the double payment.
func TestDoublePaymentIsFoundBeforeTheShareIsClosed(t *testing.T) {
	bill, plugin, share := setupSplitCapture(t, "701", "702")
	plugin.webhookResponse = completedCapture("701", bill.ID, 1000)
	failUpdates(t, "bill_split_shares", 1)
	require.Equal(t, http.StatusInternalServerError, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "701").Code)

	plugin.webhookResponse = completedCapture("702", bill.ID, 1000)
	require.Equal(t, http.StatusOK, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "702").Code)
	require.Equal(t, "702", plugin.lastRefundPaymentID)

	plugin.webhookResponse = completedCapture("701", bill.ID, 1000)
	require.Equal(t, http.StatusOK, postMercadoPagoCapture(bill.BusinessID, bill.ID, "payment.updated", "701").Code)
	require.Equal(t, 1, plugin.refundCalls, "who paid first keeps the share")
	require.Equal(t, int64(1000), billPaidCents(t, bill.ID))
	require.NoError(t, database.GetDB().First(share, share.ID).Error)
	require.Equal(t, database.BillSplitShareStatusSettled, share.Status)
}

// BenchmarkUpdateBillPaymentStatus records one online payment: for a whole bill,
// for one of its shares, and for a share that is already paid.
func BenchmarkUpdateBillPaymentStatus(b *testing.B) {
	for _, kind := range []string{"whole_bill", "split_share", "double_payment"} {
		b.Run(kind, func(b *testing.B) {
			log.SetOutput(io.Discard)
			setupHandlerTestDB(b)
			migrateSplitPluginTables(b)
			business := createTestBusiness(b)
			db := database.GetDB()
			bills := make([]uint, b.N)
			ph := &PluginHandlers{}
			for i := range bills {
				bill := &database.Bill{BusinessID: business.ID, BillNumber: fmt.Sprintf("bench-%d", i), Status: database.BillStatusOpen,
					Items: "[]", Subtotal: 3000, TotalAmount: 3000}
				require.NoError(b, db.Create(bill).Error)
				bills[i] = bill.ID
				if kind == "whole_bill" {
					continue
				}
				share := &database.BillSplitShare{BillID: bill.ID, GuestSessionID: "g", Mode: database.BillSplitModeCustom, AmountCents: 1000,
					Status: database.BillSplitShareStatusHeld, ClaimedItemIDs: []string{}, ClaimedFractions: map[string]string{}}
				require.NoError(b, db.Create(share).Error)
				trackSplitPayment(b, bill.ID, share.ID, fmt.Sprintf("p-%d", i))
				if kind == "double_payment" {
					trackSplitPayment(b, bill.ID, share.ID, fmt.Sprintf("first-%d", i))
					_, _, err := ph.updateBillPaymentStatus(bill.ID, fmt.Sprintf("first-%d", i), 1000, 0, "USD", "mercadopago", nil)
					require.NoError(b, err)
				}
			}
			amount := int64(1000)
			if kind == "whole_bill" {
				amount = 3000
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i, id := range bills {
				_, _, err := ph.updateBillPaymentStatus(id, fmt.Sprintf("p-%d", i), amount, 0, "USD", "mercadopago", nil)
				if (err != nil) != (kind == "double_payment") {
					b.Fatal(err)
				}
			}
		})
	}
}
