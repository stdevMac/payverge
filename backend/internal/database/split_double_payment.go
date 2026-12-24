package database

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// ErrSplitShareDoublePaid: an online payment for a split share that somebody
// else already paid. It is recorded as reversed, so the caller must refund it.
var ErrSplitShareDoublePaid = errors.New("split share already paid by another payment")

// SplitShareDoublePaidReason is the tracker's resolution_reason of a double
// payment. It tells its reversal apart from one the provider reported.
const SplitShareDoublePaidReason = "split share already paid by another payment"

// SplitSharePayment names the share an online payment is for, and the payment as
// its tracker knows it (alternative_payments.participant_addr).
type SplitSharePayment struct {
	ShareID   uint
	PaymentID string
}

// splitShareTakenTx reports whether the share cannot take this payment. The
// caller holds the bill lock, which every payment of the bill needs, so of two
// payments for one share the second always sees the first.
func splitShareTakenTx(tx *gorm.DB, billID uint, amount int64, payment SplitSharePayment) (bool, error) {
	var share BillSplitShare
	err := tx.Select("id", "status", "amount_cents").Where("bill_id = ?", billID).First(&share, payment.ShareID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load split share %d: %w", payment.ShareID, err)
	}
	if (share.Status != BillSplitShareStatusHeld && share.Status != BillSplitShareStatusReleased) || share.AmountCents != amount {
		return true, nil
	}
	// The share is closed after its payment is saved, so it may still look unpaid.
	name := fmt.Sprintf("%%|split_share_id=%d", payment.ShareID)
	var others int64
	if err := tx.Table("alternative_payments").
		Joins("JOIN payments ON payments.tx_hash = 'plugin_' || alternative_payments.participant_addr").
		Where("alternative_payments.bill_id = ? AND alternative_payments.participant_addr <> ?", billID, payment.PaymentID).
		Where("alternative_payments.participant_name LIKE ? OR alternative_payments.participant_name LIKE ?", name, name+"|%").
		Where("payments.bill_id = ? AND payments.status IN ?", billID, []PaymentStatus{PaymentStatusConfirmed, PaymentStatusRefundPending}).
		Count(&others).Error; err != nil {
		return false, fmt.Errorf("look for another payment of split share %d: %w", payment.ShareID, err)
	}
	return others > 0, nil
}

// recordDoublePaidSplitShareTx puts a double payment in the books as received and
// taken back. The bill never counts it, so it cannot look paid because of it.
func recordDoublePaidSplitShareTx(tx *gorm.DB, bill *Bill, input ConfirmedPaymentInput, txHash string, now time.Time) (*Payment, error) {
	payment := &Payment{
		BillID: input.BillID, PayerAddr: input.PayerAddr, Amount: input.Amount, TipAmount: input.TipAmount, TxHash: txHash,
		Status: PaymentStatusConfirmed, PaymentMethod: input.PaymentMethod, SettlementChain: "base",
		ConfirmedAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	if err := tx.Create(payment).Error; err != nil {
		return nil, fmt.Errorf("save double payment: %w", err)
	}
	if _, _, err := incrementBusinessRevenueAggregateTx(tx, bill.BusinessID, payment.Amount, payment.TipAmount, 0); err != nil {
		return nil, err
	}
	payment.Status, payment.ReversedAt = PaymentStatusReversed, &now
	if err := tx.Model(&Payment{}).Where("id = ?", payment.ID).
		Updates(map[string]interface{}{"status": payment.Status, "reversed_at": &now}).Error; err != nil {
		return nil, fmt.Errorf("reverse double payment: %w", err)
	}
	if _, _, err := incrementBusinessRevenueAggregateTx(tx, bill.BusinessID, -payment.Amount, -payment.TipAmount, 0); err != nil {
		return nil, err
	}
	if err := tx.Model(&AlternativePayment{}).
		Where("bill_id = ? AND participant_addr = ?", bill.ID, input.SplitShare.PaymentID).
		Update("resolution_reason", SplitShareDoublePaidReason).Error; err != nil {
		return nil, fmt.Errorf("note double payment: %w", err)
	}
	return payment, nil
}
