package database

import "time"

// PaymentAdjustmentKind says why a provider changed a settled payment.
type PaymentAdjustmentKind string

const (
	PaymentAdjustmentRefund     PaymentAdjustmentKind = "refund"
	PaymentAdjustmentDispute    PaymentAdjustmentKind = "dispute"
	PaymentAdjustmentDisputeWon PaymentAdjustmentKind = "dispute_won"
)

// PaymentAdjustment dates a change that lowered or restored Payment.Amount and
// Payment.TipAmount in place: a partial provider refund, a dispute, or a dispute
// that was won. It is written in the transaction that changes the payment.
//
// The amounts are signed: negative for money that left, positive for money that
// came back. Payment.Amount stays what is left, so what was sold is always
//
//	Payment.Amount - SUM(AmountCents)
//
// A full reversal keeps the amount on the payment and is dated by
// Payment.ReversedAt; it gets no row here. Neither do changes from before
// migration 000003, whose date is not known.
type PaymentAdjustment struct {
	ID          uint                  `gorm:"primaryKey"`
	BusinessID  uint                  `gorm:"not null;index:idx_payment_adjustments_business_occurred,priority:1"`
	BillID      uint                  `gorm:"not null;index"`
	PaymentID   uint                  `gorm:"not null;index"`
	Kind        PaymentAdjustmentKind `gorm:"size:32;not null"`
	AmountCents int64                 `gorm:"not null;default:0"`
	TipCents    int64                 `gorm:"not null;default:0"`
	// ProviderReference is the provider's refund, dispute or event id, if known.
	ProviderReference *string   `gorm:"size:255"`
	OccurredAt        time.Time `gorm:"not null;index:idx_payment_adjustments_business_occurred,priority:2"`
	CreatedAt         time.Time `gorm:"not null"`
}
