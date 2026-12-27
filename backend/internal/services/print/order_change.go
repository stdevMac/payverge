package print

import (
	"context"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services/print/formatters"
)

// buildOrderChangeInput renders a void or modify ticket from the bill event in
// p.SourceID and the order in p.OrderID, both scoped to the business. The event
// supplies what was taken off, since the order no longer has it; a
// cancelled order keeps its lines, so those come from the order itself.
func buildOrderChangeInput(ctx context.Context, db *gorm.DB, p EnqueueParams) (formatters.OrderChangeTicketInput, error) {
	var none formatters.OrderChangeTicketInput
	orderID := *p.OrderID // Validate guarantees it

	var event database.BillHistoryEvent
	if err := db.WithContext(ctx).
		Select("id", "event_type", "reason", "order_id", "details", "created_at").
		Where("business_id = ?", p.BusinessID).
		First(&event, p.SourceID).Error; err != nil {
		return none, fmt.Errorf("load bill event %d: %w", p.SourceID, err)
	}
	removed, err := removedOrderItems(event, orderID)
	if err != nil {
		return none, err
	}

	var order database.Order
	if err := db.WithContext(ctx).
		Select("id", "business_id", "bill_id", "order_number", "items").
		Preload("Bill", selectColumns("id", "business_id", "table_id", "counter_id", "bill_number", "display_number",
			"subtotal", "tax_amount", "service_fee_amount", "loyalty_discount_cents", "total_amount")).
		Preload("Bill.Table", selectColumns("id", "name")).
		Preload("Business", selectColumns("id", "name", "timezone")).
		Where("business_id = ?", p.BusinessID).
		First(&order, orderID).Error; err != nil {
		return none, fmt.Errorf("load order %d: %w", orderID, err)
	}
	current, err := decodeOrderItems(order.Items)
	if err != nil {
		return none, err
	}

	cancelled, remaining := current, []database.OrderItem(nil)
	if removed != nil {
		cancelled, remaining = removed, current
	}
	allergens := loadAllergenIndex(ctx, db, p.BusinessID)
	place := loadTicketPlace(ctx, db, order.Bill)
	return formatters.OrderChangeTicketInput{
		BusinessName:   order.Business.Name,
		TableName:      place.table,
		CounterName:    place.counter,
		DeliveryNumber: place.delivery.DeliveryNumber,
		CustomerName:   place.delivery.CustomerName,
		BillNumber:     order.Bill.Label(),
		OrderNumber:    order.OrderNumber,
		ChangedAt:      formatters.FormatTicketTime(p.Language, event.CreatedAt, database.ResolveBusinessLocation(&order.Business)),
		Reason:         event.Reason,
		Cancelled:      kitchenLineItems(cancelled, allergens, p.Language),
		Remaining:      kitchenLineItems(remaining, allergens, p.Language),
		Language:       p.Language,
	}, nil
}

// removedOrderItems returns the lines, or the units of a line, that a void or a
// lower quantity took off the order, or nil for an order cancellation. It fails when the event is about another order or is
// not an order change.
func removedOrderItems(event database.BillHistoryEvent, orderID uint) ([]database.OrderItem, error) {
	switch event.EventType {
	case database.BillHistoryEventOrderCanceled:
		if event.OrderID != nil && *event.OrderID == orderID {
			return nil, nil
		}
	case database.BillHistoryEventItemVoided, database.BillHistoryEventItemQtyUpdated:
		raw, err := json.Marshal(event.Details)
		if err != nil {
			return nil, fmt.Errorf("read bill event %d: %w", event.ID, err)
		}
		var details struct {
			OrderID    uint                 `json:"order_id"`
			OrderItems []database.OrderItem `json:"order_items"`
		}
		if err := json.Unmarshal(raw, &details); err != nil {
			return nil, fmt.Errorf("read bill event %d: %w", event.ID, err)
		}
		if details.OrderID == orderID && len(details.OrderItems) > 0 {
			return details.OrderItems, nil
		}
	}
	return nil, fmt.Errorf("bill event %d is not a change to order %d", event.ID, orderID)
}

func selectColumns(columns ...string) func(*gorm.DB) *gorm.DB {
	return func(tx *gorm.DB) *gorm.DB { return tx.Select(columns) }
}
