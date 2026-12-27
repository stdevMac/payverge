package services

import (
	"errors"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A guest whose order got no answer may change the cart and order again. The
// second order then names the first one: when that arrived, nothing new is
// created and the guest is told, and when it did not, it is refused from then
// on, because its request may only be slow. The lock on the table's row puts
// both requests in an order.

// MaxReplacedGuestOrders is how many earlier, unanswered orders a guest order
// may name.
const MaxReplacedGuestOrders = 20

// OrderErrCodePreviousPlaced means an earlier order of this phone did arrive,
// so the new one was not placed.
const OrderErrCodePreviousPlaced = "previous_order_placed"

// OrderErrCodeReplaced means that a later order took the place of this one.
const OrderErrCodeReplaced = "order_replaced"

// PreviousOrderPlacedError says which earlier order did arrive. Previous is nil
// when its bill is now at another table.
type PreviousOrderPlacedError struct {
	RequestID string
	Previous  *GuestCheckoutResult
}

func (e *PreviousOrderPlacedError) Error() string { return "an earlier order of this guest was placed" }

// cleanReplacedRequestIDs trims the ids and drops empty ones, repeats and the
// id of the order itself.
func cleanReplacedRequestIDs(input GuestCheckoutInput) ([]string, error) {
	var ids []string
	for _, id := range input.ReplacesRequestIDs {
		id = strings.TrimSpace(id)
		if id == "" || id == input.ClientRequestID || slices.Contains(ids, id) {
			continue
		}
		if len(id) > MaxGuestCheckoutRequestIDLen || len(ids) == MaxReplacedGuestOrders {
			return nil, NewOrderValidationError("request_id_invalid",
				"replaces_request_ids takes at most %d ids of %d bytes", MaxReplacedGuestOrders, MaxGuestCheckoutRequestIDLen)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// requireNoPreviousOrderTx refuses the order when one of the ids it replaces was
// placed, and when a later order already replaced this one. A cancelled order
// costs nothing and does not count.
func requireNoPreviousOrderTx(tx *gorm.DB, table *database.Table, input GuestCheckoutInput) error {
	if len(input.ReplacesRequestIDs) > 0 {
		var placed []string
		if err := tx.Model(&database.Order{}).
			Where("business_id = ? AND created_by = ? AND client_request_id IN ? AND status <> ?",
				table.BusinessID, "guest", input.ReplacesRequestIDs, database.OrderStatusOrderCancelled).
			Order("id DESC").Limit(1).Pluck("client_request_id", &placed).Error; err != nil {
			return err
		}
		if len(placed) > 0 {
			previous, err := loadGuestCheckoutReplayTx(tx, table, placed[0])
			var elsewhere *GuestCheckoutReplayConflictError
			if errors.As(err, &elsewhere) {
				return &PreviousOrderPlacedError{RequestID: placed[0]}
			}
			if err != nil {
				return err
			}
			return &PreviousOrderPlacedError{RequestID: placed[0], Previous: &previous}
		}
	}
	replaced, err := database.GuestOrderReplacedTx(tx, table.BusinessID, input.ClientRequestID)
	if err != nil {
		return err
	}
	if replaced {
		return NewOrderValidationError(OrderErrCodeReplaced, "a later order replaced this one")
	}
	return nil
}
