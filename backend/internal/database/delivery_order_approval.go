package database

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ApproveDeliveryLinkedOrder transitions a guest-delivery order from
// pending → approved WITHOUT the bill-item append and total recompute that
// UpdateOrderStatus performs on the approve path.
//
// Guest delivery checkout already wrote the bill with the correct items and a
// total_amount that includes the delivery fee and driver tip, and accepting a
// delivery that staff made charges its dishes first (ChargeWaitingDeliveryOrder).
// Running the normal
// approve path would double every line item on the bill and recompute
// total_amount from item subtotals alone — silently erasing the fee and tip.
//
// This function mirrors UpdateOrderStatus for everything that still applies:
//   - FOR UPDATE row locking, bill then order, to prevent TOCTOU races
//   - ValidateTransition state-machine check
//   - Inventory deduction (the kitchen-start moment)
//   - approved_by / approved_at stamping (matching the UpdateOrderStatus convention
//     of setting them only when actor is non-empty)
//   - Bill history event (BillHistoryEventOrderApproved) via createBillHistoryEventsTx
//
// Approving an already-approved order is a no-op.
func ApproveDeliveryLinkedOrder(orderID uint, actor string) error {
	return changeWaitingOrder(orderID, func(tx *gorm.DB, order *Order) error {
		return approveDeliveryLinkedOrderTx(tx, order, actor)
	})
}

// ChargeWaitingDeliveryOrder puts the dishes of a delivery that waits to be
// accepted on its bill, unless the bill charges them already. Guest checkout
// always does. A waiting order of staff can be extra to its bill, like any other
// order that is charged when it is approved. A delivery is charged earlier: the
// guest may have to pay before the kitchen starts.
//
// It returns ErrBillNotOpenForOrder when the bill takes no more dishes.
func ChargeWaitingDeliveryOrder(businessID, orderID uint, actor string) error {
	var waiting int64
	if err := db.Model(&Order{}).
		Joins("JOIN delivery_orders ON delivery_orders.order_id = orders.id").
		Where("orders.id = ? AND orders.business_id = ? AND orders.status = ? AND COALESCE(orders.created_by, '') <> ?",
			orderID, businessID, OrderStatusPending, createdByGuestDelivery).
		Where("delivery_orders.status IN ?", []DeliveryStatus{DeliveryStatusPending, DeliveryStatusAssigned, DeliveryStatusPreparing}).
		Count(&waiting).Error; err != nil {
		return fmt.Errorf("look for the waiting order of a delivery: %w", err)
	}
	if waiting == 0 {
		return nil
	}
	return changeWaitingOrder(orderID, func(tx *gorm.DB, order *Order) error {
		if order.Status != OrderStatusPending || order.BillID == 0 {
			return nil
		}
		items, err := parseOrderItemsSnapshot(order.Items)
		if err != nil || len(items) == 0 {
			return err
		}
		bill, lines, items, charged, err := orderOnBillTx(tx, order, items)
		if err != nil || charged {
			return err
		}
		subtotal, names, err := chargeOrderTx(tx, bill, lines, order, items, time.Now())
		if err != nil {
			return err
		}
		return createBillHistoryEventsTx(tx, bill, []BillHistoryEvent{{
			BillID: bill.ID, BusinessID: bill.BusinessID, EventType: BillHistoryEventBillUpdated,
			Actor: actor, OrderID: &order.ID, OrderNumber: order.OrderNumber,
			Details: map[string]interface{}{
				"source": "delivery_accepted", "items_added": len(items), "subtotal_added": subtotal, "item_names": names,
			},
		}})
	})
}

var errOrderMoved = fmt.Errorf("%w: order moved to another check concurrently", ErrInvalidStatusTransition)

// changeWaitingOrder runs change in a transaction that holds the row locks of the
// order and its bill. A table merge can move the order while this waits for its
// bill. Going on without the lock of the new bill deadlocks with whoever has it,
// so it starts again with that bill, in a new transaction.
func changeWaitingOrder(orderID uint, change func(tx *gorm.DB, order *Order) error) error {
	var err error
	for range 3 {
		err = db.Transaction(func(tx *gorm.DB) error {
			// Bill before order, as every other change of an order that has a bill: an
			// edit of the bill locks both, and the history row takes the bill.
			billID, err := lockOrderBillTx(tx, orderID)
			if err != nil {
				return err
			}
			if billID != 0 {
				// Orders placed with 1.3.1 or earlier are not linked to their lines, so
				// an edit of the bill has not reached them.
				if err := linkOrdersOfBillTx(tx, billID); err != nil {
					return err
				}
			}
			// A real FOR UPDATE row lock prevents a double approval (the old
			// gorm:query_option Set was a v1 no-op, B-1).
			var order Order
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, orderID).Error; err != nil {
				return fmt.Errorf("failed to get order: %w", err)
			}
			if order.BillID != billID {
				return errOrderMoved
			}
			return change(tx, &order)
		})
		if !errors.Is(err, errOrderMoved) {
			return err
		}
	}
	return err
}

// approveDeliveryLinkedOrderTx does the work of ApproveDeliveryLinkedOrder. The
// caller holds the row locks of the bill and the order.
func approveDeliveryLinkedOrderTx(tx *gorm.DB, order *Order, actor string) error {
	// No-op guard: already approved is the idempotent case.
	if order.Status == OrderStatusApproved {
		return nil
	}

	// Validate the state machine allows pending → approved.
	if err := ValidateTransition(order.Status, OrderStatusApproved); err != nil {
		return err
	}

	// Parse order items for inventory deduction.
	var orderItems []OrderItem
	if order.Items != "" {
		if err := json.Unmarshal([]byte(order.Items), &orderItems); err != nil {
			return fmt.Errorf("failed to unmarshal order items: %w", err)
		}
	}

	// Deduct inventory — the kitchen-start moment. This matches what
	// UpdateOrderStatus does on the approve path before it writes bill items.
	if err := DeductApprovedOrderInventoryTx(tx, order, orderItems, actor); err != nil {
		return err
	}

	// Stamp order approved. Mirror UpdateOrderStatus: only set approved_by /
	// approved_at when actor is non-empty.
	now := time.Now()
	updates := map[string]interface{}{
		"status":     OrderStatusApproved,
		"updated_at": now,
	}
	if actor != "" {
		updates["approved_by"] = actor
		updates["approved_at"] = now
	}

	// Conditional on the locked-read status — same belt-and-suspenders as
	// UpdateOrderStatus: a committed cancel can never be overwritten.
	approveUpdate := tx.Model(&Order{}).
		Where("id = ? AND status = ?", order.ID, order.Status).
		Updates(updates)
	if approveUpdate.Error != nil {
		return fmt.Errorf("failed to approve delivery order: %w", approveUpdate.Error)
	}
	if approveUpdate.RowsAffected == 0 {
		return fmt.Errorf("%w: order %d changed concurrently (expected status %q)", ErrInvalidStatusTransition, order.ID, order.Status)
	}

	// Write a bill history event using the same helper UpdateOrderStatus uses,
	// so audit consumers see a consistent event type. We note delivery_linked in
	// Details so operators can distinguish this approval path from a dine-in approve.
	historyBill := &Bill{ID: order.BillID, BusinessID: order.BusinessID}
	historyEvents := []BillHistoryEvent{
		{
			BillID:      order.BillID,
			BusinessID:  order.BusinessID,
			EventType:   BillHistoryEventOrderApproved,
			Actor:       actor,
			OrderID:     &order.ID,
			OrderNumber: order.OrderNumber,
			Details: map[string]interface{}{
				"delivery_linked": true,
				// items_count not items_added: delivery bill items already exist — approval adds nothing.
				"items_count": len(orderItems),
			},
		},
	}

	return createBillHistoryEventsTx(tx, historyBill, historyEvents)
}
