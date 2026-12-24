package handlers

import (
	"fmt"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/fiscal"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// setupRefundCreditNoteDB wires a fresh sqlite DB as the global test DB (the
// refund hook reads database.GetDB()) and seeds an authorized issue receipt for
// bill 44 / business 4. Returns the db + the seeded receipt id; restores the
// prior global DB on cleanup.
func setupRefundCreditNoteDB(t *testing.T) (*gorm.DB, uint) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, migrateFiscalHandlerDB(db))

	prev := database.GetDB()
	database.SetTestDB(db)
	t.Cleanup(func() { database.SetTestDB(prev) })

	receipt := &database.FiscalReceipt{
		BusinessID:  4,
		SettingsID:  5,
		BillID:      44,
		Action:      fiscal.ActionIssueReceipt,
		Status:      database.FiscalStatusAuthorized,
		ReceiptType: "factura_b",
		// A real fiscal receipt's total is always >= any credit note raised
		// against it. The P1.4 over-credit guard rejects credits that exceed
		// this total, so seed a realistic total that covers both the partial
		// (2500) and full (10000) credits these tests enqueue.
		TotalAmountCents: 10000,
	}
	require.NoError(t, db.Create(receipt).Error)
	return db, receipt.ID
}

// T7: a PARTIAL refund (bill still partly paid) now enqueues a credit note for
// the refunded fiscal amount — the old code skipped partials entirely.
func TestEnqueueFiscalCreditNoteForRefund_PartialEnqueuesForRefundedAmount(t *testing.T) {
	db, receiptID := setupRefundCreditNoteDB(t)

	bill := &database.Bill{ID: 44, BusinessID: 4, PaidAmount: 5000} // still partly paid
	enqueueFiscalCreditNoteForRefund(bill, 2500, "payment:7", "system")

	var jobs []database.FiscalJob
	require.NoError(t, db.Where("action = ?", fiscal.ActionCreditNote).Find(&jobs).Error)
	require.Len(t, jobs, 1, "a partial refund must enqueue a credit note")
	require.NotNil(t, jobs[0].CreditAmountCents)
	require.Equal(t, int64(2500), *jobs[0].CreditAmountCents)
	require.Equal(t, fmt.Sprintf("business:4:receipt:%d:action:credit_note:payment:7", receiptID), jobs[0].IdempotencyKey)
}

// A full refund still enqueues a credit note for the refunded amount.
func TestEnqueueFiscalCreditNoteForRefund_FullEnqueues(t *testing.T) {
	db, _ := setupRefundCreditNoteDB(t)

	bill := &database.Bill{ID: 44, BusinessID: 4, PaidAmount: 0} // fully reversed
	enqueueFiscalCreditNoteForRefund(bill, 10000, "payment:9", "system")

	var count int64
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("action = ?", fiscal.ActionCreditNote).Count(&count).Error)
	require.Equal(t, int64(1), count)
}

// Best-effort: a non-positive refunded amount (e.g. tip-only refund) enqueues
// nothing and never panics.
func TestEnqueueFiscalCreditNoteForRefund_NonPositiveAmountSkips(t *testing.T) {
	db, _ := setupRefundCreditNoteDB(t)

	require.NotPanics(t, func() {
		enqueueFiscalCreditNoteForRefund(&database.Bill{ID: 44, BusinessID: 4}, 0, "payment:7", "system")
	})
	var count int64
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("action = ?", fiscal.ActionCreditNote).Count(&count).Error)
	require.Zero(t, count)
}

// The invoice was issued after a cancelled dish left the bill, so it never
// charged the first 25.00 that go back. The tip is not part of either.
func TestEnqueueFiscalCreditNoteForRefund_CreditsOnlyWhatWasInvoiced(t *testing.T) {
	db, _ := setupRefundCreditNoteDB(t)
	bill := &database.Bill{ID: 44, BusinessID: 4, BillNumber: "B-44", TotalAmount: 10000, PaidAmount: 10000, TipAmount: 3000}
	require.NoError(t, db.Create(bill).Error)
	credited := func() (cents int64) {
		require.NoError(t, db.Model(&database.FiscalJob{}).Where("action = ?", fiscal.ActionCreditNote).
			Select("COALESCE(SUM(credit_amount_cents), 0)").Scan(&cents).Error)
		return cents
	}

	enqueueFiscalCreditNoteForRefund(bill, 2500, "payment:7", "system")
	require.Zero(t, credited())

	require.NoError(t, db.Model(bill).Update("paid_amount", 4000).Error)
	enqueueFiscalCreditNoteForRefund(bill, 6000, "payment:8", "system")
	require.Equal(t, int64(6000), credited())
}

// The owner credited the whole invoice on the fiscal page before the refund was
// recorded. A waiting credit note would never find an invoice and end in an
// alert that asks to credit the sale again. A newer invoice is still credited.
func TestEnqueueFiscalCreditNoteForRefund_InvoiceAlreadyCredited(t *testing.T) {
	attempt := "6-3-44"
	for _, tc := range []struct {
		name         string
		newerInvoice bool
		issue        database.FiscalStatus
		attempt      *string
		notes        int64
	}{
		{"no other invoice", false, database.FiscalStatusAuthorized, nil, 0},
		{"newer invoice", true, database.FiscalStatusAuthorized, nil, 1},
		{"newer invoice being issued", false, database.FiscalStatusPending, nil, 1},
		{"answer to a newer invoice lost", false, database.FiscalStatusFailedPermanent, &attempt, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, receiptID := setupRefundCreditNoteDB(t)
			require.NoError(t, db.Model(&database.FiscalReceipt{}).Where("id = ?", receiptID).
				Update("status", database.FiscalStatusCredited).Error)
			require.NoError(t, db.Create(&database.BusinessFiscalSettings{ID: 5, BusinessID: 4, Country: "AR", Provider: "arca",
				Mode: database.FiscalModeAutomaticNonBlocking}).Error)
			require.NoError(t, db.Create(&database.FiscalJob{BusinessID: 4, SettingsID: 5, BillID: 44, Action: fiscal.ActionIssueReceipt,
				IdempotencyKey: "issue", Status: tc.issue, AttemptedProviderReceiptID: tc.attempt}).Error)
			var newerID *uint
			if tc.newerInvoice {
				newer := database.FiscalReceipt{BusinessID: 4, SettingsID: 5, BillID: 44, Action: fiscal.ActionIssueReceipt,
					Status: database.FiscalStatusAuthorized, ReceiptType: "factura_b", TotalAmountCents: 10000}
				require.NoError(t, db.Create(&newer).Error)
				newerID = &newer.ID
			}

			enqueueFiscalCreditNoteForRefund(&database.Bill{ID: 44, BusinessID: 4}, 10000, "payment:9", "staff")

			var notes []database.FiscalJob
			require.NoError(t, db.Where("action = ?", fiscal.ActionCreditNote).Find(&notes).Error)
			require.Len(t, notes, int(tc.notes))
			if tc.notes > 0 {
				require.Equal(t, newerID, notes[0].ReceiptID)
			}
			var audits int64
			require.NoError(t, db.Model(&database.FiscalAuditEvent{}).
				Where("event_type = ? AND receipt_id = ? AND actor = ?", "refund_credit_note_not_enqueued", receiptID, "staff").Count(&audits).Error)
			require.Equal(t, 1-tc.notes, audits)
		})
	}
}
