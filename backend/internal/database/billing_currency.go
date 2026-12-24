package database

import "strings"

// BusinessBillingCurrency is the currency a venue's stored amounts are in:
// default_currency (menu prices, bills and charges use it), then
// display_currency for a venue that only set that one, then USD.
func BusinessBillingCurrency(business *Business) string {
	if business == nil {
		return DefaultDisplayCurrency
	}
	if code := strings.TrimSpace(business.DefaultCurrency); code != "" {
		return code
	}
	if code := strings.TrimSpace(business.DisplayCurrency); code != "" {
		return code
	}
	return DefaultDisplayCurrency
}
