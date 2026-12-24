package ar

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/fiscal"
	"github.com/stdevmac/payverge/backend/internal/fiscal/display"

	"github.com/stretchr/testify/require"
)

// The amounts a factura declares travel with the result, so its credit note can
// cancel exactly those whatever the venue's tax rate is by then.
func TestCreditNoteUsesTheRateTheFacturaDeclared(t *testing.T) {
	issue := validIssueInput()
	issue.Business.TaxRate = 21
	issue.TotalAmountCents = 13100
	issue.Bill = database.Bill{Subtotal: 10000, TaxAmount: 2100, ServiceFeeAmount: 1000, TotalAmount: 13100}
	client := &fakeWSFEClient{}
	issued, err := NewProvider(client, 20123456789).IssueReceipt(context.Background(), issue)
	require.NoError(t, err)
	want := display.DeclaredSplit{VATRate: 21, NetCents: 10000, VATCents: 2100, ExemptCents: 1000}
	require.Equal(t, &want, issued.Declared)

	credit := validCreditNoteInputWithSettings()
	credit.OriginalReceipt.TotalAmountCents = 13100
	credit.OriginalReceipt.RawRequest = issued.Declared.RawRequest()
	result, err := NewProvider(client, 20123456789).IssueCreditNote(context.Background(), credit)
	require.NoError(t, err)
	require.Equal(t, &want, result.Declared)
	require.Zero(t, client.compHit, "the stored split needs no lookup")
}

// A receipt issued before the split was stored reads it from AFIP's copy.
func TestOriginalSplit_OldReceiptReadsAFIPsCopy(t *testing.T) {
	credit := validCreditNoteInputWithSettings()
	credit.OriginalReceipt.RawRequest = nil
	credit.OriginalReceipt.ProviderReceiptID = stringPtr("6-9-7")
	client := &fakeWSFEClient{compResp: &CompConsultarResponse{
		Resultado: "A", CAE: "70123456789012",
		ImpNeto: "100.00", ImpIVA: "10.50", ImpOpEx: "10.50", AlicuotaIDs: []int{4},
	}}
	split, err := NewProvider(client, 20123456789).originalSplit(context.Background(), credit)
	require.NoError(t, err)
	require.Equal(t, &display.DeclaredSplit{VATRate: 10.5, NetCents: 10000, VATCents: 1050, ExemptCents: 1050}, split)
	require.Equal(t, []int64{7}, client.compNumbers)
}

// Without a trustworthy split the credit note is refused, never guessed.
func TestIssueCreditNote_UnknownSplitIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		resp      *CompConsultarResponse
		permanent bool
	}{
		"voucher not found":    {&CompConsultarResponse{Resultado: ""}, false},
		"no amounts":           {&CompConsultarResponse{Resultado: "A"}, true},
		"other total":          {&CompConsultarResponse{Resultado: "A", ImpNeto: "50.00", ImpIVA: "10.50", AlicuotaIDs: []int{5}}, true},
		"tax without its rate": {&CompConsultarResponse{Resultado: "A", ImpNeto: "100.00", ImpIVA: "21.00"}, true},
		"unknown rate id":      {&CompConsultarResponse{Resultado: "A", ImpNeto: "100.00", ImpIVA: "21.00", AlicuotaIDs: []int{77}}, true},
		"two rates":            {&CompConsultarResponse{Resultado: "A", ImpNeto: "100.00", ImpIVA: "21.00", AlicuotaIDs: []int{4, 5}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			credit := validCreditNoteInputWithSettings()
			credit.OriginalReceipt.RawRequest = nil
			client := &fakeWSFEClient{compResp: tc.resp}
			_, err := NewProvider(client, 20123456789).IssueCreditNote(context.Background(), credit)
			require.Error(t, err)
			require.Equal(t, tc.permanent, errors.Is(err, fiscal.ErrPermanent), "%v", err)
			require.Empty(t, client.requestNumbers, "nothing may be sent")
		})
	}
}

// A voucher adopted on retry keeps the split of the attempt AFIP authorized, not
// the one today's rate gives. When AFIP omits the amounts nothing is stored.
func TestAdoptedVoucherKeepsAFIPsSplit(t *testing.T) {
	input := validIssueInput()
	input.Business.TaxRate = 10.5
	input.AttemptedProviderReceiptID = "6-3-42"
	resp := CompConsultarResponse{
		Resultado: "A", CAE: "70123456789012", ReceiptNumber: 42, ImpTotal: "100.00",
		ImpNeto: "82.64", ImpIVA: "17.36", AlicuotaIDs: []int{5},
	}
	result, err := NewProvider(&fakeWSFEClient{compResp: &resp}, 20123456789).IssueReceipt(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, &display.DeclaredSplit{VATRate: 21, NetCents: 8264, VATCents: 1736}, result.Declared)

	resp.ImpNeto, resp.ImpIVA = "", ""
	result, err = NewProvider(&fakeWSFEClient{compResp: &resp}, 20123456789).IssueReceipt(context.Background(), input)
	require.NoError(t, err)
	require.Nil(t, result.Declared)
}

func TestWSFECompConsultar_ParsesDeclaredSplit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `<Envelope><Body><FECompConsultarResponse><FECompConsultarResult><ResultGet>
<Resultado>A</Resultado><ImpTotal>120.50</ImpTotal><ImpTotConc>0</ImpTotConc><ImpNeto>100</ImpNeto><ImpOpEx>10</ImpOpEx><ImpTrib>0</ImpTrib><ImpIVA>10.5</ImpIVA>
<Iva><AlicIva><Id>4</Id><BaseImp>100</BaseImp><Importe>10.5</Importe></AlicIva></Iva>
</ResultGet></FECompConsultarResult></FECompConsultarResponse></Body></Envelope>`)
	}))
	defer srv.Close()
	resp, err := newTestWSFEClient(srv.URL).CompConsultar(context.Background(), 20111111112, 3, 6, 43)
	require.NoError(t, err)
	split, ok := consultedSplit(resp, 12050)
	require.True(t, ok)
	require.Equal(t, display.DeclaredSplit{VATRate: 10.5, NetCents: 10000, VATCents: 1050, ExemptCents: 1000}, split)
}
