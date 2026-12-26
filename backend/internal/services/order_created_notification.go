package services

import (
	"fmt"
	"math"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"

	"gorm.io/gorm"
)

// EnqueueStaffOrderCreatedTx writes the order.created outbox row
// on the caller's order-create transaction (N-1 transactional outbox). The
// caller has already confirmed the business wants this notification
// (ShouldEnqueueTelegramNotification) before opening the transaction; the bill
// and business are passed explicitly so the payload never depends on the order's
// (unhydrated, in-transaction) relations. A failed insert rolls back the order,
// which is acceptable: both live in the same DB transaction, so the only
// realistic failure is a DB fault that would fail the order commit regardless.
//
// total_cents is this order's own payable total (items net of discounts, plus
// tax and service fee) — NOT bill.TotalAmount. Unlike the delivery checkout
// builder (delivery_v1.go enqueueDeliveryTelegramOrderCreatedTx), which can
// trust bill.TotalAmount because the delivery bill is created fresh with this
// order's totals already baked in inside the same transaction, `bill` here is
// loaded by CreateOrder BEFORE this transaction opens and is never
// re-synced with the new order's items: order approval — not creation — is
// what folds an order's items into bill.Items/bill.TotalAmount
// (database.updateOrderStatus, only on the OrderStatusApproved transition).
// A brand-new bill's TotalAmount at this point is 0 (or, for a bill with
// prior approved orders, some unrelated smaller total), so echoing it here
// would under-report the new order at least as badly as the items-only bug
// this replaces — and for a fresh bill it would show a flatly wrong "Total:
// $0.00" for an order that has real items. Mirrors the guest dine-in
// reference implementation (guest_checkout.go: quote.FinalTotalCents), which
// prices only the lines in the order just placed.
func EnqueueStaffOrderCreatedTx(tx *gorm.DB, order database.Order, bill database.Bill, placeName string, business *database.Business, items []database.OrderItem, source string) error {
	itemCount, subtotalCents := SummarizeOrderItemsForNotification(items)
	currency, billingCurrency := "", ""
	var taxRate, serviceFeeRate float64
	if business != nil {
		currency = database.BusinessBillingCurrency(business)
		taxRate, serviceFeeRate = bill.PriceRates(business)
		billingCurrency = business.DefaultCurrency
	}
	_, _, totalCents := BillTotalsCents(subtotalCents, taxRate, serviceFeeRate, billingCurrency)
	payload := map[string]interface{}{
		"order_id":       order.ID,
		"order_number":   order.OrderNumber,
		"bill_id":        order.BillID,
		"bill_number":    bill.BillNumber,
		"display_number": bill.DisplayNumber,
		"table_id":       bill.TableID,
		"table_name":     placeName,
		"item_count":     itemCount,
		"total_cents":    totalCents,
		"currency":       currency,
		"notes":          order.Notes,
		"source":         source,
	}

	if _, _, err := EnqueuePluginNotificationTx(tx, PluginNotificationEvent{
		BusinessID: order.BusinessID,
		EventType:  PluginEventOrderCreated,
		EventID:    fmt.Sprintf("order:%d", order.ID),
		Payload:    payload,
		CreatedAt:  time.Now().UTC(),
	}, "telegram"); err != nil {
		return fmt.Errorf("enqueue telegram order notification (business_id=%d order_id=%d): %w", order.BusinessID, order.ID, err)
	}
	return nil
}

// SummarizeOrderItemsForNotification returns the number of dishes, counted as
// on the kitchen ticket (no discounts or bundle headers), and the net
// items subtotal in cents (post-discount: PriceOrderInputsByBusinessID
// represents an applied offer as its own line with a negative Subtotal, so a
// plain sum already nets out discounts; bundle-child lines carry Subtotal 0
// by contract, so they cannot double-count against their bundle parent).
// This is NOT the order's payable total — callers must still add tax/service
// fee (see EnqueueStaffOrderCreatedTx).
func SummarizeOrderItemsForNotification(items []database.OrderItem) (int, int64) {
	var itemCount int
	var subtotalCents int64
	for _, item := range items {
		if database.IsKitchenOrderItem(item) {
			itemCount += item.Quantity
		}
		subtotalCents += int64(math.Round(item.Subtotal * 100))
	}
	return itemCount, subtotalCents
}
