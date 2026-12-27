package database

import (
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
)

// PaymentMethodMercadoPagoRounding marks the cents Mercado Pago cannot charge in
// a currency without decimals. They belong to the payment beside them.
const PaymentMethodMercadoPagoRounding = "mercadopago_rounding"

// mercadoPagoRoundingPrefix starts the internal reference of a rounding row.
const mercadoPagoRoundingPrefix = "plugin_mp_dust_"

// MercadoPagoRoundingReference is the reference of the rounding row that belongs
// to a Mercado Pago payment.
func MercadoPagoRoundingReference(paymentID string) string {
	return mercadoPagoRoundingPrefix + paymentID
}

// BillTender is one payment the venue holds on a bill, tip included and without
// what was refunded.
type BillTender struct {
	Method      string
	AmountCents int64
	// Reference is the transaction of a chain or provider payment, else empty.
	Reference string
	PaidAt    time.Time
}

// ListBillTenders returns the payments the venue holds on a bill, oldest first.
// A provider checkout is counted by its payment, not by its attempt too.
func ListBillTenders(tx *gorm.DB, billID uint) ([]BillTender, error) {
	type row struct {
		Method      string
		AmountCents int64
		Reference   string
		ConfirmedAt *time.Time
		CreatedAt   time.Time
	}
	var payments, staffPayments []row
	if err := tx.Model(&Payment{}).
		Select("payment_method AS method, amount + tip_amount AS amount_cents, tx_hash AS reference, confirmed_at, created_at").
		Where("bill_id = ? AND status = ?", billID, PaymentStatusConfirmed).
		Order("id").Scan(&payments).Error; err != nil {
		return nil, err
	}
	// Older staff payments have the amount only.
	if err := tx.Model(&AlternativePayment{}).
		Select("payment_method AS method, CASE WHEN bill_amount_cents > 0 OR tip_amount_cents > 0 THEN bill_amount_cents + tip_amount_cents ELSE amount END AS amount_cents, confirmed_at, created_at").
		Where("bill_id = ? AND status = ? AND payment_method IN ?", billID, AltPaymentStatusConfirmed, billManagedAlternativePaymentMethods).
		Order("id").Scan(&staffPayments).Error; err != nil {
		return nil, err
	}
	tenders := make([]BillTender, 0, len(payments)+len(staffPayments))
	for _, payment := range append(payments, staffPayments...) {
		tender := BillTender{Method: payment.Method, AmountCents: payment.AmountCents, Reference: payment.Reference, PaidAt: payment.CreatedAt}
		if payment.ConfirmedAt != nil {
			tender.PaidAt = *payment.ConfirmedAt
		}
		if tender.Method == PaymentMethodMercadoPagoRounding {
			tender.Method = "mercadopago"
			// The transaction people can look up is that payment's.
			if id, ok := strings.CutPrefix(tender.Reference, mercadoPagoRoundingPrefix); ok {
				tender.Reference = "plugin_" + id
			}
		}
		tenders = append(tenders, tender)
	}
	slices.SortStableFunc(tenders, func(a, b BillTender) int { return a.PaidAt.Compare(b.PaidAt) })
	return tenders, nil
}
