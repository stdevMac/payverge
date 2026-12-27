//go:build integration_postgres

package services

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// The first request is still running when the guest orders the changed cart:
// whichever the database takes first, the table gets one order.
func TestSlowOrderAndItsReplacementMakeOneOrder(t *testing.T) {
	v := newMoneyRaceVenue(t)
	service := NewGuestCheckoutService(v.db)
	for range 12 {
		table, _ := v.openBill(t)
		first := checkoutInput(table.TableCode, "first-"+table.TableCode)
		second := changedCart(table.TableCode, "second-"+table.TableCode, first.ClientRequestID)
		inputs := []GuestCheckoutInput{first, second}
		errs := make([]error, len(inputs))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range inputs {
			wg.Go(func() {
				<-start
				_, errs[i] = service.Checkout(context.Background(), inputs[i])
			})
		}
		close(start)
		wg.Wait()

		var placed *PreviousOrderPlacedError
		var refused *OrderValidationError
		switch {
		case errs[0] == nil:
			require.ErrorAs(t, errs[1], &placed)
			require.NotNil(t, placed.Previous)
		case errors.As(errs[0], &refused):
			require.Equal(t, OrderErrCodeReplaced, refused.Code)
			require.NoError(t, errs[1])
		default:
			t.Fatalf("unexpected errors: %v", errs)
		}
		var orders int64
		require.NoError(t, v.db.Model(&database.Order{}).
			Where("client_request_id IN ?", []string{first.ClientRequestID, second.ClientRequestID}).Count(&orders).Error)
		require.EqualValues(t, 1, orders)
	}
}
