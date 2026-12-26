package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func mergeTwoSeatedTables(t *testing.T, prepare func(source, target *Bill)) (*Bill, *Bill, error) {
	t.Helper()
	biz, source, target := setupFloorLoyaltyDB(t)
	require.NoError(t, db.AutoMigrate(&CryptoPaymentQuote{}))
	srcBill, err := SeatWalkIn(SeatWalkInInput{BusinessID: biz.ID, TableID: source.ID, Actor: "host"})
	require.NoError(t, err)
	tgtBill, err := SeatWalkIn(SeatWalkInInput{BusinessID: biz.ID, TableID: target.ID, Actor: "host"})
	require.NoError(t, err)
	insertFloorItem(t, srcBill.ID, "src-20", "Steak", 20, 20, 1)
	insertFloorItem(t, tgtBill.ID, "tgt-10", "Salad", 10, 10, 1)
	prepare(srcBill, tgtBill)
	return MergeTableChecks(MergeTablesInput{
		BusinessID: biz.ID, SourceTableID: source.ID, TargetTableID: target.ID, Actor: "host",
	})
}

func setBillColumns(t *testing.T, billID uint, columns map[string]interface{}) {
	t.Helper()
	require.NoError(t, db.Model(&Bill{}).Where("id = ?", billID).Updates(columns).Error)
}

func TestMergeTableChecksMovesMemberAndInvoiceDetails(t *testing.T) {
	merged, voided, err := mergeTwoSeatedTables(t, func(source, _ *Bill) {
		setBillColumns(t, source.ID, map[string]interface{}{
			"crm_customer_id":               7,
			"fiscal_customer_doc_type":      "CUIT",
			"fiscal_customer_doc_number":    "30712345678",
			"fiscal_customer_tax_condition": "RI",
			"fiscal_customer_name":          "Acme SA",
			"fiscal_customer_email":         "pay@example.com",
			"fiscal_customer_guest_session": "guest-session",
		})
	})
	require.NoError(t, err)

	require.NotNil(t, merged.CRMCustomerID)
	require.EqualValues(t, 7, *merged.CRMCustomerID)
	require.Nil(t, voided.CRMCustomerID)
	for want, got := range map[string]*string{
		"CUIT": merged.FiscalCustomerDocType, "30712345678": merged.FiscalCustomerDocNumber,
		"RI": merged.FiscalCustomerTaxCondition, "Acme SA": merged.FiscalCustomerName,
		"pay@example.com": merged.FiscalCustomerEmail,
		// Still known as entered by a guest, not by staff.
		"guest-session": merged.FiscalCustomerGuestSession,
	} {
		require.NotNil(t, got, want)
		require.Equal(t, want, *got)
	}
	require.EqualValues(t, 3000, merged.TotalAmount)
	details := mergeHistory(t, merged.ID).Details
	require.Equal(t, true, details["member_moved"])
	require.Equal(t, true, details["invoice_details_moved"])
}

func TestMergeTableChecksKeepsTargetMemberAndInvoiceDetails(t *testing.T) {
	merged, _, err := mergeTwoSeatedTables(t, func(source, target *Bill) {
		setBillColumns(t, source.ID, map[string]interface{}{
			"crm_customer_id": 7, "fiscal_customer_doc_type": "CUIT",
			"fiscal_customer_doc_number": "30712345678", "fiscal_customer_name": "Acme SA",
			"fiscal_customer_guest_session": "guest-session",
		})
		setBillColumns(t, target.ID, map[string]interface{}{
			"crm_customer_id": 8, "fiscal_customer_email": "other@example.com",
		})
	})
	require.NoError(t, err)

	require.EqualValues(t, 8, *merged.CRMCustomerID)
	require.Equal(t, "other@example.com", *merged.FiscalCustomerEmail)
	require.Nil(t, merged.FiscalCustomerDocNumber, "two identities never mix")
	require.Nil(t, merged.FiscalCustomerGuestSession)
	details := mergeHistory(t, merged.ID).Details
	require.EqualValues(t, 7, details["member_not_moved"])
	require.Equal(t, true, details["invoice_details_not_moved"])
}

// insertCryptoQuote is a USDC payment of 20.00 whose wallet the guest opened.
func insertCryptoQuote(t *testing.T, bill *Bill, issuedAt time.Time) uint {
	t.Helper()
	issuedAt, cents := issuedAt.UTC(), int64(2000)
	quote := CryptoPaymentQuote{
		BillID: bill.ID, BusinessID: bill.BusinessID, ChainID: 8453,
		SettlementAddress: "0x1111111111111111111111111111111111111111",
		ExactMicrounits:   20_000_001, BaseMicrounits: 20_000_000, OffsetMicrounits: 1,
		PaymentMethod: "usdc_payment", Status: CryptoPaymentQuoteStatusActive,
		IssuedAt: issuedAt, ExpiresAt: issuedAt.Add(30 * time.Minute), SubmittedAt: &issuedAt, BillCents: &cents,
	}
	require.NoError(t, db.Create(&quote).Error)
	return quote.ID
}

func TestMergeTableChecksWaitsForCryptoPayment(t *testing.T) {
	t.Run("the check that goes away is being paid", func(t *testing.T) {
		var srcID uint
		_, _, err := mergeTwoSeatedTables(t, func(source, _ *Bill) {
			srcID = source.ID
			insertCryptoQuote(t, source, time.Now().Add(-time.Minute))
		})
		require.ErrorIs(t, err, ErrFloorMergePaymentOnItsWay)
		var source Bill
		require.NoError(t, db.First(&source, srcID).Error)
		require.Equal(t, BillStatusOpen, source.Status)
	})
	t.Run("a wallet that was never opened does not hold the merge", func(t *testing.T) {
		_, _, err := mergeTwoSeatedTables(t, func(source, _ *Bill) {
			id := insertCryptoQuote(t, source, time.Now())
			require.NoError(t, db.Model(&CryptoPaymentQuote{}).Where("id = ?", id).Update("submitted_at", nil).Error)
		})
		require.NoError(t, err)
	})
	t.Run("the check that stays can take the payment", func(t *testing.T) {
		_, _, err := mergeTwoSeatedTables(t, func(_, target *Bill) {
			insertCryptoQuote(t, target, time.Now())
		})
		require.NoError(t, err)
	})
}
