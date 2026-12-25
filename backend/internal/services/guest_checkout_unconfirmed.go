package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/stdevmac/payverge/backend/internal/database"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GuestCheckoutUnconfirmedCode tells the phone that its order may have been
// stored. Sending the order again with the same request id is safe.
const GuestCheckoutUnconfirmedCode = "order_unconfirmed"

// GuestCheckoutUnconfirmedError means the database failed and did not answer
// whether the order was stored, so nobody may tell the guest that it was not.
type GuestCheckoutUnconfirmedError struct {
	Err error
}

func (e *GuestCheckoutUnconfirmedError) Error() string {
	return fmt.Sprintf("the outcome of the order is unknown: %v", e.Err)
}

func (e *GuestCheckoutUnconfirmedError) Unwrap() error { return e.Err }

// refusedGuestCheckout reports that the checkout itself turned the order down,
// so nothing was stored.
func refusedGuestCheckout(err error) bool {
	var (
		invalid  *OrderValidationError
		blocked  *ItemNotOrderableError
		dearer   *OrderPriceChangedError
		conflict *GuestCheckoutReplayConflictError
		previous *PreviousOrderPlacedError
	)
	return errors.As(err, &previous) || errors.As(err, &invalid) || errors.As(err, &blocked) || errors.As(err, &dearer) || errors.As(err, &conflict)
}

// findStoredCheckout looks for the order of a checkout whose transaction failed.
// The database may keep an order although its COMMIT reported an error, and
// another request with the same id may have stored it. The table lock waits for
// a transaction that is still ending, so "not found" is final.
func (s *GuestCheckoutService) findStoredCheckout(ctx context.Context, tableID uint, input GuestCheckoutInput) (GuestCheckoutResult, error) {
	// The time of ctx is often what ran out.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), database.DetachedStepLimit)
	defer cancel()
	var stored GuestCheckoutResult
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var table database.Table
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", tableID).First(&table).Error; err != nil {
			return fmt.Errorf("lock table %d: %v", tableID, err)
		}
		var err error
		stored, err = loadGuestCheckoutReplayTx(tx, &table, input.ClientRequestID)
		return err
	})
	return stored, err
}
