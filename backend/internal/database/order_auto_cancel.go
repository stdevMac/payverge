package database

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
)

// CancelReasonBillClosed is stamped on orders auto-cancelled because their
// bill was closed or voided while they were still pending (B-7). The Stage 3
// guest UI maps this exact string to a translated "bill was closed" message.
const CancelReasonBillClosed = "bill_closed"

// cancelPendingOrdersForClosedBillTx cancels every still-pending order on a
// bill inside the caller's close/void transaction. This removes the
// "unapprovable forever" class: a pending order on a closed bill could never
// be approved (bill-not-open 409) and sat in the queue permanently. Pending
// orders never deducted inventory, so none is restored. Lines that guest
// checkout already put on the bill stay with it: a voided bill holds no money
// and a closed one is a finished record.
//
// The deliveries of those orders are called off with them. voided calls off every
// delivery that is not over, because nobody pays for it, and refuses while the
// driver has the food. The caller holds the row lock of the bill, calls this
// before it locks payments or points, and passes what it returns to
// notifyDeliveriesCalledOff after the commit.
func cancelPendingOrdersForClosedBillTx(tx *gorm.DB, bill *Bill, actor string, voided bool) ([]DeliveryOrder, error) {
	deliveries, err := lockLiveDeliveriesTx(tx, bill.ID)
	if err != nil {
		return nil, err
	}
	if voided && slices.ContainsFunc(deliveries, func(d DeliveryOrder) bool { return d.Status.IsOut() }) {
		return nil, ErrBillVoidDeliveryOut
	}
	var pending []Order
	if err := tx.Where("bill_id = ? AND status = ?", bill.ID, OrderStatusPending).Find(&pending).Error; err != nil {
		return nil, fmt.Errorf("failed to load pending orders for closed bill: %w", err)
	}
	if err := cancelOrdersOfClosedBillTx(tx, bill, pending, actor); err != nil {
		return nil, err
	}
	calledOff := slices.DeleteFunc(deliveries, func(d DeliveryOrder) bool {
		return !voided && (d.OrderID == nil || !slices.ContainsFunc(pending, func(o Order) bool { return o.ID == *d.OrderID }))
	})
	for i := range calledOff {
		if err := SaveCalledOffDeliveryTx(tx, &calledOff[i], DeliveryCallOff{
			Status: DeliveryStatusCancelled, Kind: "cancelled", Reason: CancelReasonBillClosed, Actor: actor,
		}, time.Now()); err != nil {
			return nil, err
		}
	}
	return calledOff, nil
}

func cancelOrdersOfClosedBillTx(tx *gorm.DB, bill *Bill, pending []Order, actor string) error {
	if len(pending) == 0 {
		return nil
	}

	now := time.Now()
	ids := make([]uint, 0, len(pending))
	for _, o := range pending {
		ids = append(ids, o.ID)
	}
	if err := tx.Model(&Order{}).
		Where("id IN ? AND status = ?", ids, OrderStatusPending).
		Updates(map[string]interface{}{
			"status":        OrderStatusOrderCancelled,
			"cancelled_by":  actor,
			"cancel_reason": CancelReasonBillClosed,
			"cancelled_at":  now,
			"updated_at":    now,
		}).Error; err != nil {
		return fmt.Errorf("failed to cancel pending orders for closed bill: %w", err)
	}

	events := make([]BillHistoryEvent, 0, len(pending))
	for i := range pending {
		order := pending[i]
		events = append(events, BillHistoryEvent{
			BillID:      bill.ID,
			BusinessID:  bill.BusinessID,
			EventType:   BillHistoryEventOrderCanceled,
			Actor:       actor,
			Reason:      CancelReasonBillClosed,
			OrderID:     &order.ID,
			OrderNumber: order.OrderNumber,
			Details: map[string]interface{}{
				"previous_status":   string(OrderStatusPending),
				"had_been_approved": false,
				"auto_cancelled":    true,
			},
		})
	}
	if err := createBillHistoryEventsTx(tx, &Bill{ID: bill.ID, BusinessID: bill.BusinessID}, events); err != nil {
		return err
	}

	return resolveOrderAlertsTx(tx, bill.BusinessID, ids, actor, CancelReasonBillClosed)
}

// operationalAlertResolvedPublisher lets the operational_alerts service
// package receive the alert rows that resolveOrderAlertsTx batch-resolves so
// it can emit the same "alert.resolved" SSE frame publishAlert produces.
// The indirection exists because of the import topology: operational_alerts
// imports database, and internal/events also imports database (sse_handler),
// so this package can publish to the hub only through a hook set from above.
// The hook is registered in operational_alerts' init(); when unset (e.g. in
// database-only tests) resolution still works, just without frames.
var operationalAlertResolvedPublisher func(alert OperationalAlert)

// SetOperationalAlertResolvedPublisher registers the callback invoked with
// each alert row batch-resolved by resolveOrderAlertsTx. Called once at init
// by the operational_alerts service package.
func SetOperationalAlertResolvedPublisher(fn func(alert OperationalAlert)) {
	operationalAlertResolvedPublisher = fn
}

// resolveOrderAlertsTx resolves open/claimed order operational alerts inside
// the caller's transaction; reason is recorded on each resolution event. The
// operational_alerts service cannot be used here (it imports database — cycle), so the resolution writes the same
// status fields + event rows the service writes, then hands the resolved
// rows to operationalAlertResolvedPublisher so alert.resolved SSE frames go
// out and the FE's urgent repeating alarm stops immediately.
//
// The publish happens after this helper's writes succeed but still inside
// the enclosing transaction (callers own the commit and cannot be reached
// from here). Frames are advisory — if the enclosing tx rolls back after
// this point (rare: only later steps of the close/void can fail), the FE
// self-corrects on its next poll; the opposite failure mode (alarm ringing
// until the next poll on every bill close) is what this fixes.
func resolveOrderAlertsTx(tx *gorm.DB, businessID uint, orderIDs []uint, actor, reason string) error {
	if len(orderIDs) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(orderIDs))
	for _, id := range orderIDs {
		ids = append(ids, int64(id))
	}

	var alerts []OperationalAlert
	if err := tx.Where(
		"business_id = ? AND resource_type = ? AND resource_id IN ? AND status IN ?",
		businessID, OperationalAlertResourceTypeOrder, ids,
		[]OperationalAlertStatus{OperationalAlertStatusOpen, OperationalAlertStatusClaimed},
	).Find(&alerts).Error; err != nil {
		return fmt.Errorf("failed to load order alerts: %w", err)
	}
	return resolveAlertsTx(tx, alerts, actor, reason)
}

// resolveAlertsTx resolves active alerts, records the event and tells the
// dashboards. See resolveOrderAlertsTx for when the frames go out.
func resolveAlertsTx(tx *gorm.DB, alerts []OperationalAlert, actor, reason string) error {
	if len(alerts) == 0 {
		return nil
	}

	now := time.Now()
	metadata, _ := json.Marshal(map[string]string{"reason": reason})

	// Collect alert IDs and batch-resolve all alerts in one UPDATE.
	alertIDs := make([]uint, 0, len(alerts))
	for _, alert := range alerts {
		alertIDs = append(alertIDs, alert.ID)
	}
	if err := tx.Model(&OperationalAlert{}).
		Where("id IN ?", alertIDs).
		Updates(map[string]interface{}{
			"status":        OperationalAlertStatusResolved,
			"resolved_at":   &now,
			"last_event_at": now,
			"updated_at":    now,
		}).Error; err != nil {
		return fmt.Errorf("failed to batch-resolve alerts: %w", err)
	}

	// Build one event row per alert and batch-insert them in a single statement.
	events := make([]OperationalAlertEvent, 0, len(alerts))
	for _, alert := range alerts {
		events = append(events, OperationalAlertEvent{
			AlertID:    alert.ID,
			BusinessID: alert.BusinessID,
			EventType:  OperationalAlertEventTypeResolved,
			ActorName:  actor,
			Metadata:   JSONRawMessage(metadata),
		})
	}
	if err := tx.Create(&events).Error; err != nil {
		return fmt.Errorf("failed to batch-insert alert resolution events: %w", err)
	}

	if operationalAlertResolvedPublisher != nil {
		for i := range alerts {
			// Mirror the batch UPDATE onto the in-memory rows so the published
			// payload matches what a re-read would return (full row shape, same
			// as operational_alerts.publishAlert).
			alerts[i].Status = OperationalAlertStatusResolved
			alerts[i].ResolvedAt = &now
			alerts[i].LastEventAt = now
			alerts[i].UpdatedAt = now
			operationalAlertResolvedPublisher(alerts[i])
		}
	}
	return nil
}
