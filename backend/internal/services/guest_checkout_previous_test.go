package services

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func changedCart(tableCode, requestID string, replaces ...string) GuestCheckoutInput {
	input := checkoutInput(tableCode, requestID)
	input.Items[0].Quantity = 2
	input.ReplacesRequestIDs = replaces
	return input
}

func countGuestOrders(t *testing.T, service *GuestCheckoutService) (count int64) {
	t.Helper()
	require.NoError(t, service.db.Model(&database.Order{}).Count(&count).Error)
	return count
}

// The answer to the first order was lost and the guest changed the cart.
func TestGuestCheckoutTellsThatThePreviousOrderArrived(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	first, err := service.Checkout(context.Background(), checkoutInput(table.TableCode, "first"))
	require.NoError(t, err)

	_, err = service.Checkout(context.Background(), changedCart(table.TableCode, "second", "never-sent", "first"))
	var placed *PreviousOrderPlacedError
	require.ErrorAs(t, err, &placed)
	require.Equal(t, "first", placed.RequestID)
	require.Equal(t, first.Order.ID, placed.Previous.Order.ID)
	require.Equal(t, first.Bill.ID, placed.Previous.Bill.ID)
	require.True(t, placed.Previous.Replay)
	require.EqualValues(t, 1, countGuestOrders(t, service), "nothing new is ordered")

	// Now the guest knows and still wants it.
	_, err = service.Checkout(context.Background(), changedCart(table.TableCode, "second"))
	require.NoError(t, err)
	require.EqualValues(t, 2, countGuestOrders(t, service))
}

func TestGuestCheckoutReplacesAnOrderThatNeverArrived(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	input := changedCart(table.TableCode, "second", "first")
	placed, err := service.Checkout(context.Background(), input)
	require.NoError(t, err)

	// The first request was only slow.
	_, err = service.Checkout(context.Background(), checkoutInput(table.TableCode, "first"))
	var refused *OrderValidationError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, OrderErrCodeReplaced, refused.Code)
	require.EqualValues(t, 1, countGuestOrders(t, service))

	replay, err := service.Checkout(context.Background(), input)
	require.NoError(t, err)
	require.True(t, replay.Replay)
	require.Equal(t, placed.Order.ID, replay.Order.ID)
}

// A replacement that is refused replaced nothing.
func TestGuestCheckoutKeepsThePreviousOrderWhenItsReplacementIsRefused(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	dearer := changedCart(table.TableCode, "second", "first")
	shown := int64(1)
	dearer.ExpectedTotalCents = &shown
	_, err := service.Checkout(context.Background(), dearer)
	var changed *OrderPriceChangedError
	require.ErrorAs(t, err, &changed)

	_, err = service.Checkout(context.Background(), checkoutInput(table.TableCode, "first"))
	require.NoError(t, err)
}

// Nobody pays for a cancelled order, so it does not hold up the next one.
func TestGuestCheckoutIgnoresAPreviousOrderThatWasCancelled(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	first, err := service.Checkout(context.Background(), checkoutInput(table.TableCode, "first"))
	require.NoError(t, err)
	require.NoError(t, service.db.Model(&database.Order{}).Where("id = ?", first.Order.ID).
		Update("status", database.OrderStatusOrderCancelled).Error)

	_, err = service.Checkout(context.Background(), changedCart(table.TableCode, "second", "first"))
	require.NoError(t, err)
}

// Staff moved the bill: the guest still hears that the order arrived, but this
// table does not get the bill of another one.
func TestGuestCheckoutHidesAPreviousOrderThatMovedToAnotherTable(t *testing.T) {
	service, table := setupGuestCheckoutTest(t)
	first, err := service.Checkout(context.Background(), checkoutInput(table.TableCode, "first"))
	require.NoError(t, err)
	other := database.Table{BusinessID: table.BusinessID, Name: "2", TableCode: "TABLE-TWO", Capacity: 4, IsActive: true}
	require.NoError(t, service.db.Create(&other).Error)
	require.NoError(t, service.db.Model(&database.Bill{}).Where("id = ?", first.Bill.ID).Update("table_id", other.ID).Error)

	_, err = service.Checkout(context.Background(), changedCart(table.TableCode, "second", "first"))
	var placed *PreviousOrderPlacedError
	require.ErrorAs(t, err, &placed)
	require.Nil(t, placed.Previous)
	require.EqualValues(t, 1, countGuestOrders(t, service))
}
