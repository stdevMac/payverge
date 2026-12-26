package database

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CreateConfirmedAlternativePaymentReleasingHolds records a staff payment after
// staff were told that guests are holding shares of the bill and chose to take
// the money anyway: the guest said "I pay you for my share" at the counter.
// The holds go only when the payment needs what they reserve, and never the one
// of a guest who is paying online (ErrOnlineCheckoutInProgress).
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

// staffPaymentActor names who records a staff payment in the bill's history.
func staffPaymentActor(confirmedBy string, staffID *uint) string {
	if confirmedBy == "" && staffID != nil {
		return fmt.Sprintf("staff:%d", *staffID)
	}
	return confirmedBy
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
	checkouts, err := openShareCheckoutsTx(tx, payment.BillID, now)
	if err != nil {
		return nil, err
	}
	if slices.Contains(checkouts, shareID) {
		return nil, ErrOnlineCheckoutInProgress
	}
	return &share, nil
}

// openShareCheckoutsTx names the shares of a bill with a provider checkout that
// was started in the last AlternativePaymentRequestTTL, the window in which a
// checkout reserves its amount everywhere else.
func openShareCheckoutsTx(tx *gorm.DB, billID uint, now time.Time) ([]uint, error) {
	var checkouts []AlternativePayment
	if err := tx.Select("id", "participant_addr", "participant_name").
		Where("bill_id = ? AND status = ? AND created_at > ?", billID, AltPaymentStatusPending, now.UTC().Add(-AlternativePaymentRequestTTL)).
		Where("payment_method NOT IN ? AND COALESCE(participant_name, '') LIKE ?",
			billManagedAlternativePaymentMethods, "%split_share_id=%").
		Find(&checkouts).Error; err != nil {
		return nil, fmt.Errorf("failed to look for online share payments: %w", err)
	}
	shareIDs := make([]uint, len(checkouts))
	for i, checkout := range checkouts {
		shareIDs[i], _ = splitShareIDFromAlternativePayment(checkout)
	}
	return shareIDs, nil
}
