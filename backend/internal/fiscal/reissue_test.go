package fiscal

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// newInvoicedBill returns a worker whose bill 1 (121.00, paid) was invoiced and,
// when credited is true, credited in full.
func newInvoicedBill(t *testing.T, credited bool) (*FiscalWorker, *gorm.DB, *stubProvider, *Service) {
	t.Helper()
	return newInvoicedBillOn(t, newFiscalTestDB(t), credited)
}

func newInvoicedBillOn(t *testing.T, db *gorm.DB, credited bool) (*FiscalWorker, *gorm.DB, *stubProvider, *Service) {
	t.Helper()
	prov := &stubProvider{}
	w := NewFiscalWorker(db, &fakeFactory{provider: prov})
	w.WorkerID = "test-worker"
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_fiscal_jobs_bill_issue_unique
		ON fiscal_jobs (bill_id, action, COALESCE(reissue_of_receipt_id, 0)) WHERE action = 'issue_receipt'`).Error)
	number := 0
	authorize := func(receiptType string) *ReceiptResult {
		number++
		return &ReceiptResult{Status: StatusAuthorized, ProviderReceiptID: fmt.Sprintf("6-3-%d", number),
			AuthCode: fmt.Sprintf("CAE%d", number), ReceiptNumber: fmt.Sprint(number), ReceiptType: receiptType}
	}
	prov.IssueFn = func(_ context.Context, in IssueInput) (*ReceiptResult, error) { return authorize(in.ReceiptType), nil }
	prov.CreditFn = func(context.Context, CreditNoteInput) (*ReceiptResult, error) {
		return authorize("nota_de_credito_b"), nil
	}
	seedPaidBill(t, db, 1, 1, 12100)
	seedReadySettings(t, db, 1)
	require.NoError(t, db.Model(&database.BusinessFiscalSettings{}).Where("business_id = 1").
		Update("tax_condition", "responsable_inscripto").Error)
	svc := NewService(db, NewProviderRegistry())
	require.NoError(t, svc.HandleBillPaid(context.Background(), BillPaidInput{BillID: 1}))
	drain(t, w)
	if credited {
		require.NoError(t, svc.IssueManualCreditNote(context.Background(), 1, 1, 0, "req", "owner"))
		drain(t, w)
	}
	return w, db, prov, svc
}

func drain(t *testing.T, w *FiscalWorker) {
	t.Helper()
	for i := 0; i < 5; i++ {
		n, err := w.ProcessDue(context.Background())
		require.NoError(t, err)
		if n == 0 {
			return
		}
	}
}

func billInvoices(t *testing.T, db *gorm.DB) (out []database.FiscalReceipt) {
	t.Helper()
	require.NoError(t, db.Where("action = ?", ActionIssueReceipt).Order("id").Find(&out).Error)
	return out
}

func strp(s string) *string { return &s }

// The usual correction: Factura B went out, the customer wanted a Factura A.
func TestReissueReceipt_AfterAFullCreditNote(t *testing.T) {
	testReissueAfterAFullCreditNote(t, newFiscalTestDB(t))
}

func testReissueAfterAFullCreditNote(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	w, db, _, svc := newInvoicedBillOn(t, db, true)
	require.Equal(t, database.FiscalStatusCredited, billInvoices(t, db)[0].Status)
	row := issuableRowFor(t, db)
	require.True(t, row.Reissuable)
	require.Equal(t, uint(1), *row.ExistingReceiptID)

	// Neither the automatic paths nor a plain request invoice the bill again.
	require.NoError(t, svc.HandleBillPaid(ctx, BillPaidInput{BillID: 1}))
	var bill database.Bill
	require.NoError(t, db.First(&bill, 1).Error)
	require.NoError(t, EnqueueIssueJobInTx(db, &bill, nil, nil, "system"))
	require.ErrorIs(t, svc.IssueReceipt(ctx, 1, 1, "manager"), ErrReceiptAlreadyIssued)
	drain(t, w)
	require.Len(t, billInvoices(t, db), 1)

	receiver := &ReceiverOverride{CustomerDocType: "CUIT", CustomerDocNumber: "20-11111111-2",
		CustomerTaxCondition: "responsable_inscripto", CustomerName: strp("Empresa SA")}
	require.NoError(t, svc.ReissueReceipt(ctx, 1, 1, 1, "manager", receiver))
	require.ErrorIs(t, svc.ReissueReceipt(ctx, 1, 1, 1, "manager", receiver), ErrReissueNotAllowed, "one is on its way")
	require.False(t, issuableRowFor(t, db).Reissuable)
	drain(t, w)

	invoices := billInvoices(t, db)
	require.Len(t, invoices, 2)
	require.Equal(t, "factura_a", invoices[1].ReceiptType)
	require.Equal(t, database.FiscalStatusAuthorized, invoices[1].Status)
	require.Equal(t, "Empresa SA", *invoices[1].CustomerName)
	require.ErrorIs(t, svc.ReissueReceipt(ctx, 1, 1, 1, "manager", receiver), ErrReissueNotAllowed)
	require.ErrorIs(t, svc.ReissueReceipt(ctx, 1, 1, invoices[1].ID, "manager", receiver), ErrReissueNotAllowed)

	// A later refund credits the new invoice.
	require.NoError(t, db.Model(&bill).Updates(map[string]interface{}{"paid_amount": 0, "status": database.BillStatusOpen}).Error)
	require.NoError(t, EnqueueRefundCreditNoteInTx(db, &bill, &database.Payment{Amount: 12100}, "payment:7", "manager"))
	drain(t, w)
	invoices = billInvoices(t, db)
	require.Equal(t, database.FiscalStatusCredited, invoices[1].Status)
	require.False(t, issuableRowFor(t, db).Reissuable, "the money went back")
	require.ErrorIs(t, svc.ReissueReceipt(ctx, 1, 1, invoices[1].ID, "manager", nil), ErrBillNotPaid)
}

func issuableRowFor(t *testing.T, db *gorm.DB) IssuableBill {
	t.Helper()
	rows, err := NewRepository(db).ListIssuableBills(1, "", 20)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	return rows[0]
}

func TestReissueReceipt_NeedsAnInvoiceCreditedInFull(t *testing.T) {
	ctx := context.Background()
	w, db, _, svc := newInvoicedBill(t, false)
	require.False(t, issuableRowFor(t, db).Reissuable)
	require.ErrorIs(t, svc.ReissueReceipt(ctx, 1, 1, 1, "manager", nil), ErrReissueNotAllowed)

	require.NoError(t, svc.IssueManualCreditNote(ctx, 1, 1, 100, "part", "owner"))
	drain(t, w)
	require.False(t, issuableRowFor(t, db).Reissuable)
	require.ErrorIs(t, svc.ReissueReceipt(ctx, 1, 1, 1, "manager", nil), ErrReissueNotAllowed)
	require.Len(t, billInvoices(t, db), 1)
}

// The bill is refunded while the corrected invoice waits in the queue. The
// refund found only a credited invoice, so the new one must not go out.
func TestReissueReceipt_RefundedBeforeItIsIssued(t *testing.T) {
	ctx := context.Background()
	w, db, _, svc := newInvoicedBill(t, true)
	require.NoError(t, svc.ReissueReceipt(ctx, 1, 1, 1, "manager", nil))
	bill := database.Bill{ID: 1, BusinessID: 1}
	require.NoError(t, db.Model(&bill).Updates(map[string]interface{}{"paid_amount": 0, "status": database.BillStatusOpen}).Error)
	require.NoError(t, EnqueueRefundCreditNoteInTx(db, &bill, &database.Payment{Amount: 12100}, "payment:7", "manager"))
	drain(t, w)
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("status = ?", database.FiscalStatusFailedRetryable).Update("next_attempt_at", nil).Error)
	drain(t, w)

	require.Len(t, billInvoices(t, db), 1)
	var open int64
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("status NOT IN ?", []string{"authorized", "cancelled"}).Count(&open).Error)
	require.Zero(t, open, "neither the invoice nor its credit note is left waiting")
}

// One payment is refunded while the corrected invoice waits. The venue still
// holds the rest, so the invoice goes out and its credit note takes the refund off.
func TestReissueReceipt_PartlyRefundedBeforeItIsIssued(t *testing.T) {
	ctx := context.Background()
	w, db, _, svc := newInvoicedBill(t, true)
	require.NoError(t, svc.ReissueReceipt(ctx, 1, 1, 1, "manager", nil))
	bill := database.Bill{ID: 1, BusinessID: 1}
	require.NoError(t, db.Model(&bill).Updates(map[string]interface{}{"paid_amount": 9100, "status": database.BillStatusPartial}).Error)
	require.NoError(t, EnqueueRefundCreditNoteInTx(db, &bill, &database.Payment{Amount: 3000}, "payment:7", "manager"))
	drain(t, w)
	require.NoError(t, db.Model(&database.FiscalJob{}).Where("status = ?", database.FiscalStatusFailedRetryable).Update("next_attempt_at", nil).Error)
	drain(t, w)

	invoices := billInvoices(t, db)
	require.Len(t, invoices, 2)
	require.Equal(t, database.FiscalStatusAuthorized, invoices[1].Status)
	credited, err := svc.repo.SumAuthorizedCreditCents(invoices[1].ID, invoices[1].TotalAmountCents)
	require.NoError(t, err)
	require.Equal(t, int64(9100), invoices[1].TotalAmountCents-credited, "what the venue still holds")
}

// A refund in full leaves a paid bill's status as it is.
func TestReissueReceipt_RefundedPaidBillIsNotInvoiced(t *testing.T) {
	w, db, _, svc := newInvoicedBill(t, true)
	require.NoError(t, svc.ReissueReceipt(context.Background(), 1, 1, 1, "manager", nil))
	require.NoError(t, db.Model(&database.Bill{}).Where("id = 1").Update("paid_amount", 0).Error)
	drain(t, w)
	require.Len(t, billInvoices(t, db), 1)
}

func TestIssueReceipt_CustomerName(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name     string
		override *ReceiverOverride
		want     *string
		err      error
	}{
		{"absent keeps it", &ReceiverOverride{CustomerDocType: "CF"}, strp("Ana"), nil},
		{"empty removes it", &ReceiverOverride{CustomerDocType: "CF", CustomerTaxCondition: "consumidor_final", CustomerName: strp(" ")}, nil, nil},
		{"factura A needs one", &ReceiverOverride{CustomerDocType: "CUIT", CustomerDocNumber: "20111111112",
			CustomerTaxCondition: "responsable_inscripto", CustomerName: strp("")}, strp("Ana"), ErrReceiverNameRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newFiscalTestDB(t)
			seedPaidBill(t, db, 1, 1, 12100)
			seedReadySettings(t, db, 1)
			require.NoError(t, db.Model(&database.BusinessFiscalSettings{}).Where("business_id = 1").Update("tax_condition", "responsable_inscripto").Error)
			require.NoError(t, db.Model(&database.Bill{}).Where("id = 1").Update("fiscal_customer_name", "Ana").Error)
			err := NewService(db, nil).IssueReceiptWithReceiver(ctx, 1, 1, "manager", tc.override)
			require.ErrorIs(t, err, tc.err)
			var bill database.Bill
			require.NoError(t, db.First(&bill, 1).Error)
			require.Equal(t, tc.want, bill.FiscalCustomerName)
			if tc.err != nil {
				require.Nil(t, bill.FiscalCustomerDocNumber, "a refused request changes nothing")
				require.Zero(t, countFiscalJobs(t, db))
			}
		})
	}
}

// The email of the invoice goes to the address the customer gave for it, so the
// delivery status must show that one and not the CRM address.
func TestListReceiptDeliveryTasks_ShowsTheAddressUsed(t *testing.T) {
	for _, crm := range []string{"crm@example.com", ""} {
		db := newFiscalTestDBWithCustomer(t)
		seedBillWithCustomer(t, db, 1, 1, 100, crm, 12100)
		require.NoError(t, db.Model(&database.Bill{}).Where("id = 1").Update("fiscal_customer_email", "zoe@factura.example").Error)
		at := time.Now()
		rid := seedSweepReceipt(t, db, 1, 1, seedReadySettings(t, db, 1), database.FiscalStatusAuthorized, &at, nil)
		svc := NewService(db, nil)
		require.NoError(t, svc.enqueueDeliveryForAuthorizedReceipt(rid))
		tasks, err := svc.ListReceiptDeliveryTasks(context.Background(), 1, rid)
		require.NoError(t, err)
		masked := ""
		for _, task := range tasks {
			if task.Channel == database.FiscalDeliveryChannelEmail {
				masked = task.MaskedRecipient
			}
		}
		require.Equal(t, "z***@factura.example", masked)
	}
}
