package handlers

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/logger"
	"github.com/stdevmac/payverge/backend/internal/money"
	"github.com/stdevmac/payverge/backend/internal/services/print/formatters"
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
		lineCents := money.CentsFromMajor(item.Subtotal)
		if lineCents == 0 {
			// Old rows may not carry a subtotal.
			options := make([]money.OptionSurcharge, len(item.Options))
			for i, option := range item.Options {
				options[i].PriceChange = option.PriceChange
			}
			lineCents = money.LineSubtotalCents(item.ItemType, item.Price, item.Quantity, options, item.Subtotal)
		}
		lines = append(lines, map[string]interface{}{
			"name":       item.Name,
			"quantity":   item.Quantity,
			"line_total": receiptEmailMoney(lineCents, currency),
		})
	}
	return lines
}

// receiptEmailCharges returns the lines that lead from the items to the bill
// total: tax, service fee, delivery fee, driver tip and points discount, each
// only when there is one. Best-effort: without them the receipt still has its
// items and total.
func receiptEmailCharges(db *gorm.DB, billID uint, currency, language string) []map[string]interface{} {
	var bill database.Bill
	if err := db.Select("id", "subtotal", "tax_amount", "service_fee_amount", "loyalty_discount_cents", "total_amount").
		First(&bill, billID).Error; err != nil {
		logger.Logger.Warnf("Receipt email charges for bill %d: %v", billID, err)
		return nil
	}
	gross := bill.Subtotal + bill.TaxAmount + bill.ServiceFeeAmount
	var fee, tip int64
	if bill.TotalAmount > database.NetBillTotalCents(gross, bill.LoyaltyDiscountCents) {
		var delivery database.DeliveryOrder
		if err := db.Select("id", "delivery_fee", "driver_tip").Where("bill_id = ?", billID).
			Order("id DESC").Limit(1).Find(&delivery).Error; err != nil {
			logger.Logger.Warnf("Receipt email delivery charges for bill %d: %v", billID, err)
		}
		fee, tip = database.SplitDeliveryCharges(&bill, delivery.DeliveryFee, delivery.DriverTip)
	}
	var discount int64
	if bill.LoyaltyDiscountCents > 0 {
		discount = max(gross+fee+tip-bill.TotalAmount, 0)
	}
	taxLabel, serviceLabel, feeLabel, tipLabel, loyaltyLabel := formatters.ChargeLabels(language)
	var lines []map[string]interface{}
	for _, charge := range []struct {
		label string
		cents int64
	}{
		{taxLabel, bill.TaxAmount}, {serviceLabel, bill.ServiceFeeAmount},
		{feeLabel, fee}, {tipLabel, tip}, {loyaltyLabel, -discount},
	} {
		if charge.cents != 0 {
			lines = append(lines, map[string]interface{}{
				"name": charge.label, "quantity": "", "line_total": receiptEmailMoney(charge.cents, currency),
			})
		}
	}
	return lines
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
