package handlers

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/logger"
	"github.com/stdevmac/payverge/backend/internal/money"
)

// i18n Batch C (C2-lite): formatting helpers for the guest payment-receipt /
// thank-you emails. The template FAMILY (eng/es/es_ar) is already selected by
// the emails package from the language tag; these helpers make the VALUES the
// templates render verbatim (payment_date, line_total, total_amount) match
// that family and the business currency.

// spanishMonths are the lowercase month names used in the Spanish
// "8 de julio de 2026" date convention.
var spanishMonths = [12]string{
	"enero", "febrero", "marzo", "abril", "mayo", "junio",
	"julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre",
}

// receiptEmailLanguageIsSpanish reports whether a business default-language
// tag resolves to the Spanish email family (es or es_ar). Mirrors the tolerant
// spellings the emails template manager accepts (es, es-AR, es_ar, ES…).
func receiptEmailLanguageIsSpanish(language string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(language)), "es")
}

// receiptEmailDate renders the receipt timestamp for the email's language
// family: English keeps the historical "January 2, 2006 at 3:04 PM" layout;
// the Spanish families use "2 de enero de 2006, 15:04" (24h).
func receiptEmailDate(t time.Time, language string) string {
	if receiptEmailLanguageIsSpanish(language) {
		return fmt.Sprintf("%d de %s de %d, %02d:%02d",
			t.Day(), spanishMonths[t.Month()-1], t.Year(), t.Hour(), t.Minute())
	}
	return t.Format("January 2, 2006 at 3:04 PM")
}

// receiptEmailMoney renders a stored "cents" amount (major units ×100 for ALL
// currencies) in the business currency with its real minor-unit count —
// "USD 24.00", "ARS 1500.00", "JPY 1000" — mirroring formatDeliveryMoney and
// the provider boundary (money.MajorUnitString). Never a hardcoded "$".
func receiptEmailMoney(cents int64, currency string) string {
	c := strings.ToUpper(strings.TrimSpace(currency))
	if c == "" {
		c = "USD"
	}
	return c + " " + money.MajorUnitString(cents, c)
}

// receiptEmailItems builds the receipt lines from bill items. Item.Price leaves
// out paid options and bundle contents keep their full menu price, so each line
// shows its subtotal and bundle contents are left out: the lines then add up to
// the bill subtotal.
func receiptEmailItems(items []database.BillItem, currency string) []map[string]interface{} {
	lines := make([]map[string]interface{}, 0, len(items))
	for _, item := range items {
		if money.IsInformationalBillLine(item.ItemType) {
			continue
		}
		lines = append(lines, map[string]interface{}{
			"name":       item.Name,
			"quantity":   item.Quantity,
			"line_total": receiptEmailMoney(receiptLineCents(item), currency),
		})
	}
	return lines
}

func receiptLineCents(item database.BillItem) int64 {
	if lineCents := money.CentsFromMajor(item.Subtotal); lineCents != 0 {
		return lineCents
	}
	// Old rows may not carry a subtotal.
	options := make([]money.OptionSurcharge, len(item.Options))
	for i, option := range item.Options {
		options[i].PriceChange = option.PriceChange
	}
	return money.LineSubtotalCents(item.ItemType, item.Price, item.Quantity, options, item.Subtotal)
}

// receiptEmailRows builds every row of the receipt and its total: the items,
// then each charge that is not zero (see SendPaymentReceiptEmail), so that the
// rows add up to the total. The tip is paid on top of the bill total, so it is
// part of both. bill needs all its amounts.
func receiptEmailRows(db *gorm.DB, bill *database.Bill, items []database.BillItem, currency string) ([]map[string]interface{}, string) {
	rows := receiptEmailItems(items, currency)
	add := func(charge string, cents int64) {
		if cents != 0 {
			rows = append(rows, map[string]interface{}{"charge": charge, "amount": receiptEmailMoney(cents, currency)})
		}
	}
	var subtotal int64
	if len(rows) == 0 {
		subtotal = bill.Subtotal
		add("subtotal", subtotal)
	}
	for _, item := range items {
		if !money.IsInformationalBillLine(item.ItemType) {
			subtotal += receiptLineCents(item)
		}
	}
	gross := subtotal + bill.TaxAmount + bill.ServiceFeeAmount
	net := database.NetBillTotalCents(gross, bill.LoyaltyDiscountCents)
	add("tax", bill.TaxAmount)
	add("service_fee", bill.ServiceFeeAmount)

	// The bill has no field for the delivery fee and the driver tip: they are only
	// in its total.
	rest := bill.TotalAmount - net
	if rest > 0 && db != nil {
		var deliveries []database.DeliveryOrder
		if err := db.Select("id", "status", "delivery_fee", "driver_tip").
			Where("bill_id = ?", bill.ID).Order("id").Find(&deliveries).Error; err != nil {
			logger.Logger.Warnf("Receipt of bill %d: failed to load delivery charges: %v", bill.ID, err)
		}
		// A merged check can carry several deliveries. One called off before the
		// payment is no longer in the total, one called off later still is: live
		// ones come first, called-off ones only explain what is left.
		var fee, tip int64
		for _, calledOff := range []bool{false, true} {
			for _, d := range deliveries {
				if (d.Status == database.DeliveryStatusCancelled || d.Status == database.DeliveryStatusFailed) != calledOff {
					continue
				}
				f := min(d.DeliveryFee, rest)
				t := min(d.DriverTip, rest-f)
				fee, tip, rest = fee+f, tip+t, rest-f-t
			}
		}
		add("delivery_fee", fee)
		add("driver_tip", tip)
	}
	add("other", rest)
	add("loyalty_discount", net-gross)
	add("tip", bill.TipAmount)
	return rows, receiptEmailMoney(bill.TotalAmount+bill.TipAmount, currency)
}

// receiptPaymentTime is when the bill was paid, for a receipt that is asked for
// later.
func receiptPaymentTime(bill *database.Bill) time.Time {
	switch {
	case bill.SettledAt != nil:
		return *bill.SettledAt
	case bill.ClosedAt != nil:
		return *bill.ClosedAt
	}
	return time.Now()
}
