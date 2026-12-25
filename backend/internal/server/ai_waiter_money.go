package server

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/currency"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"

	"github.com/stdevmac/payverge/backend/internal/money"
)

// A line never ends between the sign and the amount.
const noBreakSpace = "\u00a0"

// spanishByCurrency mirrors SPANISH_BY_CURRENCY in
// frontend/src/utils/intlLocale.ts: plain Spanish follows the country of the
// currency, so that Mexico gets "$1,250.50" and Argentina "$ 1.250,50".
var spanishByCurrency = map[string]string{
	"ARS": "es-AR", "BOB": "es-BO", "CLP": "es-CL", "COP": "es-CO", "CRC": "es-CR",
	"DOP": "es-DO", "GTQ": "es-GT", "HNL": "es-HN", "MXN": "es-MX", "NIO": "es-NI",
	"PEN": "es-PE", "PYG": "es-PY", "UYU": "es-UY",
}

// Guest languages that write the sign after the amount: "12,50 €".
var signAfterAmount = map[string]bool{
	"es": true, "fr": true, "de": true, "it": true, "pl": true, "ru": true,
	"sv": true, "da": true, "no": true, "vi": true, "ar": true,
}

// Languages that put a space between the sign and the amount: "$ 1.250,50".
var spaceAfterSign = map[string]bool{
	"es-AR": true, "es-CO": true, "es-PY": true, "es-UY": true, "pt": true, "nl": true,
}

// waiterMoneyLabel writes an amount the way the menu beside the chat does:
// "ARS 3,000.00" in English and "$ 3.000,00" in Argentine Spanish. Digits stay
// Latin in every language.
func waiterMoneyLabel(cents int64, code, locale string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		code = "USD"
	}
	locale = strings.ReplaceAll(strings.TrimSpace(locale), "_", "-")
	if locale == "es" {
		if country, ok := spanishByCurrency[code]; ok {
			locale = country
		}
	}
	tag, err := language.Parse(locale + "-u-nu-latn")
	if err != nil {
		tag = language.English
	}
	printer := message.NewPrinter(tag)
	amount := printer.Sprint(number.Decimal(float64(cents)/100, number.Scale(money.DecimalDigits(code))))
	sign := code
	if unit, unitErr := currency.ParseISO(code); unitErr == nil {
		sign = strings.ReplaceAll(printer.Sprint(currency.Symbol(unit)), "￥", "¥")
	}
	if signAfterAmount[locale] {
		return amount + noBreakSpace + sign
	}
	last, _ := utf8.DecodeLastRuneInString(sign)
	if spaceAfterSign[locale] || sign == "S/" || unicode.IsLetter(last) {
		return sign + noBreakSpace + amount
	}
	return sign + amount
}
