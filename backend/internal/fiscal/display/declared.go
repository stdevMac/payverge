package display

import "encoding/json"

// declaredKey is where fiscal_receipts.raw_request keeps the declared amounts.
const declaredKey = "declared"

// DeclaredSplit is how a voucher's total was declared to the tax authority.
// Credit notes, the PDF and the printed ticket read it instead of working the
// tax out again: the venue's rate and the bill can change after issuing.
type DeclaredSplit struct {
	VATRate     float64 `json:"vat_rate"`
	NetCents    int64   `json:"net_cents"`
	VATCents    int64   `json:"vat_cents"`
	ExemptCents int64   `json:"exempt_cents"`
}

// Total is the voucher total the split adds up to.
func (d DeclaredSplit) Total() int64 { return d.NetCents + d.VATCents + d.ExemptCents }

// RawRequest wraps the split for fiscal_receipts.raw_request.
func (d DeclaredSplit) RawRequest() map[string]interface{} {
	return map[string]interface{}{declaredKey: d}
}

// StoredDeclaredSplit reads back what RawRequest stored. It is nil for receipts
// issued before the split was kept, and when it does not add up to totalCents.
func StoredDeclaredSplit(rawRequest map[string]interface{}, totalCents int64) *DeclaredSplit {
	stored, ok := rawRequest[declaredKey]
	if !ok {
		return nil
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		return nil
	}
	var split DeclaredSplit
	if err := json.Unmarshal(encoded, &split); err != nil || split.Total() != totalCents {
		return nil
	}
	return &split
}

// SeeOriginalInvoice stands in for amounts that were declared but not stored.
const SeeOriginalInvoice = "ver comprobante original"

// ContainedVAT is the "IVA Contenido" of the consumer transparency legend.
func ContainedVAT(split *DeclaredSplit) string {
	if split == nil {
		return SeeOriginalInvoice
	}
	return FormatARS(split.VATCents)
}
