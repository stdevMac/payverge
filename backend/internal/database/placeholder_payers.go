package database

import (
	"slices"
	"strings"
)

// PlaceholderPayerAddrs are the payer values stored when nobody named the
// payer: card and wallet providers, guest checkouts, staff entries and rounding.
// They are not customers. Cash shares of a split bill use
// billSplitAlternativePaymentParticipantAddrPrefix with a number after it.
var PlaceholderPayerAddrs = []string{
	"plugin", "system", "counter", "guest", "0xguest", "crypto_guest",
	"cross_chain_guest", "split_guest", "staff_manual",
}

// IsPlaceholderPayer tells whether a stored payer names nobody.
func IsPlaceholderPayer(payer string) bool {
	payer = strings.ToLower(strings.TrimSpace(payer))
	return slices.Contains(PlaceholderPayerAddrs, payer) ||
		strings.HasPrefix(payer, billSplitAlternativePaymentParticipantAddrPrefix)
}

// NamedPayerSQL is column, or an empty string for the payers IsPlaceholderPayer
// matches.
func NamedPayerSQL(column string) string {
	payer := "LOWER(TRIM(COALESCE(" + column + ", '')))"
	return "CASE WHEN " + payer + " IN ('" + strings.Join(PlaceholderPayerAddrs, "', '") +
		"') OR " + payer + " LIKE '" + billSplitAlternativePaymentParticipantAddrPrefix +
		"%' THEN '' ELSE COALESCE(" + column + ", '') END"
}

// WalletPayerSQL is column when it holds a wallet address, else an empty string.
// A cash or card payment keeps placeholders, guest sessions and provider orders
// in the same column.
func WalletPayerSQL(column string) string {
	return "CASE WHEN LENGTH(TRIM(COALESCE(" + column + ", ''))) = 42 AND LOWER(" + column +
		") LIKE '0x%' THEN " + column + " ELSE '' END"
}
