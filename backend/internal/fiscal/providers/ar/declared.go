package ar

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/stdevmac/payverge/backend/internal/fiscal"
	"github.com/stdevmac/payverge/backend/internal/fiscal/display"
)

// alicuotaRates is the inverse of vatAlicuotaID.
var alicuotaRates = map[int]float64{3: 0, 4: 10.5, 5: 21, 6: 27, 8: 5, 9: 2.5}

// declaredSplit is the split this payload declares to AFIP.
func (p *WSFEPayload) declaredSplit() display.DeclaredSplit {
	return display.DeclaredSplit{
		VATRate:     alicuotaRates[p.IVAAlicuotaID],
		NetCents:    p.NetCents,
		VATCents:    p.VATCents,
		ExemptCents: p.OpExCents,
	}
}

// adoptDeclared makes the payload describe an adopted voucher. The rate or the
// bill may have changed since the attempt that AFIP authorized.
func (p *WSFEPayload) adoptDeclared(recon *CompConsultarResponse) {
	split, ok := consultedSplit(recon, p.TotalCents)
	if !ok {
		p.splitUnknown = true
		return
	}
	p.NetCents, p.VATCents, p.OpExCents = split.NetCents, split.VATCents, split.ExemptCents
	p.IVAAlicuotaID = vatAlicuotaID(split.VATRate)
}

// consultedSplit reads the declared split from AFIP's copy of a voucher. ok is
// false when the amounts are missing or do not add up to totalCents.
func consultedSplit(recon *CompConsultarResponse, totalCents int64) (split display.DeclaredSplit, ok bool) {
	if recon == nil || len(recon.AlicuotaIDs) > 1 {
		return split, false
	}
	for _, field := range []struct {
		raw   string
		cents *int64
	}{{recon.ImpNeto, &split.NetCents}, {recon.ImpIVA, &split.VATCents}, {recon.ImpOpEx, &split.ExemptCents}} {
		if strings.TrimSpace(field.raw) == "" {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(field.raw), 64)
		if err != nil {
			return split, false
		}
		*field.cents = int64(math.Round(v * 100))
	}
	if split.Total() != totalCents {
		return split, false
	}
	if split.VATCents == 0 {
		return split, true // no IVA line, so no rate to mirror
	}
	if len(recon.AlicuotaIDs) == 0 {
		return split, false
	}
	split.VATRate, ok = alicuotaRates[recon.AlicuotaIDs[0]]
	return split, ok && split.VATRate > 0
}

// originalSplit returns the split the credited factura was declared with: the
// one stored on the receipt, or AFIP's copy of the voucher for receipts issued
// before it was stored. It never falls back to today's rate, because a refused
// credit note can be repeated and a wrong one is a legal document.
//
// A receipt without its environment and issuer is always looked up: after a
// change of setup the same number can be another voucher, so the CAE must match.
func (p *Provider) originalSplit(ctx context.Context, input fiscal.CreditNoteInput) (*display.DeclaredSplit, error) {
	original := input.OriginalReceipt
	known := display.StoredDeclaredSplit(original.RawRequest, original.TotalAmountCents)
	if known == nil && strings.EqualFold(strings.TrimSpace(original.ReceiptType), "factura_c") {
		known = &display.DeclaredSplit{NetCents: original.TotalAmountCents}
	}
	issuerKnown := original.Environment != nil && original.IssuerTaxID != nil
	if known != nil && issuerKnown {
		return known, nil
	}
	cuit, err := parseFixedDigits(input.Settings.TaxID, 11)
	if err != nil {
		return nil, fmt.Errorf("invalid CUIT: %w", fiscal.ErrPermanent)
	}
	typeCode, pos, number, err := originalVoucher(input)
	if err != nil {
		return nil, err
	}
	recon, err := p.client.CompConsultar(ctx, cuit, int64(pos), int64(typeCode), number)
	if err == nil && recon == nil {
		err = errors.New("empty response")
	}
	if err != nil {
		return nil, fmt.Errorf("read original voucher %d: %w", number, err)
	}
	if strings.ToUpper(strings.TrimSpace(recon.Resultado)) != "A" {
		return nil, fmt.Errorf("AFIP did not return original voucher %d, so its tax rate is unknown", number)
	}
	if stored := strings.TrimSpace(derefString(original.AuthCode)); !issuerKnown && (stored == "" || stored != strings.TrimSpace(recon.CAE)) {
		return nil, fmt.Errorf("voucher %d at AFIP has another CAE than the stored invoice, so the invoice was issued under an earlier setup; issue the credit note by hand: %w",
			number, fiscal.ErrPermanent)
	}
	if known != nil {
		return known, nil
	}
	split, ok := consultedSplit(recon, original.TotalAmountCents)
	if !ok {
		return nil, fmt.Errorf("the tax split of original voucher %d at AFIP does not match the stored invoice; issue the credit note by hand: %w",
			number, fiscal.ErrPermanent)
	}
	return &split, nil
}
