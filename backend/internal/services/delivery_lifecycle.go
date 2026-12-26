package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/money"
	operational_alerts "github.com/stdevmac/payverge/backend/internal/services/operational_alerts"
)

// businessGuestCurrency labels amounts in guest messages. They are not
// converted, so it is the billing currency and not display_currency.
func businessGuestCurrency(business *database.Business) string {
	return database.BusinessBillingCurrency(business)
}

// formatDeliveryMoney renders a stored "cents" amount (major units ×100 for
// ALL currencies) with the currency's real number of decimals ("USD 17.00",
// "JPY 1700", "BHD 1.500"), mirroring formatTelegramMoney and the provider
// boundary (money.MajorUnitString) so zero-decimal currencies never grow fake
// cents in guest-facing copy.
func formatDeliveryMoney(cents int64, currency string) string {
	currency = strings.TrimSpace(currency)
	if currency == "" {
		currency = "USD"
	}
	return currency + " " + money.MajorUnitString(cents, currency)
}

// DeliveryPaymentWindow is how long a guest has to pay after staff accept a
// prepay-mode order. Rejection/expiry before payment costs nobody anything —
// the system has no refunds by design. Exported so demo seed / UI copy stay
// aligned with the sweeper (never a longer "demo convenience" window).
const DeliveryPaymentWindow = 15 * time.Minute

// deliveryPaymentWindow is the historical unexported alias used inside this package.
const deliveryPaymentWindow = DeliveryPaymentWindow

// ErrDeliveryOrderNotFound — no delivery order linked to the given order.
var ErrDeliveryOrderNotFound = errors.New("delivery order not found for order")

// ErrDeliveryInvalidState — the delivery is not in a state that allows the
// requested accept/reject action (e.g. already confirmed/preparing/terminal, or
// an invalid payment mode). Handlers map this to a safe client message; the
// underlying detail is wrapped with %w so errors.Is still matches while keeping
// the raw text server-side only.
var ErrDeliveryInvalidState = errors.New("delivery is not in a state that allows this action")

// ErrDeliveryMoved — a table merge moved the delivery to another bill while it
// was being called off. Nothing was changed, and trying again helps.
var ErrDeliveryMoved = errors.New("delivery moved to another check, try again")

// callOffTries is how often calling off a delivery follows it to another bill.
const callOffTries = 3

// AcceptDeliveryResult tells the handler what the accept did.
type AcceptDeliveryResult struct {
	Delivery        *database.DeliveryOrder
	AwaitingPayment bool
	PaymentMode     database.DeliveryPaymentMode
}

// DeliveryByOrderID loads the delivery row linked to an order, scoped to the
// business. Used by the order-status handler to route delivery orders here.
func (s *DeliveryService) DeliveryByOrderID(businessID, orderID uint) (*database.DeliveryOrder, error) {
	var delivery database.DeliveryOrder
	err := s.db.Where("business_id = ? AND order_id = ?", businessID, orderID).First(&delivery).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrDeliveryOrderNotFound
	}
	if err != nil {
		return nil, err
	}
	return &delivery, nil
}

// AcceptDeliveryByOrder is the Bills-queue Accept. Prepay: delivery →
// confirmed + payment window opens; the kitchen waits (order stays pending).
// COD: kitchen starts now (order → approved, delivery → preparing).
// All delivery writes are one transaction; notifications fire after commit.
//
// Reconcile branch: if delivery is already preparing (wedge from a prior
// failed-approval seam) or assigned (a driver was assigned before acceptance)
// AND the linked order is still pending, this call heals the seam by running
// ApproveDeliveryLinkedOrder and returning success — no delivery write happens
// (it is already correct). confirmed + pending is not reconciled here:
// confirmed means payment is still outstanding so approval would be wrong.
func (s *DeliveryService) AcceptDeliveryByOrder(businessID, orderID uint, actor string, mode database.DeliveryPaymentMode) (*AcceptDeliveryResult, error) {
	if !mode.IsValid() {
		return nil, fmt.Errorf("invalid delivery payment mode %q: %w", mode, ErrDeliveryInvalidState)
	}
	// The bill has to have the dishes first: what the guest pays depends on it.
	if err := database.ChargeWaitingDeliveryOrder(businessID, orderID, actor); err != nil {
		return nil, err
	}
	var delivery database.DeliveryOrder
	var reconcileOnly bool
	awaitPayment := mode == database.DeliveryPaymentOnline
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("business_id = ? AND order_id = ?", businessID, orderID).
			First(&delivery).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrDeliveryOrderNotFound
			}
			return err
		}

		// Reconcile branch: preparing/assigned delivery + pending order.
		// Re-run the approval outside the tx (idempotent) and return success.
		if delivery.Status == database.DeliveryStatusPreparing || delivery.Status == database.DeliveryStatusAssigned {
			var linkedOrder database.Order
			if delivery.OrderID != nil {
				if err := tx.Select("status").First(&linkedOrder, *delivery.OrderID).Error; err == nil &&
					linkedOrder.Status == database.OrderStatusPending {
					reconcileOnly = true
					return nil // delivery row is already correct — no write needed
				}
			}
			// preparing/assigned + non-pending order (already approved or terminal) — no-op
			reconcileOnly = false
			return fmt.Errorf("delivery is %s, only pending orders can be accepted: %w", delivery.Status, ErrDeliveryInvalidState)
		}

		if delivery.Status != database.DeliveryStatusPending {
			return fmt.Errorf("delivery is %s, only pending orders can be accepted: %w", delivery.Status, ErrDeliveryInvalidState)
		}
		now := time.Now().UTC()
		if awaitPayment {
			// A free order (100% offer, no fee) has nothing to pay, and no
			// payment endpoint accepts a zero amount: start the kitchen now.
			var bill database.Bill
			if err := tx.Select("id", "status", "paid_amount", "total_amount").First(&bill, delivery.BillID).Error; err != nil {
				return err
			}
			awaitPayment = bill.Status != database.BillStatusPaid && bill.PaidAmount < bill.TotalAmount
		}
		if awaitPayment {
			expires := now.Add(deliveryPaymentWindow)
			delivery.Status = database.DeliveryStatusConfirmed
			delivery.PaymentExpiresAt = &expires
			if err := tx.Omit(clause.Associations).Save(&delivery).Error; err != nil {
				return err
			}
			return tx.Create(&database.DeliveryStatusHistory{
				DeliveryOrderID: delivery.ID, Status: database.DeliveryStatusConfirmed,
				Notes: "Accepted — awaiting guest payment", ChangedBy: actor,
			}).Error
		}
		// COD, or nothing left to pay: kitchen starts now.
		note := "Accepted — cash on delivery, kitchen started"
		if mode == database.DeliveryPaymentOnline {
			note = "Accepted — nothing to pay, kitchen started"
		}
		delivery.Status = database.DeliveryStatusPreparing
		if err := tx.Omit(clause.Associations).Save(&delivery).Error; err != nil {
			return err
		}
		return tx.Create(&database.DeliveryStatusHistory{
			DeliveryOrderID: delivery.ID, Status: database.DeliveryStatusPreparing,
			Notes: note, ChangedBy: actor,
		}).Error
	})
	if err != nil {
		return nil, err
	}

	if reconcileOnly {
		// Delivery is already past acceptance; only the order-approval leg needs to run.
		if delivery.OrderID != nil {
			if approveErr := database.ApproveDeliveryLinkedOrder(*delivery.OrderID, actor); approveErr != nil {
				log.Printf("delivery accept reconcile: order approval failed (business=%d order=%d): %v", businessID, orderID, approveErr)
				s.emitDeliveryUpdated(&delivery)
				return nil, approveErr
			}
			s.emitOrderApproved(&delivery)
		}
		// Single delivery.updated per reconcile — a second emit here doubled
		// operator/guest toasts.
		s.emitDeliveryUpdated(&delivery)
		// DEL-SM-8: the reconcile branch must never trust the caller's mode —
		// the delivery is already past acceptance, so no online-payment window can be
		// issued here (a pay-link email would have no expiry behind it). Accept
		// semantics are derived from state instead: COD copy when the bill is
		// still unpaid; NO acceptance email when the bill is already settled
		// (prepay wedge — the guest paid, telling them to pay cash is wrong).
		effectiveMode := database.DeliveryPaymentCashOnDelivery
		billSettled := false
		var bill database.Bill
		if err := s.db.Select("id", "status", "paid_amount", "total_amount").
			First(&bill, delivery.BillID).Error; err == nil {
			billSettled = bill.Status == database.BillStatusPaid ||
				(bill.TotalAmount > 0 && bill.PaidAmount >= bill.TotalAmount)
		}
		if !billSettled {
			// The order was never approved (the approval leg of a prior accept failed, or
			// a driver was assigned first), so the guest never received the acceptance
			// email. Send it now that the seam is healed.
			s.notifyDeliveryAccepted(&delivery, effectiveMode)
		}
		return &AcceptDeliveryResult{
			Delivery:        &delivery,
			AwaitingPayment: false,
			PaymentMode:     effectiveMode,
		}, nil
	}

	if !awaitPayment {
		// Order approval has its own transaction (inventory + history); a
		// failure here leaves delivery=preparing with order=pending, which
		// the operator sees and can retry — never silent.
		if approveErr := database.ApproveDeliveryLinkedOrder(orderID, actor); approveErr != nil {
			log.Printf("delivery accept: order approval failed (business=%d order=%d): %v", businessID, orderID, approveErr)
			// Surface the committed preparing state to the operator UI even
			// though the order-approval leg failed — the delivery tx is done.
			s.emitDeliveryUpdated(&delivery)
			return nil, approveErr
		}
	}
	s.emitDeliveryUpdated(&delivery)
	if awaitPayment {
		s.notifyDeliveryAccepted(&delivery, database.DeliveryPaymentOnline)
	} else {
		s.notifyDeliveryAccepted(&delivery, database.DeliveryPaymentCashOnDelivery)
	}
	return &AcceptDeliveryResult{
		Delivery:        &delivery,
		AwaitingPayment: awaitPayment,
		PaymentMode:     mode,
	}, nil
}

// RejectDeliveryByOrder is the Bills-queue Reject: all three legs go
// terminal, the driver (if any) is released, the unpaid bill is closed.
// limits is what the person behind the request may take off the bill.
func (s *DeliveryService) RejectDeliveryByOrder(businessID, orderID uint, actor, reason string, limits ...database.BillReductionLimit) error {
	// Narrow lookup — we only need the delivery ID to pass to cancelDeliveryLinked.
	var deliveryID uint
	err := s.db.Model(&database.DeliveryOrder{}).
		Where("business_id = ? AND order_id = ?", businessID, orderID).
		Limit(1).Pluck("id", &deliveryID).Error
	if err != nil {
		return err
	}
	if deliveryID == 0 {
		return ErrDeliveryOrderNotFound
	}
	return s.cancelDeliveryLinked(deliveryID, reason, actor, "rejected", database.DeliveryStatusCancelled, limits...)
}

// errExpiredButPaid is returned by cancelDeliveryLinked (kind=="expired") when
// the in-tx bill check finds the bill has been paid. The expiry sweep catches
// this sentinel and calls HandleDeliveryBillPaid to reconcile instead.
var errExpiredButPaid = errors.New("delivery expiry: bill is paid — reconcile instead of cancel")

// errExpiryAwaitsTransfer is returned by cancelDeliveryLinked (kind=="expired")
// while the guest may have a USDC transfer under way. The sweep leaves the
// delivery for a later run.
var errExpiryAwaitsTransfer = errors.New("delivery expiry: a USDC transfer may be under way")

// cancelDeliveryLinked is the single termination path: delivery terminal
// (written ONCE — no UnassignDriver resurrection), driver released, order
// cancelled (inventory restored if it was approved), unpaid bill closed. The
// check of a table or counter only loses the delivery's fee and driver tip.
// kind ∈ {"rejected","cancelled","expired","failed"} — selects the guest email
// copy and the status-history note. terminalStatus is the final delivery status
// to write: DeliveryStatusCancelled for cancel/reject/expiry, or
// DeliveryStatusFailed for a failed delivery (which needs the SAME downstream
// cleanup — order cancel + bill close + driver release — not just a driver
// release).
//
// All of it is one transaction under the row lock of the bill, so a guest who
// opens a USDC payment at the same moment is seen or refused, and a failure
// leaves nothing half called off.
//
// For kind=="expired" only: if the bill is found paid inside the tx (payment
// committed between the sweep's pre-check and this cancel tx), the cancel is
// aborted and errExpiredButPaid is returned so the caller can reconcile.
func (s *DeliveryService) cancelDeliveryLinked(deliveryID uint, reason, actor, kind string, terminalStatus database.DeliveryStatus, limits ...database.BillReductionLimit) error {
	var delivery database.DeliveryOrder
	var alreadyTerminal bool
	orderCancelled := func() {}
	callOff := func(tx *gorm.DB) error {
		var bill database.Bill
		var haveBill bool
		// Lock-order contract (DEL-PAY-02): bill FIRST, then delivery. The
		// payment-confirm path (applyConfirmedPaymentTx) takes only the bill
		// lock, so acquiring it here before deciding serializes cancel/expiry
		// against a settling payment — the PaidAmount we read below cannot be
		// invalidated by a payment committing mid-cancel. A non-locking
		// pre-read learns the bill ID without inverting the order.
		var pre database.DeliveryOrder
		if err := tx.Select("id", "bill_id").First(&pre, deliveryID).Error; err != nil {
			return fmt.Errorf("delivery order not found: %w", err)
		}
		if pre.BillID != 0 {
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Select("id", "bill_number", "display_number", "business_id", "table_id", "counter_id", "status", "paid_amount", "total_amount",
					"subtotal", "tax_amount", "service_fee_amount", "loyalty_discount_cents").
				First(&bill, pre.BillID).Error
			if err == nil {
				haveBill = true
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&delivery, deliveryID).Error; err != nil {
			return fmt.Errorf("delivery order not found: %w", err)
		}
		if delivery.Status.IsTerminal() {
			if kind != "expired" && delivery.Status != terminalStatus {
				return ErrDeliveryStatusTerminal // a delivered order was not cancelled
			}
			alreadyTerminal = true
			return nil // idempotent — exit early, no writes
		}
		if delivery.BillID != pre.BillID {
			return ErrDeliveryMoved // while this waited for the bill
		}

		limited := len(limits) > 0 && limits[0] != database.ReductionUnlimited
		// The cancellation writes off the whole unpaid bill, but the check below
		// looks at the delivery's own order only. Without an order, or with others
		// on the bill, that would write off dishes nobody checked.
		if limited && haveBill && !bill.AtTableOrCounter() && bill.TotalAmount > bill.PaidAmount {
			var others int64
			if delivery.OrderID != nil {
				if err := tx.Model(&database.Order{}).
					Where("bill_id = ? AND id <> ? AND status <> ?", bill.ID, *delivery.OrderID, database.OrderStatusOrderCancelled).
					Count(&others).Error; err != nil {
					return fmt.Errorf("count other orders of delivery bill: %w", err)
				}
			}
			if delivery.OrderID == nil || others > 0 {
				return database.ErrReductionNeedsManager
			}
		}
		haveOrder := delivery.OrderID != nil
		if haveOrder {
			var order database.Order
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Select("id", "bill_id", "status").First(&order, *delivery.OrderID).Error
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound) && !limited:
				haveOrder = false
			case err != nil:
				return fmt.Errorf("lock order of delivery: %w", err)
			case limited:
				if err := limits[0].CheckOrderCancelTx(tx, &order); err != nil {
					return err
				}
			}
		}

		// Expiry-specific guard: re-verify under the bill lock that the bill is
		// still unpaid. A payment committing after the sweep's pre-check but
		// before we reach here must win — "a paid order can't expire".
		if kind == "expired" {
			if delivery.Status != database.DeliveryStatusConfirmed {
				// Delivery advanced past confirmed between sweep scan and this lock —
				// treat as already handled (preparing/etc. can't be "expired").
				alreadyTerminal = true
				return nil
			}
			if haveBill && (bill.Status == database.BillStatusPaid || bill.PaidAmount >= bill.TotalAmount) {
				return errExpiredButPaid
			}
			// A USDC quote outlives the payment window, and the transfer cannot
			// be undone. A delivery's own bill gets no new quote after the window,
			// so this holds the order for one quote lifetime at most. The check
			// of a table or counter still gets them, for its other guests.
			if haveBill {
				waiting, err := database.BillAwaitsCryptoTransfer(tx, bill.ID, time.Now())
				if err != nil {
					return err
				}
				if waiting {
					return errExpiryAwaitsTransfer
				}
			}
		}

		now := time.Now().UTC()
		if haveBill {
			err := database.RefuseDeliveryCallOffTx(tx, &delivery, bill.ID, now)
			if kind == "expired" && errors.Is(err, database.ErrOnlineCheckoutInProgress) {
				return errExpiryAwaitsTransfer // the last transfer can still be reported
			}
			if err != nil {
				return err
			}
		}
		if err := database.SaveCalledOffDeliveryTx(tx, &delivery, database.DeliveryCallOff{
			Status: terminalStatus, Kind: kind, Reason: reason, Actor: actor,
		}, now); err != nil {
			return err
		}
		// An own bill that holds more than its total was open for this delivery's
		// order only, after an earlier delivery was called off. It ends as if this
		// one had not been there: without its charges, and with the alert it has.
		covered := haveBill && bill.Status == database.BillStatusPartial && bill.PaidAmount > bill.TotalAmount
		if haveBill && (bill.AtTableOrCounter() || covered) {
			if err := database.DropDeliveryChargesTx(tx, &bill, &delivery, actor); err != nil {
				return err
			}
		}
		// A partly paid bill that goes on keeps its money for the rest. Settling it
		// below asks for a refund only when that is more than the rest costs.
		var goesOn bool
		if haveBill && !bill.AtTableOrCounter() {
			if err := database.LinkDeliveryLinesTx(tx, bill.ID); err != nil {
				return err
			}
			var err error
			if goesOn, err = database.BillGoesOnWithoutDeliveryTx(tx, &bill, &delivery); err != nil {
				return err
			}
		}
		// Raised first, so that settling the bill below adds the amount to this
		// alert instead of raising a second one.
		paysTheRest := goesOn && bill.Status == database.BillStatusPartial
		if haveBill && DeliveryHeldCents(&bill) > 0 && !paysTheRest {
			if !covered {
				raiseDeliveryRefundReviewAlert(tx, &delivery, &bill, kind)
			} else if err := askDeliveryRefundTx(tx, &delivery, &bill, kind); err != nil {
				return err
			}
		}
		if haveOrder {
			committed, err := database.CancelDeliveryLinkedOrderTx(tx, *delivery.OrderID, actor, reason)
			switch {
			case err == nil:
				orderCancelled = committed
			case !isOrderAlreadyTerminalErr(err):
				return fmt.Errorf("cancel order of delivery: %w", err)
			}
		}
		if !haveBill {
			return nil
		}
		return closeBillOfCalledOffDeliveryTx(tx, &delivery, &bill, goesOn, actor, kind)
	}
	var err error
	for range callOffTries {
		// A new transaction each time: one that holds the old bill must not wait
		// for another.
		delivery = database.DeliveryOrder{}
		if err = s.db.Transaction(callOff); !errors.Is(err, ErrDeliveryMoved) {
			break
		}
	}
	if err != nil {
		// errExpiredButPaid and errExpiryAwaitsTransfer are for ExpireUnpaidDeliveries.
		return database.PauseUSDCAfterRefusal(err, actor)
	}

	// Already terminal on entry — skip all propagation, re-emission, and
	// notifications so a duplicate call is a true no-op (no second emails).
	if alreadyTerminal {
		return nil
	}

	orderCancelled()
	s.emitDeliveryCancelled(&delivery)
	s.notifyDeliveryTerminated(&delivery, kind)
	return nil
}

// closeBillOfCalledOffDeliveryTx settles the bill of a delivery that was called
// off with its order. bill is the row as it was locked, less the delivery's own
// charges. goesOn tells that a delivery's own bill stays open for something else.
func closeBillOfCalledOffDeliveryTx(tx *gorm.DB, delivery *database.DeliveryOrder, bill *database.Bill, goesOn bool, actor, kind string) error {
	// Cancelling the order settles its bill, but a failed delivery's order can
	// already be delivered.
	if err := database.SettleBillAfterCancelTx(tx, bill.ID); err != nil {
		return err
	}
	if tableCheckOverpaid(bill, delivery) {
		if err := askDeliveryRefundTx(tx, delivery, bill, kind); err != nil {
			return err
		}
	}
	// An unpaid open bill is closed; a bill carrying ANY guest money is left
	// alone and flagged for refund review instead (DEL-PAY-03) — money records
	// are never silently stranded on a cancelled/failed delivery, and refunds are
	// manual by design. The check of a table or counter stays open: its guests
	// still owe their food. So does a bill that goes on for something else, which
	// then loses what the delivery cost, as that check did above.
	if bill.AtTableOrCounter() || bill.Status != database.BillStatusOpen && bill.Status != database.BillStatusPartial {
		return nil
	}
	if goesOn {
		if err := database.TakeDeliveryOffBillTx(tx, bill.ID, delivery, actor); err != nil {
			return err
		}
	}
	// Cancelling the order can have taken its lines off.
	var now database.Bill
	if err := tx.Select("id", "total_amount").First(&now, bill.ID).Error; err != nil {
		return fmt.Errorf("reload bill of called-off delivery: %w", err)
	}
	if goesOn {
		if bill.PaidAmount > now.TotalAmount {
			return askDeliveryRefundTx(tx, delivery, bill, kind)
		}
		return nil
	}
	if bill.Status != database.BillStatusOpen || bill.PaidAmount != 0 {
		return nil
	}
	var err error
	if now.TotalAmount > 0 {
		// Operator CloseBill refuses leftover money. Delivery walk-out is
		// the explicit abandon door for an unpaid cancelled delivery.
		err = database.AbandonUnpaidOpenBillTx(tx, bill.ID, actor, "delivery cancelled unpaid")
	} else {
		err = database.CloseBillTx(tx, bill.ID)
	}
	switch {
	case errors.Is(err, database.ErrBillNotOpen):
		return nil
	case errors.Is(err, database.ErrBillHasUnpaidRemaining):
		log.Printf("delivery cancel: bill stays open (delivery=%d bill=%d): %v", delivery.ID, bill.ID, err)
		return nil
	}
	return err
}

// askDeliveryRefundTx raises the refund alert of a delivery, unless the one of a
// cancelled order is there: it asks for the delivery's charges too.
func askDeliveryRefundTx(tx *gorm.DB, delivery *database.DeliveryOrder, bill *database.Bill, kind string) error {
	asked, err := database.CancelledOrderRefundAsked(tx, bill)
	if err != nil {
		return fmt.Errorf("look for the refund alert of a delivery: %w", err)
	}
	if !asked {
		raiseDeliveryRefundReviewAlert(tx, delivery, bill, kind)
	}
	return nil
}

// raiseDeliveryRefundReviewAlert flags guest money stranded on a delivery that
// went terminal without being delivered (rejected/cancelled/expired/failed).
// The platform never auto-refunds, so the operator must review and refund
// out-of-band. Metadata carries identifiers only — amounts never enter alert
// metadata (alerts:read is a broader audience than financial:read).
func raiseDeliveryRefundReviewAlert(db *gorm.DB, delivery *database.DeliveryOrder, bill *database.Bill, kind string) {
	alertSvc := operational_alerts.NewService(db)
	if _, err := alertSvc.UpsertAlert(context.Background(), operational_alerts.UpsertAlertInput{
		BusinessID:   delivery.BusinessID,
		AlertType:    database.OperationalAlertTypePaymentRefundReview,
		ResourceType: database.OperationalAlertResourceTypeDelivery,
		ResourceID:   delivery.ID,
		Priority:     database.OperationalAlertPriorityHigh,
		Title:        "Paid delivery cancelled — refund review needed",
		Body: fmt.Sprintf(
			"Delivery #%s is %s but the guest has paid on bill #%s. Review and refund manually — automatic refunds are never issued.",
			delivery.DeliveryNumber, kind, bill.Label(),
		),
		Metadata: map[string]any{
			"delivery_id":     delivery.ID,
			"delivery_number": delivery.DeliveryNumber,
			"bill_id":         bill.ID,
			"bill_number":     bill.BillNumber,
			"display_number":  bill.DisplayNumber,
			"reason":          kind,
		},
	}); err != nil {
		log.Printf("delivery refund-review alert failed (delivery=%d bill=%d): %v", delivery.ID, bill.ID, err)
	}
}

// kitchenStepsToDelivered are the steps an accepted order takes. An order nobody
// accepted has none: accepting is what deducts its stock.
var kitchenStepsToDelivered = map[database.OrderStatus]database.OrderStatus{
	database.OrderStatusApproved:   database.OrderStatusInKitchen,
	database.OrderStatusInKitchen:  database.OrderStatusOrderReady,
	database.OrderStatusOrderReady: database.OrderStatusOrderDelivered,
}

// finishDeliveredOrder takes the ticket of a delivered order off the kitchen
// screen, also when the kitchen never marked it ready. Best effort: the delivery
// is already saved.
func (s *DeliveryService) finishDeliveredOrder(delivery *database.DeliveryOrder, actor string) {
	orderID := *delivery.OrderID
	moved := false
	// The kitchen can move the order at the same time, so each turn reads it
	// again; the spare turns are for that.
	for range 2 * len(kitchenStepsToDelivered) {
		var order database.Order
		if err := s.db.Select("id", "status").First(&order, orderID).Error; err != nil {
			log.Printf("delivery delivered: order load failed (delivery=%d order=%d): %v", delivery.ID, orderID, err)
			break
		}
		next, ok := kitchenStepsToDelivered[order.Status]
		if !ok {
			break
		}
		err := database.UpdateOrderStatus(orderID, next, actor, "")
		if err == nil {
			moved = true
		} else if !errors.Is(err, database.ErrInvalidStatusTransition) {
			log.Printf("delivery delivered: order propagation failed (delivery=%d order=%d): %v", delivery.ID, orderID, err)
			break
		}
	}
	if !moved {
		return
	}
	order, _, err := database.GetOrderByID(orderID)
	if err != nil {
		log.Printf("delivery delivered: order reload for SSE failed (delivery=%d order=%d): %v", delivery.ID, orderID, err)
		return
	}
	// Kitchen listens to order.* — without this emit the delivered order stays
	// on screen until a manual refresh.
	eventsPublishOrderUpdated(order)
	if err := operational_alerts.NewService(s.db).ResolveAlertForResource(context.Background(), delivery.BusinessID,
		database.OperationalAlertResourceTypeOrder, orderID, operational_alerts.Actor{Name: actor}, string(order.Status)); err != nil {
		log.Printf("delivery delivered: order alert resolve failed (delivery=%d order=%d): %v", delivery.ID, orderID, err)
	}
}

// DeliveryHeldCents is what the venue holds of a guest whose delivery was
// cancelled or failed. The check of a table or counter goes on without the
// delivery, so its payments are not about it.
func DeliveryHeldCents(bill *database.Bill) int64 {
	if bill.AtTableOrCounter() {
		return 0
	}
	return bill.PaidAmount
}

// tableCheckOverpaid tells that the check of a table or counter holds money for
// a delivery that was called off: more than its new total, or, when it was
// already settled, the fee and driver tip that stay on it.
func tableCheckOverpaid(bill *database.Bill, delivery *database.DeliveryOrder) bool {
	if !bill.AtTableOrCounter() || bill.PaidAmount <= 0 {
		return false
	}
	settled := bill.Status != database.BillStatusOpen && bill.Status != database.BillStatusPartial
	return bill.PaidAmount > bill.TotalAmount || settled && delivery.DeliveryFee+delivery.DriverTip > 0
}

func isOrderAlreadyTerminalErr(err error) bool {
	// database.UpdateOrderStatus returns a ValidateTransition error for
	// terminal→terminal; treat as idempotent success.
	return err != nil && errors.Is(err, database.ErrInvalidStatusTransition)
}

// notifyDeliveryAccepted sends the guest a localized email after staff accept.
// Prepay: includes the payment link and countdown. COD: confirms kitchen has
// started, and names the cash to pay when there is any.
func (s *DeliveryService) notifyDeliveryAccepted(delivery *database.DeliveryOrder, mode database.DeliveryPaymentMode) {
	if delivery.CustomerEmail == "" {
		return
	}
	business, err := database.GetBusinessByID(delivery.BusinessID)
	if err != nil {
		log.Printf("notifyDeliveryAccepted: failed to load business %d: %v", delivery.BusinessID, err)
	}
	locale := guestNotificationLocale(delivery, business)
	var title, body string
	if mode == database.DeliveryPaymentOnline {
		payURL := deliveryGuestURL(delivery, business, "pay")
		title, body = localizedAcceptedPayMessage(delivery.DeliveryNumber, payURL, int(deliveryPaymentWindow.Minutes()), locale)
	} else {
		total := "—"
		nothingDue := false
		var bill database.Bill
		if s.db != nil {
			if dbErr := s.db.Select("total_amount", "paid_amount").First(&bill, delivery.BillID).Error; dbErr == nil {
				// DEL-GT-5: format in the business currency with its real minor
				// units — never a hardcoded "$"/2-decimals (JPY has no cents).
				total = formatDeliveryMoney(bill.TotalAmount-bill.PaidAmount, businessGuestCurrency(business))
				nothingDue = bill.PaidAmount >= bill.TotalAmount
			}
		}
		if nothingDue {
			title, body = localizedAcceptedNothingDueMessage(delivery.DeliveryNumber, locale)
		} else {
			title, body = localizedAcceptedCODMessage(delivery.DeliveryNumber, total, locale)
		}
	}
	s.sendDeliveryCustomerEmail(delivery, business, "", title, body, locale)
}

// notifyDeliveryTerminated sends the guest a localized email when an order ends
// terminally. kind ∈ {"rejected","cancelled","expired"}: only "expired" has
// dedicated copy; rejected/cancelled reuse the shared cancellation path.
func (s *DeliveryService) notifyDeliveryTerminated(delivery *database.DeliveryOrder, kind string) {
	if kind == "expired" {
		if delivery.CustomerEmail == "" {
			return
		}
		business, berr := database.GetBusinessByID(delivery.BusinessID)
		if berr != nil {
			log.Printf("notifyDeliveryTerminated: failed to load business %d: %v", delivery.BusinessID, berr)
		}
		locale := guestNotificationLocale(delivery, business)
		// A partly paid order expires too: never tell that guest they paid nothing.
		var bill database.Bill
		billErr := gorm.ErrInvalidDB
		if s.db != nil {
			billErr = s.db.Select("id", "table_id", "counter_id", "paid_amount").First(&bill, delivery.BillID).Error
		}
		var title, body string
		switch {
		case billErr != nil:
			log.Printf("notifyDeliveryTerminated: failed to load bill %d: %v", delivery.BillID, billErr)
			title, body, _ = localizedGuestMessage(database.DeliveryStatusCancelled, "", locale)
		case DeliveryHeldCents(&bill) > 0:
			title, body = localizedExpiredPartlyPaidMessage(delivery.DeliveryNumber,
				formatDeliveryMoney(DeliveryHeldCents(&bill), businessGuestCurrency(business)), locale)
		case bill.PaidAmount > 0:
			// Someone paid part of the table's check, maybe this guest: claim neither.
			title, body, _ = localizedGuestMessage(database.DeliveryStatusCancelled, "", locale)
		default:
			title, body = localizedExpiredMessage(delivery.DeliveryNumber, locale)
		}
		s.sendDeliveryCustomerEmail(delivery, business, "", title, body, locale)
		return
	}
	s.notifyCancellation(delivery)
}

// DeliveryCalledOffWithBill does what follows when a delivery went with its bill,
// which was voided or closed, or with its order, which the guest cancelled. Those
// who did that announce the bill and the order themselves.
func (s *DeliveryService) DeliveryCalledOffWithBill(delivery database.DeliveryOrder) {
	events.GetHub().PublishJSON(delivery.BusinessID, "delivery.cancelled", &delivery)
	if err := operational_alerts.NewService(s.db).ResolveAlertForResource(context.Background(), delivery.BusinessID,
		database.OperationalAlertResourceTypeDelivery, delivery.ID, operational_alerts.Actor{Name: delivery.CancelledBy}, string(delivery.Status)); err != nil {
		log.Printf("delivery called off with its bill: alert resolve failed (delivery=%d): %v", delivery.ID, err)
	}
	s.notifyCancellation(&delivery)
}

func (s *DeliveryService) emitDeliveryUpdated(delivery *database.DeliveryOrder) {
	events.GetHub().PublishJSON(delivery.BusinessID, "delivery.updated", delivery)
}

func (s *DeliveryService) emitDeliveryCancelled(delivery *database.DeliveryOrder) {
	events.GetHub().PublishJSON(delivery.BusinessID, "delivery.cancelled", delivery)
	if delivery.OrderID != nil {
		// X-7: carry BOTH `id` and `order_id` plus reason/cancelled_by so the
		// payload matches server.publishOrderCancelledEvent additively.
		events.GetHub().PublishJSON(delivery.BusinessID, "order.cancelled", map[string]interface{}{
			"id":           *delivery.OrderID,
			"order_id":     *delivery.OrderID,
			"bill_id":      delivery.BillID,
			"status":       "cancelled",
			"reason":       delivery.CancellationReason,
			"cancelled_by": delivery.CancelledBy,
		})
	}
}

// eventsPublishOrderUpdated pushes an order.updated SSE event to the hub.
// Used by the payment hook to surface kitchen-ready state after bill payment.
func eventsPublishOrderUpdated(order *database.Order) {
	if order == nil {
		return
	}
	if err := database.HydrateOrderSnapshotForWire(order); err != nil {
		log.Printf("order.updated snapshot hydrate failed: order_id=%d error=%v", order.ID, err)
		order.Items = ""
	}
	events.GetHub().PublishJSON(order.BusinessID, "order.updated", order)
}
