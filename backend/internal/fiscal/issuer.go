package fiscal

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/stdevmac/payverge/backend/internal/database"
)

const environmentProduction = "production"

// ErrVoucherOwnerUnknown is returned when a stored invoice has the same number
// as a voucher at the authority, but nothing tells whether it is that voucher.
var ErrVoucherOwnerUnknown = fmt.Errorf("the owner of the voucher is unknown: %w", ErrPermanent)

// VoucherIssuer is the environment and tax id a voucher is numbered under, next
// to its type and point of sale.
type VoucherIssuer struct {
	Environment string
	TaxID       string
}

func issuerOf(settings database.BusinessFiscalSettings) VoucherIssuer {
	issuer := VoucherIssuer{Environment: "sandbox"}
	// Providers send everything that is not production to the test system.
	if NormalizeEnvironment(settings.Environment) == environmentProduction {
		issuer.Environment = environmentProduction
	}
	issuer.TaxID = NormalizeTaxID(settings.TaxID)
	return issuer
}

// NormalizeEnvironment returns the environment as the settings store it.
func NormalizeEnvironment(environment string) string {
	return strings.ToLower(strings.TrimSpace(environment))
}

// NormalizeTaxID drops the separators, so "30-12345678-9" is "30123456789".
func NormalizeTaxID(taxID string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) || unicode.IsLetter(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, taxID)
}

type issuerMatch int

const (
	issuerUnknown issuerMatch = iota
	issuerSame
	issuerOther
)

// match compares the stored environment and tax id of a voucher with i.
func (i VoucherIssuer) match(environment, taxID *string) issuerMatch {
	switch {
	case environment != nil && *environment != i.Environment,
		taxID != nil && *taxID != i.TaxID:
		return issuerOther
	case environment == nil || taxID == nil:
		return issuerUnknown
	default:
		return issuerSame
	}
}

// isTestVoucher reports a voucher known to be from the test system, which is not
// a legal document.
func isTestVoucher(environment *string) bool {
	return environment != nil && *environment != environmentProduction
}

// dropTestAttempt forgets a number that was sent to the test system before the
// setup changed: it is no legal document, and another voucher may have the same
// number under the current setup.
func dropTestAttempt(job *database.FiscalJob, issuer VoucherIssuer) {
	if issuer.match(job.AttemptedEnvironment, job.AttemptedIssuerTaxID) == issuerOther &&
		isTestVoucher(job.AttemptedEnvironment) {
		job.AttemptedProviderReceiptID = nil
		job.AttemptedEnvironment = nil
		job.AttemptedIssuerTaxID = nil
	}
}

// attemptUnderOtherIssuer stops a job whose recorded number was sent to
// production under a setup that has changed since. The voucher may exist there
// and can no longer be looked up, so a new number could duplicate it.
func attemptUnderOtherIssuer(job database.FiscalJob, issuer VoucherIssuer) *JobOutcome {
	attempted := attemptedProviderReceiptID(job)
	if attempted == "" || issuer.match(job.AttemptedEnvironment, job.AttemptedIssuerTaxID) != issuerOther {
		return nil
	}
	return &JobOutcome{
		TerminalStatus: database.FiscalStatusFailedPermanent,
		ErrorCode:      "attempt_under_other_issuer",
		ErrorMessage: fmt.Sprintf("voucher %s may have been authorized for tax id %s in production before the invoice setup changed; "+
			"look it up there, or put the earlier setup back and retry", attempted, strValue(job.AttemptedIssuerTaxID)),
	}
}

// unverifiedAttempt describes a number recorded without its environment and
// issuer. It is nil when there is none or when they are known.
func unverifiedAttempt(job database.FiscalJob, settings database.BusinessFiscalSettings) *UnverifiedAttempt {
	if attemptedProviderReceiptID(job) == "" ||
		issuerOf(settings).match(job.AttemptedEnvironment, job.AttemptedIssuerTaxID) != issuerUnknown {
		return nil
	}
	return &UnverifiedAttempt{Since: job.CreatedAt, SetupChanged: setupChangedSince(settings, job.CreatedAt)}
}

func setupChangedSince(settings database.BusinessFiscalSettings, at time.Time) bool {
	return settings.UpdatedAt.After(at)
}

// invoiceUnderOtherIssuer refuses to credit an invoice that was issued under
// another setup: the note would refer to a different voucher. A test invoice
// needs no credit note.
func invoiceUnderOtherIssuer(original database.FiscalReceipt, issuer VoucherIssuer) *JobOutcome {
	if issuer.match(original.Environment, original.IssuerTaxID) != issuerOther {
		return nil
	}
	if isTestVoucher(original.Environment) {
		return &JobOutcome{
			TerminalStatus: database.FiscalStatusCancelled,
			ErrorCode:      "test_invoice",
			ErrorMessage:   "the invoice was issued in the test system before the invoice setup changed, so it needs no credit note",
		}
	}
	return &JobOutcome{
		TerminalStatus: database.FiscalStatusFailedPermanent,
		ErrorCode:      "invoice_under_other_issuer",
		ErrorMessage: fmt.Sprintf("the invoice was issued by tax id %s in production, which is not the current invoice setup; "+
			"issue the credit note by hand, or put the earlier setup back and retry", strValue(original.IssuerTaxID)),
	}
}
