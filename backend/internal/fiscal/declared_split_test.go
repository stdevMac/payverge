package fiscal

import (
	"context"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/fiscal/display"

	"github.com/stretchr/testify/require"
)

// The split an invoice declared is stored with it, and its credit note gets it
// back from the database after the venue's tax rate changed.
func TestIssuedReceiptKeepsDeclaredSplitForItsCreditNote(t *testing.T) {
	db := newFiscalTestDB(t)
	require.NoError(t, db.Create(&database.Business{
		ID: 4, BusinessId: "biz-split", OwnerAddress: "owner", Name: "Split SA",
		SettlementAddr: "settle", TippingAddr: "tip", TaxRate: 21,
	}).Error)
	require.NoError(t, db.Create(&database.Bill{
		ID: 44, BusinessID: 4, BillNumber: "PV-split", Status: database.BillStatusPaid, Items: "[]",
		Subtotal: 10000, TaxAmount: 2100, TotalAmount: 12100, PaidAmount: 12100,
	}).Error)
	pos := 1
	require.NoError(t, db.Create(&database.BusinessFiscalSettings{
		ID: 5, BusinessID: 4, Country: "AR", Provider: "arca", Mode: database.FiscalModeManual,
		Environment: "sandbox", TaxID: "20123456789", TaxCondition: "responsable_inscripto",
		PointOfSale: &pos, SetupStatus: "ready",
	}).Error)

	declared := display.DeclaredSplit{VATRate: 21, NetCents: 10000, VATCents: 2100}
	var credited *display.DeclaredSplit
	svc := NewService(db, NewProviderRegistry()).WithProviderFactory(&fakeFactory{provider: &stubProvider{
		IssueFn: func(context.Context, IssueInput) (*ReceiptResult, error) {
			return &ReceiptResult{Status: StatusAuthorized, AuthCode: "1", ReceiptNumber: "7", ReceiptType: "factura_b", Declared: &declared}, nil
		},
		CreditFn: func(_ context.Context, in CreditNoteInput) (*ReceiptResult, error) {
			credited = display.StoredDeclaredSplit(in.OriginalReceipt.RawRequest, in.OriginalReceipt.TotalAmountCents)
			return &ReceiptResult{Status: StatusAuthorized, AuthCode: "2", ReceiptNumber: "8", ReceiptType: "nota_de_credito_b"}, nil
		},
	}})
	ctx := context.Background()
	run := func(action string) {
		t.Helper()
		var job database.FiscalJob
		require.NoError(t, db.Where("action = ?", action).First(&job).Error)
		outcome, err := svc.ProcessClaimedJob(ctx, job)
		require.NoError(t, err)
		require.Equal(t, database.FiscalStatusAuthorized, outcome.TerminalStatus)
	}

	require.NoError(t, svc.IssueReceipt(ctx, 4, 44, "manager"))
	run(ActionIssueReceipt)
	require.NoError(t, db.Model(&database.Business{}).Where("id = 4").Update("tax_rate", 10.5).Error)

	var receipt database.FiscalReceipt
	require.NoError(t, db.Where("bill_id = 44").First(&receipt).Error)
	require.NoError(t, svc.IssueCreditNote(ctx, 4, receipt.ID, 0, "", "wrong rate", "manager"))
	run(ActionCreditNote)
	require.Equal(t, &declared, credited)
}
