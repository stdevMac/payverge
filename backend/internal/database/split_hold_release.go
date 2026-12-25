package database

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

// CreateConfirmedAlternativePaymentReleasingHolds records a staff payment after
// staff were told that guests are holding shares of the bill and chose to take
// the money anyway: the guest said "I pay you for my share" at the counter.
// The holds go only when the payment needs what they reserve, and never while
// one of those guests is paying online (ErrOnlineCheckoutInProgress).
func CreateConfirmedAlternativePaymentReleasingHolds(payment *AlternativePayment, closingStaffID *uint) (*Bill, bool, error) {
	return createConfirmedAlternativePayment(payment, closingStaffID, true)
}

// releaseHoldsForStaffPaymentTx gives back the held shares of a bill unless one
// is being paid online right now. The caller holds the bill row lock, which
// settling a share and starting a checkout for it both take.
func releaseHoldsForStaffPaymentTx(tx *gorm.DB, billID uint, now time.Time) error {
	paying, err := heldShareBeingPaidOnlineTx(tx, billID, now)
	if err != nil {
		return err
	}
	if paying {
		return ErrOnlineCheckoutInProgress
	}
	if _, err := releaseActiveBillSplitSharesTx(tx, now, billID); err != nil {
		return fmt.Errorf("failed to release split holds for staff payment: %w", err)
	}
	return nil
}

// heldShareBeingPaidOnlineTx looks for a provider checkout or a USDC quote
// started in the last AlternativePaymentRequestTTL, the window in which a
// checkout reserves its amount everywhere else.
func heldShareBeingPaidOnlineTx(tx *gorm.DB, billID uint, now time.Time) (bool, error) {
	now = now.UTC()
	since := now.Add(-AlternativePaymentRequestTTL)
	var checkouts int64
	if err := tx.Model(&AlternativePayment{}).
		Where("bill_id = ? AND status = ? AND created_at > ?", billID, AltPaymentStatusPending, since).
		Where("payment_method NOT IN ? AND COALESCE(participant_name, '') LIKE ?",
			billManagedAlternativePaymentMethods, "%split_share_id=%").
		Limit(1).Count(&checkouts).Error; err != nil {
		return false, fmt.Errorf("failed to look for online share payments: %w", err)
	}
	if checkouts > 0 {
		return true, nil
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
