package print

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/fiscal/display"
	"github.com/stdevmac/payverge/backend/internal/services/print/formatters"
)

// The printed receipt for a bill with an AUTHORIZED fiscal receipt must carry
// the fiscal block (CAE, número with punto de venta, QR, RG 5614 amounts).
func TestBuildReceiptInputAttachesAuthorizedFiscalReceipt(t *testing.T) {
	db := setupTestDB(t)
	if err := db.AutoMigrate(&database.FiscalReceipt{}, &database.BusinessFiscalSettings{}); err != nil {
		t.Fatal(err)
	}
	business := mustCreateBusiness(t, db)
	bill := mustCreateBill(t, db, business.ID)

	pos := 3
	if err := db.Create(&database.BusinessFiscalSettings{
		BusinessID:   business.ID,
		Country:      "AR",
		Provider:     "arca",
		TaxID:        "30123456789",
		TaxCondition: "responsable_inscripto",
		PointOfSale:  &pos,
	}).Error; err != nil {
		t.Fatal(err)
	}

	num := "00000042"
	cae := "71234567890123"
	qr := "https://www.arca.gob.ar/fe/qr/?p=eyJ0ZXN0IjoxfQ=="
	exp := time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC)
	if err := db.Create(&database.FiscalReceipt{
		BusinessID:       business.ID,
		SettingsID:       1,
		BillID:           bill.ID,
		Country:          "AR",
		Provider:         "arca",
		Action:           "issue",
		ReceiptType:      "factura_b",
		ReceiptNumber:    &num,
		AuthCode:         &cae,
		AuthExpiresAt:    &exp,
		QRPayload:        &qr,
		TotalAmountCents: 121000,
		Currency:         "ARS",
		Status:           database.FiscalStatusAuthorized,
	}).Error; err != nil {
		t.Fatal(err)
	}

	in, err := buildReceiptInputFromBill(context.Background(), db, bill.ID, business.ID, "es")
	if err != nil {
		t.Fatal(err)
	}
	if in.Fiscal == nil {
		t.Fatal("expected fiscal block for a bill with an authorized fiscal receipt")
	}
	if in.Fiscal.ReceiptTitle != "FACTURA B" {
		t.Errorf("ReceiptTitle = %q", in.Fiscal.ReceiptTitle)
	}
	if in.Fiscal.ReceiptNumber != "0003-00000042" {
		t.Errorf("ReceiptNumber = %q (want punto de venta prefix)", in.Fiscal.ReceiptNumber)
	}
	if in.Fiscal.CAE != cae {
		t.Errorf("CAE = %q", in.Fiscal.CAE)
	}
	if in.Fiscal.CAEExpiry != "20/08/2026" {
		t.Errorf("CAEExpiry = %q", in.Fiscal.CAEExpiry)
	}
	// This one did not store what it declared, so no tax is made up for it.
	if in.Fiscal.IVAContained != "ver comprobante original" {
		t.Errorf("IVAContained = %q, want a reference to the original invoice", in.Fiscal.IVAContained)
	}
	if !strings.HasPrefix(string(in.Fiscal.QRDataURI), "data:image/png;base64,") {
		t.Errorf("QRDataURI = %q", in.Fiscal.QRDataURI)
	}

	// A receipt that stored what it declared prints that tax, not 21%.
	if err := db.Model(&database.FiscalReceipt{BusinessID: business.ID}).Where("bill_id = ?", bill.ID).
		Updates(&database.FiscalReceipt{RawRequest: display.DeclaredSplit{VATRate: 10.5, NetCents: 100000, VATCents: 10500, ExemptCents: 10500}.RawRequest()}).Error; err != nil {
		t.Fatal(err)
	}
	in, err = buildReceiptInputFromBill(context.Background(), db, bill.ID, business.ID, "es")
	if err != nil {
		t.Fatal(err)
	}
	if in.Fiscal.IVAContained != "ARS 105,00" {
		t.Errorf("IVAContained = %q, want the declared tax", in.Fiscal.IVAContained)
	}

	// Issued in the test system, it is printed there only.
	if err := db.Model(&database.FiscalReceipt{}).Where("bill_id = ?", bill.ID).Update("environment", "sandbox").Error; err != nil {
		t.Fatal(err)
	}
	for environment, printed := range map[string]bool{"sandbox": true, "production": false} {
		if err := db.Model(&database.BusinessFiscalSettings{}).Where("business_id = ?", business.ID).Update("environment", environment).Error; err != nil {
			t.Fatal(err)
		}
		if in, err = buildReceiptInputFromBill(context.Background(), db, bill.ID, business.ID, "es"); err != nil {
			t.Fatal(err)
		}
		if (in.Fiscal != nil) != printed {
			t.Errorf("%s: fiscal block printed = %v, want %v", environment, in.Fiscal != nil, printed)
		}
	}
}

// No authorized receipt (none, or only pending/rejected) → plain courtesy
// ticket, never an error.
func TestBuildReceiptInputWithoutAuthorizedReceiptIsCourtesy(t *testing.T) {
	db := setupTestDB(t)
	if err := db.AutoMigrate(&database.FiscalReceipt{}, &database.BusinessFiscalSettings{}); err != nil {
		t.Fatal(err)
	}
	business := mustCreateBusiness(t, db)
	bill := mustCreateBill(t, db, business.ID)

	if err := db.Create(&database.FiscalReceipt{
		BusinessID: business.ID, SettingsID: 1, BillID: bill.ID,
		Country: "AR", Provider: "arca", Action: "issue",
		ReceiptType: "factura_b", TotalAmountCents: 121000, Currency: "ARS",
		Status: database.FiscalStatusPending,
	}).Error; err != nil {
		t.Fatal(err)
	}

	in, err := buildReceiptInputFromBill(context.Background(), db, bill.ID, business.ID, "en")
	if err != nil {
		t.Fatal(err)
	}
	if in.Fiscal != nil {
		t.Fatal("pending receipt must not produce a fiscal block")
	}
}

// A factura A for a monotributo customer prints the RG 5003/2021 legend, and its
// number keeps the point of sale it was issued on after the venue moves.
func TestFiscalTicketMonotributoLegendAndIssuingPointOfSale(t *testing.T) {
	db := setupTestDB(t)
	if err := db.AutoMigrate(&database.FiscalReceipt{}, &database.BusinessFiscalSettings{}); err != nil {
		t.Fatal(err)
	}
	business := mustCreateBusiness(t, db)
	bill := mustCreateBill(t, db, business.ID)
	currentPOS := 4
	if err := db.Create(&database.BusinessFiscalSettings{
		BusinessID: business.ID, Country: "AR", Provider: "arca", TaxID: "30123456789",
		TaxCondition: "responsable_inscripto", PointOfSale: &currentPOS,
	}).Error; err != nil {
		t.Fatal(err)
	}
	num, providerID, condition, issuer := "00000042", "1-3-42", "monotributo", "20111111112"
	if err := db.Create(&database.FiscalReceipt{
		BusinessID: business.ID, SettingsID: 1, BillID: bill.ID, Country: "AR", Provider: "arca",
		Action: "issue", ReceiptType: "factura_a", ReceiptNumber: &num, ProviderReceiptID: &providerID,
		IssuerTaxID: &issuer, CustomerTaxCondition: &condition, TotalAmountCents: 121000, Currency: "ARS",
		Status: database.FiscalStatusAuthorized,
	}).Error; err != nil {
		t.Fatal(err)
	}

	in, err := buildReceiptInputFromBill(context.Background(), db, bill.ID, business.ID, "es")
	if err != nil {
		t.Fatal(err)
	}
	if in.Fiscal == nil {
		t.Fatal("expected fiscal block")
	}
	if in.Fiscal.ReceiptNumber != "0003-00000042" {
		t.Errorf("ReceiptNumber = %q, want the issuing point of sale", in.Fiscal.ReceiptNumber)
	}
	if in.Fiscal.EmitterCUIT != issuer {
		t.Errorf("EmitterCUIT = %q, want the issuing tax id", in.Fiscal.EmitterCUIT)
	}
	html, err := formatters.Receipt(in, 80)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html, "Pequeños Contribuyentes de la Ley Nº 27.618") {
		t.Error("printed factura A to a monotributista lacks the RG 5003/2021 legend")
	}
}
