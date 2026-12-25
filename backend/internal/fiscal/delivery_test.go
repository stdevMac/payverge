package fiscal

import (
	"bytes"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/fiscal/display"

	"github.com/stretchr/testify/require"
)

func strptr(s string) *string { return &s }

// authorizedFacturaCFixture returns a typical authorized factura_c receipt with
// a CAE, receipt number, amounts (in cents), and an AFIP QR payload set, plus a
// matching emitter business and fiscal settings.
func authorizedFacturaCFixture() (database.FiscalReceipt, database.Business, database.BusinessFiscalSettings) {
	issued := time.Date(2026, 6, 19, 13, 30, 0, 0, time.UTC)
	caeExp := time.Date(2026, 6, 29, 0, 0, 0, 0, time.UTC)
	pos := 3
	receipt := database.FiscalReceipt{
		ID:               42,
		BusinessID:       7,
		Country:          "AR",
		Provider:         "afip",
		Action:           "issue",
		ReceiptType:      "factura_c",
		ReceiptNumber:    strptr("00000043"),
		AuthCode:         strptr("75123456789012"),
		AuthExpiresAt:    &caeExp,
		QRPayload:        strptr("https://www.afip.gob.ar/fe/qr/?p=eyJ2ZXIiOjEsImZlY2hhIjoiMjAyNi0wNi0xOSJ9"),
		TotalAmountCents: 121000, // $1,210.00 (incl. 21% IVA when applicable)
		Currency:         "ARS",
		IssuedAt:         &issued,
		Status:           database.FiscalStatusAuthorized,
	}
	business := database.Business{
		ID:   7,
		Name: "La Parrilla del Centro",
	}
	settings := database.BusinessFiscalSettings{
		BusinessID:   7,
		Country:      "AR",
		Provider:     "afip",
		TaxID:        "30712345678",
		TaxCondition: "Responsable Inscripto",
		PointOfSale:  &pos,
	}
	return receipt, business, settings
}

func TestRenderAFIPQRPNG(t *testing.T) {
	payload := "https://www.afip.gob.ar/fe/qr/?p=eyJ2ZXIiOjEsImZlY2hhIjoiMjAyNi0wNi0xOSJ9"
	out, err := RenderAFIPQRPNG(payload)
	if err != nil {
		t.Fatalf("RenderAFIPQRPNG returned error: %v", err)
	}
	if len(out) == 0 {
		t.Fatal("RenderAFIPQRPNG returned empty bytes")
	}
	// PNG magic header.
	pngMagic := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if len(out) < len(pngMagic) || !bytes.Equal(out[:len(pngMagic)], pngMagic) {
		t.Fatalf("output is not a PNG: first bytes %v", out[:min(len(out), len(pngMagic))])
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	b := img.Bounds()
	if b.Dx() < 32 || b.Dy() < 32 {
		t.Fatalf("decoded QR image is too small: %dx%d", b.Dx(), b.Dy())
	}
}

func TestRenderAFIPQRPNGEmptyPayload(t *testing.T) {
	if _, err := RenderAFIPQRPNG(""); err == nil {
		t.Fatal("expected error for empty QR payload, got nil")
	}
}

func TestRenderReceiptPDFFacturaC(t *testing.T) {
	receipt, business, settings := authorizedFacturaCFixture()
	out, err := RenderReceiptPDF(receipt, business, settings)
	if err != nil {
		t.Fatalf("RenderReceiptPDF returned error: %v", err)
	}
	if len(out) <= 1000 {
		t.Fatalf("PDF is suspiciously small: %d bytes", len(out))
	}
	if len(out) < 4 || string(out[:4]) != "%PDF" {
		t.Fatalf("output does not start with %%PDF header: %q", out[:min(len(out), 8)])
	}
}

// TestRenderReceiptPDFContainsKeyFields asserts the CAE and receipt number are
// present in the rendered PDF. fpdf normally deflate-compresses its content
// streams, which would hide raw substrings; renderReceiptPDFWithCompression with
// compress=false produces an uncompressed PDF so the text is searchable. The
// public RenderReceiptPDF stays compressed; this test exercises the same render
// path with compression disabled purely for assertion.
func TestRenderReceiptPDFContainsKeyFields(t *testing.T) {
	receipt, business, settings := authorizedFacturaCFixture()
	out, err := renderReceiptPDFWithCompression(receipt, business, settings, false)
	if err != nil {
		t.Fatalf("renderReceiptPDFWithCompression returned error: %v", err)
	}
	body := string(out)
	for _, want := range []string{
		"75123456789012", // CAE
		"00000043",       // receipt number
		"0003",           // zero-padded point of sale
		"30712345678",    // emitter CUIT
		"FACTURA C",      // receipt type + letter
		"CAE",            // CAE label
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rendered PDF missing expected text %q", want)
		}
	}
}

func TestRenderReceiptPDFConsumidorFinal(t *testing.T) {
	receipt, business, settings := authorizedFacturaCFixture()
	receipt.CustomerDocType = nil
	receipt.CustomerDocNumber = nil
	out, err := renderReceiptPDFWithCompression(receipt, business, settings, false)
	if err != nil {
		t.Fatalf("RenderReceiptPDF returned error: %v", err)
	}
	if !strings.Contains(string(out), "Consumidor Final") {
		t.Error("expected 'Consumidor Final' when no customer document present")
	}
}

func TestRenderReceiptPDFCreditNote(t *testing.T) {
	receipt, business, settings := authorizedFacturaCFixture()
	receipt.ReceiptType = "nota_de_credito_b"
	out, err := renderReceiptPDFWithCompression(receipt, business, settings, false)
	if err != nil {
		t.Fatalf("RenderReceiptPDF returned error: %v", err)
	}
	body := string(out)
	// cp1252-encoded "NOTA DE CRÉDITO B": É is 0xC9 in cp1252.
	if !strings.Contains(body, "NOTA DE CR") || !strings.Contains(body, " B") {
		t.Errorf("expected credit-note B title in PDF body")
	}
}

// The printed number keeps the point of sale the receipt was issued on after the
// venue moves to another one.
func TestReceiptNumberDisplayUsesIssuingPointOfSale(t *testing.T) {
	receipt, _, settings := authorizedFacturaCFixture()
	receipt.ProviderReceiptID = strptr("11-3-43")
	moved := 4
	settings.PointOfSale = &moved
	if got := receiptNumberDisplay(receipt, settings); got != "0003-00000043" {
		t.Fatalf("receiptNumberDisplay = %q, want 0003-00000043", got)
	}
	receipt.ProviderReceiptID = nil
	if got := receiptNumberDisplay(receipt, settings); got != "0004-00000043" {
		t.Fatalf("receiptNumberDisplay without provider id = %q, want 0004-00000043", got)
	}
}

// RG 5003/2021 art. 20: a class A document issued to a monotributista carries the
// credit legend; the same document to a responsable inscripto does not.
func TestRenderReceiptPDFMonotributoCreditLegend(t *testing.T) {
	for _, tc := range []struct {
		receiptType, condition string
		want                   bool
	}{
		{"factura_a", "monotributo", true},
		{"nota_de_credito_a", "monotributo", true},
		{"factura_a", "responsable_inscripto", false},
		{"factura_b", "monotributo", false},
	} {
		receipt, business, settings := authorizedFacturaCFixture()
		receipt.ReceiptType = tc.receiptType
		receipt.CustomerDocType = strptr("CUIT")
		receipt.CustomerDocNumber = strptr("20111111112")
		receipt.CustomerTaxCondition = strptr(tc.condition)
		out, err := renderReceiptPDFWithCompression(receipt, business, settings, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := bytes.Contains(out, []byte("discriminado en el presente comprobante")); got != tc.want {
			t.Errorf("%s to %s: legend present = %v, want %v", tc.receiptType, tc.condition, got, tc.want)
		}
	}
}

// The receipt must print the condition declared to ARCA: a class B customer who
// declared monotributo or responsable inscripto without a CUIT/CUIL went out as
// consumidor final.
func TestRenderReceiptPDFPrintsDeclaredCustomerCondition(t *testing.T) {
	for _, tc := range []struct {
		receiptType, docType, docNumber, condition, want string
	}{
		{"factura_b", "", "", "monotributo", "Consumidor Final"},
		{"factura_b", "DNI", "12345678", "responsable_inscripto", "Consumidor Final"},
		{"nota_de_credito_b", "", "", "monotributo", "Consumidor Final"},
		{"factura_b", "", "", "exento", "IVA Sujeto Exento"},
		{"factura_b", "CUIT", "20111111112", "monotributo", "Responsable Monotributo"},
		{"factura_a", "CUIT", "20111111112", "monotributo", "Responsable Monotributo"},
		{"factura_c", "", "", "monotributo", "Responsable Monotributo"},
	} {
		receipt, business, settings := authorizedFacturaCFixture()
		receipt.ReceiptType = tc.receiptType
		receipt.CustomerDocType, receipt.CustomerDocNumber = nil, nil
		if tc.docType != "" {
			receipt.CustomerDocType, receipt.CustomerDocNumber = strptr(tc.docType), strptr(tc.docNumber)
		}
		receipt.CustomerTaxCondition = strptr(tc.condition)
		out, err := renderReceiptPDFWithCompression(receipt, business, settings, false)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(out, []byte("Condicion frente al IVA: "+tc.want)) {
			t.Errorf("%s doc %q to %s: PDF does not declare %q", tc.receiptType, tc.docType, tc.condition, tc.want)
		}
	}
}

// An invoice issued after 21:00 in Argentina is already tomorrow in UTC. The PDF
// must carry the Argentine date, like the QR and the authorization.
func TestIssueDateDisplayUsesArgentineDate(t *testing.T) {
	at := time.Date(2027, 1, 1, 0, 40, 0, 0, time.UTC)
	require.Equal(t, "31/12/2026", issueDateDisplay(database.FiscalReceipt{IssuedAt: &at}))
	require.Equal(t, "31/12/2026", issueDateDisplay(database.FiscalReceipt{CreatedAt: at}))

	// A date adopted from the authority is Argentine midnight, stored in UTC.
	adopted := time.Date(2026, 12, 31, 3, 0, 0, 0, time.UTC)
	require.Equal(t, "31/12/2026", issueDateDisplay(database.FiscalReceipt{IssuedAt: &adopted}))

	// The CAE expiry is stored as midnight UTC of its date and must not shift.
	expiry := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	require.Equal(t, "10/01/2027", caeExpiryDisplay(database.FiscalReceipt{AuthExpiresAt: &expiry}))
}

// The PDF prints the split that was declared, not 21% of the total.
func TestReceiptAmountsPrintDeclaredSplit(t *testing.T) {
	receipt := database.FiscalReceipt{ReceiptType: "factura_b", TotalAmountCents: 12550}
	receipt.RawRequest = display.DeclaredSplit{VATRate: 10.5, NetCents: 10000, VATCents: 1050, ExemptCents: 1500}.RawRequest()
	split := declaredAmounts(receipt)
	require.Equal(t, []int64{10000, 1050, 1500}, []int64{split.NetCents, split.VATCents, split.ExemptCents})

	// Not stored: the PDF makes no tax up and points at the original.
	receipt.RawRequest = nil
	require.Nil(t, declaredAmounts(receipt))
	for _, receiptType := range []string{"factura_a", "factura_b"} {
		old, business, settings := complianceTestReceipt(receiptType)
		old.RawRequest = nil
		pdf, err := renderReceiptPDFWithCompression(old, business, settings, false)
		require.NoError(t, err)
		require.Contains(t, string(pdf), "ver comprobante original")
		require.Contains(t, string(pdf), "ARS 1.210,00")
		require.NotContains(t, string(pdf), "ARS 210,00")
		require.NotContains(t, string(pdf), "ARS 1.000,00")
	}
	receipt.ReceiptType = "factura_c"
	require.Equal(t, &display.DeclaredSplit{NetCents: 12550}, declaredAmounts(receipt), "class C has no tax")
}

// The PDF names the tax id that issued the invoice, also after the venue changed it.
func TestRenderReceiptPDFKeepsTheIssuingTaxID(t *testing.T) {
	receipt, business, settings := authorizedFacturaCFixture()
	receipt.IssuerTaxID = strptr("20123456789")
	out, err := renderReceiptPDFWithCompression(receipt, business, settings, false)
	if err != nil {
		t.Fatal(err)
	}
	if body := string(out); !strings.Contains(body, "20123456789") || strings.Contains(body, "30712345678") {
		t.Error("the PDF must name the issuing CUIT, not the current one")
	}
}
