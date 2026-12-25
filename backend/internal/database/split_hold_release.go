package database

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CreateConfirmedAlternativePaymentReleasingHolds records a staff payment after
// staff were told that guests are holding shares of the bill and chose to take
// the money anyway: the guest said "I pay you for my share" at the counter.
// The holds go only when the payment needs what they reserve, and never while
// one of those guests is paying online (ErrOnlineCheckoutInProgress).
func CreateConfirmedAlternativePaymentReleasingHolds(payment *AlternativePayment, closingStaffID *uint) (*Bill, bool, error) {
	return createConfirmedAlternativePayment(payment, closingStaffID, staffPaymentHolds{release: true})
}

// CreateConfirmedAlternativePaymentForShare records money that staff took for
// one held share. The share is settled with it, so its guest is not asked to
// pay again, and the other shares stay reserved.
func CreateConfirmedAlternativePaymentForShare(payment *AlternativePayment, shareID uint, closingStaffID *uint) (*Bill, bool, error) {
	if shareID == 0 {
		return nil, false, ErrSplitShareNotFound
	}
	payment.ParticipantAddr = BillSplitAlternativePaymentParticipantAddr(shareID)
	return createConfirmedAlternativePayment(payment, closingStaffID, staffPaymentHolds{shareID: shareID})
}

// staffPaymentHolds says what a staff payment does with the shares guests hold.
// The zero value refuses a payment that needs money somebody has reserved.
type staffPaymentHolds struct {
	release bool // give them back when the payment needs their money
	shareID uint // the payment is for this share
}

// lockHeldShareForStaffPaymentTx locks the share that a staff payment is for.
// The caller holds the bill row lock.
func lockHeldShareForStaffPaymentTx(tx *gorm.DB, payment *AlternativePayment, shareID uint, now time.Time) (*BillSplitShare, error) {
	var share BillSplitShare
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&share, shareID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSplitShareNotFound
		}
		return nil, err
	}
	switch {
	case share.BillID != payment.BillID:
		return nil, ErrSplitShareNotFound
	case share.Status != BillSplitShareStatusHeld:
		return nil, ErrSplitShareAlreadyFinal
	case share.AmountCents != payment.Amount:
		return nil, ErrSplitAmountUnavailable
	}
	paying, err := heldShareBeingPaidOnlineTx(tx, payment.BillID, shareID, now)
	if err != nil {
		return nil, err
	}
	if paying {
		return nil, ErrOnlineCheckoutInProgress
	}
	return &share, nil
}

// releaseHoldsForStaffPaymentTx gives back the held shares of a bill unless one
// is being paid online right now. The caller holds the bill row lock, which
// settling a share and starting a checkout for it both take.
func releaseHoldsForStaffPaymentTx(tx *gorm.DB, billID uint, now time.Time) error {
	paying, err := heldShareBeingPaidOnlineTx(tx, billID, 0, now)
	if err != nil {
		return err
	}
	if paying {
		return ErrOnlineCheckoutInProgress
	}
	if _, err := releaseActiveBillSplitSharesTx(tx, now, billID); err != nil {
		return fmt.Errorf("failed to release split holds for staff payment: %w", err)
	}
	// Confirming a request for a share that is gone could only fail.
	return expireShareCounterRequestsTx(tx, billID, 0, now)
}

// heldShareBeingPaidOnlineTx looks for a provider checkout or a USDC quote
// started in the last AlternativePaymentRequestTTL, the window in which a
// checkout reserves its amount everywhere else. With a shareID, checkouts of
// other shares do not count; a quote does not say whose it is, so it always does.
func heldShareBeingPaidOnlineTx(tx *gorm.DB, billID, shareID uint, now time.Time) (bool, error) {
	now = now.UTC()
	since := now.Add(-AlternativePaymentRequestTTL)
	var checkouts []AlternativePayment
	if err := tx.Select("id", "participant_addr", "participant_name").
		Where("bill_id = ? AND status = ? AND created_at > ?", billID, AltPaymentStatusPending, since).
		Where("payment_method NOT IN ? AND COALESCE(participant_name, '') LIKE ?",
			billManagedAlternativePaymentMethods, "%split_share_id=%").
		Find(&checkouts).Error; err != nil {
		return false, fmt.Errorf("failed to look for online share payments: %w", err)
	}
	for _, checkout := range checkouts {
		if id, _ := splitShareIDFromAlternativePayment(checkout); shareID == 0 || id == shareID {
			return true, nil
		}
	}
	// Focused SQLite tests own only some of these tables.
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&CryptoPaymentQuote{}) {
		return false, nil
	}
	var quotes int64
	if err := tx.Model(&CryptoPaymentQuote{}).
		Where("bill_id = ? AND status = ? AND issued_at > ? AND expires_at > ?",
			billID, CryptoPaymentQuoteStatusActive, since, now).
		Limit(1).Count(&quotes).Error; err != nil {
		return false, fmt.Errorf("failed to look for USDC share payments: %w", err)
	}
	return quotes > 0, nil
}
