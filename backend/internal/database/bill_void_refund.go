package database

// IMP-15: bill-level void and per-payment refund.
//
// VoidBill cancels an unpaid bill (no confirmed payments yet) and flips it to
// BillStatusVoided. RefundBillPayment reverses a single confirmed payment row
// on a bill and decrements bill.paid_amount accordingly.
//
// Both helpers run inside a single transaction with row-level locking on the
// bill (and the target payment, where applicable) to serialize concurrent
// edits with AdjustBillItem / ConfirmPendingAlternativePayment / CloseBill.
// They also write a BillHistoryEvent so the existing audit timeline picks up
// the action, and they leave the comp_void_audit row to the middleware in
// server/manager_pin.go (which already wrote one before the handler ran).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BillHistoryEventBillVoided and BillHistoryEventPaymentRefunded extend the
// existing history-event vocabulary so the bill-details modal can surface
// IMP-15 actions in the timeline alongside item voids and bill closures.
const (
	BillHistoryEventBillVoided      = "bill.voided"
	BillHistoryEventCryptoPaused    = "bill.crypto_paused"
	BillHistoryEventPaymentRecorded = "payment.recorded"
	BillHistoryEventPaymentRefunded = "payment.refunded"
)

// ErrBillCannotBeVoided is returned when VoidBill is called on a bill that
// already has at least one confirmed payment (operators must refund those
// payments individually instead) or on a bill that is already voided/closed.
var ErrBillCannotBeVoided = errors.New("bill has payments or is already closed; refund payments instead of voiding")

// ErrPaymentNotRefundable is returned when RefundBillPayment is asked to
// refund a payment that is already reversed/refunded, never confirmed, or
// belongs to a different bill.
var ErrPaymentNotRefundable = errors.New("payment is not in a refundable state")

// ErrPaymentRefundInProgress is returned while a refund_pending payment may
// still be in the hands of the request that claimed it.
var ErrPaymentRefundInProgress = fmt.Errorf("%w: a refund is already in progress", ErrPaymentNotRefundable)

// PaymentRefundStaleAfter is how long a refund may stay in refund_pending. It is
// well past the payment plugins' HTTP timeouts, so an older claim belongs to a
// refund that was interrupted: the process stopped or the ledger write failed.
const PaymentRefundStaleAfter = 5 * time.Minute

// ErrBillVoidLiveKitchenTickets is returned when VoidBill is called while expo
// still owes this check food (approved / in_kitchen / ready). Voiding would
// leave those tickets attached to a terminal bill: the line keeps plating,
// inventory is already deducted, and there is no open check left to charge
// against (#704 — same class as the merged-away bill 1132, different door).
// The same rule CloseBillWithHistory and ClearTable apply on their doors.
var ErrBillVoidLiveKitchenTickets = errors.New("bill still has live kitchen tickets; bump or cancel them before voiding")

// ErrBillVoidPaymentOnItsWay is returned while a guest is paying the bill with
// USDC. The transfer cannot be stopped, so it would reach a voided bill and
// staff would have to send it back by hand. The bill takes no new USDC payment
// after this refusal, so the void goes through within CryptoQuotePauseDuration.
var ErrBillVoidPaymentOnItsWay = errors.New("a guest is paying this bill with USDC right now")

// MarkPaymentRefundPending atomically claims a confirmed payment for an
// external provider refund. The PSP call happens outside this transaction, but
// duplicate requests will now see refund_pending instead of confirmed and will
// not call the provider a second time.
func MarkPaymentRefundPending(billID, paymentID uint) (*Payment, error) {
	var result *Payment
	err := db.Transaction(func(tx *gorm.DB) error {
		var payment Payment
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&payment, paymentID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("payment not found")
			}
			return fmt.Errorf("failed to lock payment: %w", err)
		}
		if payment.BillID != billID {
			return fmt.Errorf("payment does not belong to this bill")
		}
		if payment.Status != PaymentStatusConfirmed {
			return ErrPaymentNotRefundable
		}

		now := time.Now()
		if err := tx.Model(&Payment{}).
			Where("id = ? AND status = ?", payment.ID, PaymentStatusConfirmed).
			Updates(map[string]interface{}{
				"status":     PaymentStatusRefundPending,
				"updated_at": now,
			}).Error; err != nil {
			return fmt.Errorf("failed to mark payment refund pending: %w", err)
		}
		payment.Status = PaymentStatusRefundPending
		payment.UpdatedAt = now
		result = &payment
		return nil
	})
	return result, err
}

// RestorePaymentRefundPending rolls a provider-refund claim back to confirmed
// when the provider refund failed before any local ledger reversal happened.
func RestorePaymentRefundPending(paymentID uint) error {
	now := time.Now()
	if err := db.Model(&Payment{}).
		Where("id = ? AND status = ?", paymentID, PaymentStatusRefundPending).
		Updates(map[string]interface{}{
			"status":     PaymentStatusConfirmed,
			"updated_at": now,
		}).Error; err != nil {
		return fmt.Errorf("failed to restore payment refund state: %w", err)
	}
	return nil
}

// TakeOverStalePaymentRefund claims a refund that was interrupted, so exactly
// one caller can finish it. It says nothing about the provider: the money may or
// may not have gone back, and the caller must find out before refunding.
func TakeOverStalePaymentRefund(billID, paymentID uint) (*Payment, error) {
	now := time.Now()
	res := db.Model(&Payment{}).
		Where("id = ? AND bill_id = ? AND status = ? AND updated_at < ?",
			paymentID, billID, PaymentStatusRefundPending, now.Add(-PaymentRefundStaleAfter)).
		Update("updated_at", now)
	if res.Error != nil {
		return nil, fmt.Errorf("failed to take over payment refund: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, ErrPaymentRefundInProgress
	}
	var payment Payment
	if err := db.First(&payment, paymentID).Error; err != nil {
		return nil, fmt.Errorf("failed to load payment: %w", err)
	}
	return &payment, nil
}

// ReleaseStalePaymentRefund puts the payment of an interrupted refund back to
// confirmed, so that a provider notice about it can be booked. It reports false
// while the refund may still be running.
func ReleaseStalePaymentRefund(paymentID uint) (bool, error) {
	now := time.Now()
	res := db.Model(&Payment{}).
		Where("id = ? AND status = ? AND updated_at < ?",
			paymentID, PaymentStatusRefundPending, now.Add(-PaymentRefundStaleAfter)).
		Updates(map[string]interface{}{"status": PaymentStatusConfirmed, "updated_at": now})
	if res.Error != nil {
		return false, fmt.Errorf("failed to release payment refund: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// ListUnreportedInterruptedRefunds returns payments that have been in
// refund_pending since before cutoff and have had no refund-review alert since.
func ListUnreportedInterruptedRefunds(ctx context.Context, cutoff time.Time, limit int) ([]Payment, error) {
	var payments []Payment
	err := db.WithContext(ctx).
		Select("id", "bill_id", "tx_hash", "payment_method", "updated_at").
		Where("status = ? AND updated_at < ?", PaymentStatusRefundPending, cutoff).
		Where(`NOT EXISTS (SELECT 1 FROM operational_alerts a
			WHERE a.alert_type = ? AND a.resource_type = ? AND a.resource_id = payments.id
			  AND a.last_event_at >= payments.updated_at)`,
			OperationalAlertTypePaymentRefundReview, OperationalAlertResourceTypePayment).
		Order("updated_at ASC").
		Limit(limit).
		Find(&payments).Error
	if err != nil {
		return nil, fmt.Errorf("failed to list interrupted refunds: %w", err)
	}
	return payments, nil
}

// VoidBill marks an unpaid bill as voided and appends a history event. It
// refuses to operate on bills with confirmed payments — those must go through
// RefundBillPayment first (one call per payment row). A delivery on the bill that
// has not left yet is called off with it.
func VoidBill(billID uint, actor, reason string) (*Bill, error) {
	trimmedReason := strings.TrimSpace(reason)
	if trimmedReason == "" {
		return nil, fmt.Errorf("void reason is required")
	}

	var result *Bill
	var calledOff []DeliveryOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		var bill Bill
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&bill, billID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("bill not found")
			}
			return fmt.Errorf("failed to lock bill: %w", err)
		}

		switch bill.Status {
		case BillStatusVoided:
			return ErrBillCannotBeVoided
		case BillStatusClosed:
			return ErrBillCannotBeVoided
		}

		if bill.PaidAmount > 0 {
			// Refuse to void a bill that has captured money — the operator
			// must refund the underlying payment(s) first. This keeps the
			// money-wire contract sane: PaidAmount only goes down via an
			// audited refund path, never silently zeroed by a void.
			return ErrBillCannotBeVoided
		}

		// Refuse before any write: a voided check cannot pay for food that is
		// still being cooked. Pending sends are NOT live work — they never
		// fired and never deducted inventory, and they are auto-cancelled
		// below, so they must not block a legitimate void.
		liveKitchen, err := countLiveKitchenTicketsTx(tx, bill.ID)
		if err != nil {
			return err
		}
		if liveKitchen > 0 {
			return ErrBillVoidLiveKitchenTickets
		}

		now := time.Now()
		reserved, err := billReservationsTx(tx, &bill, reservationsBeside{}, now)
		if err != nil {
			return err
		}
		if reserved.anyOpened() {
			return ErrBillVoidPaymentOnItsWay
		}

		beforeStatus := bill.Status
		updates := map[string]interface{}{
			"status":     BillStatusVoided,
			"closed_at":  &now,
			"updated_at": now,
		}
		if err := updateBillLifecycleTx(tx, bill.ID, updates); err != nil {
			return fmt.Errorf("failed to mark bill voided: %w", err)
		}
		// B-7: voiding the bill orphans its pending orders and its delivery the
		// same way a close does — call them off in the same transaction.
		if calledOff, err = cancelPendingOrdersForClosedBillTx(tx, &bill, actor, true); err != nil {
			return err
		}
		// Nobody can pay a voided bill any more.
		if err := releaseBillReservationsTx(tx, bill.ID, now); err != nil {
			return err
		}

		// The bill is unpaid (VoidBill refuses bills with captured money), so any
		// points the guest redeemed on it come back.
		if err := ReturnRedeemedPointsTx(tx, &bill); err != nil {
			return err
		}

		event := BillHistoryEvent{
			BillID:     bill.ID,
			BusinessID: bill.BusinessID,
			EventType:  BillHistoryEventBillVoided,
			Actor:      actor,
			Reason:     trimmedReason,
			Details: map[string]interface{}{
				"status_before": string(beforeStatus),
				"status_after":  string(BillStatusVoided),
				// Dollars — BillHistoryEvent.Details has no MarshalJSON conversion.
				"total_amount": float64(bill.TotalAmount) / 100.0,
			},
		}
		if err := tx.Create(&event).Error; err != nil {
			return fmt.Errorf("failed to record void history: %w", err)
		}

		// Re-fetch to return the canonical row with the new fields applied.
		var refreshed Bill
		if err := tx.First(&refreshed, bill.ID).Error; err != nil {
			return fmt.Errorf("failed to reload bill after void: %w", err)
		}
		result = &refreshed
		return nil
	})
	if errors.Is(err, ErrBillVoidPaymentOnItsWay) {
		pauseCryptoQuotes(billID, nil, actor)
	}
	if err == nil {
		notifyDeliveriesCalledOff(calledOff)
	}
	return result, err
}

// RefundBillPayment marks a single confirmed payment as refunded and subtracts
// its amount + tip from the parent bill. An open or partial bill reflows its
// status; a closed or paid bill stays terminal so the table is not re-occupied.
// The caller is responsible for any external refund (Stripe / MP / on-chain) —
// this function is the bookkeeping side only, matching IMP-15's strict scope.
func RefundBillPayment(billID, paymentID uint, actor, reason string) (*Bill, *Payment, error) {
	trimmedReason := strings.TrimSpace(reason)
	if trimmedReason == "" {
		return nil, nil, fmt.Errorf("refund reason is required")
	}

	var resultBill *Bill
	var resultPayment *Payment

	err := db.Transaction(func(tx *gorm.DB) error {
		var bill Bill
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&bill, billID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("bill not found")
			}
			return fmt.Errorf("failed to lock bill: %w", err)
		}

		var payment Payment
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&payment, paymentID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("payment not found")
			}
			return fmt.Errorf("failed to lock payment: %w", err)
		}

		if payment.BillID != bill.ID {
			return fmt.Errorf("payment does not belong to this bill")
		}

		if payment.Status != PaymentStatusConfirmed && payment.Status != PaymentStatusRefundPending {
			// Refuse pending / failed / already-reversed / already-refunded
			// payments. The frontend only offers confirmed payments anyway,
			// but defend in depth.
			return ErrPaymentNotRefundable
		}

		var splitShareForRefund *BillSplitShare
		var linkedSplitShare BillSplitShare
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("bill_id = ? AND payment_id = ? AND status = ?", bill.ID, payment.ID, BillSplitShareStatusSettled).
			Take(&linkedSplitShare).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("failed to lock linked split share for refund: %w", err)
			}
		} else {
			splitShareForRefund = &linkedSplitShare
		}

		newPaid := bill.PaidAmount - payment.Amount
		if newPaid < 0 {
			newPaid = 0
		}
		newTip := bill.TipAmount - payment.TipAmount
		if newTip < 0 {
			newTip = 0
		}

		billUpdates, newStatus, err := settleBillTx(tx, &bill, newPaid, changeRefund)
		if err != nil {
			return err
		}

		now := time.Now()
		billUpdates["paid_amount"] = newPaid
		billUpdates["tip_amount"] = newTip
		billUpdates["updated_at"] = now
		if err := saveSettledBillTx(tx, &bill, billUpdates, newStatus); err != nil {
			return fmt.Errorf("failed to update bill after refund: %w", err)
		}

		paymentUpdates := map[string]interface{}{
			"status":      PaymentStatusRefunded,
			"updated_at":  now,
			"reversed_at": &now,
		}
		if err := tx.Model(&Payment{}).Where("id = ?", payment.ID).Updates(paymentUpdates).Error; err != nil {
			return fmt.Errorf("failed to mark payment refunded: %w", err)
		}

		if splitShareForRefund != nil {
			splitShareUpdates := map[string]interface{}{
				"status":          BillSplitShareStatusReleased,
				"released_at":     &now,
				"hold_expires_at": nil,
				"updated_at":      now,
			}
			if err := tx.Model(&BillSplitShare{}).
				Where("id = ? AND status = ?", splitShareForRefund.ID, BillSplitShareStatusSettled).
				Updates(splitShareUpdates).Error; err != nil {
				return fmt.Errorf("failed to release split share after refund: %w", err)
			}
			splitShareForRefund.Status = BillSplitShareStatusReleased
			splitShareForRefund.ReleasedAt = &now
			splitShareForRefund.HoldExpiresAt = nil
			splitShareForRefund.UpdatedAt = now
		}

		// Roll back the business-level revenue aggregate so the dashboard
		// doesn't double-count the now-reversed payment. Mirrors the
		// ReversePluginPayment path so chain reorgs and operator refunds use
		// the same accounting reset.
		recognizedBillDelta := int64(0)
		if bill.PaidAmount > 0 && newPaid == 0 {
			recognizedBillDelta = -1
		}
		if _, _, err := incrementBusinessRevenueAggregateTx(tx, bill.BusinessID, -payment.Amount, -payment.TipAmount, recognizedBillDelta); err != nil {
			return fmt.Errorf("failed to update revenue aggregate for refund: %w", err)
		}

		eventDetails := map[string]interface{}{
			"payment_id":     payment.ID,
			"payment_method": payment.PaymentMethod,
			// Dollars — BillHistoryEvent.Details has no MarshalJSON conversion.
			"amount":        float64(payment.Amount) / 100.0,
			"tip_amount":    float64(payment.TipAmount) / 100.0,
			"paid_before":   float64(bill.PaidAmount) / 100.0,
			"paid_after":    float64(newPaid) / 100.0,
			"status_before": string(bill.Status),
			"status_after":  string(newStatus),
		}
		if splitShareForRefund != nil {
			eventDetails["split_share_id"] = splitShareForRefund.ID
			eventDetails["split_share_status_after"] = string(BillSplitShareStatusReleased)
		}

		event := BillHistoryEvent{
			BillID:     bill.ID,
			BusinessID: bill.BusinessID,
			EventType:  BillHistoryEventPaymentRefunded,
			Actor:      actor,
			Reason:     trimmedReason,
			Details:    eventDetails,
		}
		if err := tx.Create(&event).Error; err != nil {
			return fmt.Errorf("failed to record refund history: %w", err)
		}

		var refreshedBill Bill
		if err := tx.First(&refreshedBill, bill.ID).Error; err != nil {
			return fmt.Errorf("failed to reload bill after refund: %w", err)
		}
		var refreshedPayment Payment
		if err := tx.First(&refreshedPayment, payment.ID).Error; err != nil {
			return fmt.Errorf("failed to reload payment after refund: %w", err)
		}
		resultBill = &refreshedBill
		resultPayment = &refreshedPayment
		return nil
	})

	return resultBill, resultPayment, err
}

// RefundBillAlternativePayment reverses a single confirmed non-crypto payment
// row. When the alternative payment settled a split share, the linked share is
// released and its per-share tip is reversed from the parent bill too.
func RefundBillAlternativePayment(billID, alternativePaymentID uint, actor, reason string) (*Bill, *AlternativePayment, error) {
	trimmedReason := strings.TrimSpace(reason)
	if trimmedReason == "" {
		return nil, nil, fmt.Errorf("refund reason is required")
	}

	var resultBill *Bill
	var resultPayment *AlternativePayment

	err := db.Transaction(func(tx *gorm.DB) error {
		var bill Bill
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&bill, billID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("bill not found")
			}
			return fmt.Errorf("failed to lock bill: %w", err)
		}

		var payment AlternativePayment
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&payment, alternativePaymentID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("alternative payment not found")
			}
			return fmt.Errorf("failed to lock alternative payment: %w", err)
		}

		if payment.BillID != bill.ID {
			return fmt.Errorf("alternative payment does not belong to this bill")
		}
		if payment.Status != AltPaymentStatusConfirmed {
			return ErrPaymentNotRefundable
		}
		// Provider checkouts keep a tracker row here next to their Payment. Only
		// the Payment can be refunded: it is what reaches the provider.
		if !slices.Contains(billManagedAlternativePaymentMethodStrings, string(payment.PaymentMethod)) {
			return ErrPaymentNotRefundable
		}

		var splitShareForRefund *BillSplitShare
		var linkedSplitShare BillSplitShare
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("bill_id = ? AND alternative_payment_id = ? AND status = ?", bill.ID, payment.ID, BillSplitShareStatusSettled).
			Take(&linkedSplitShare).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return fmt.Errorf("failed to lock linked split share for alternative refund: %w", err)
			}
		} else {
			splitShareForRefund = &linkedSplitShare
		}

		// Reverse the tip that was booked when this payment settled. A split
		// share carries its own per-share tip; a plain (non-split) manual
		// payment carries the tip on the payment row itself. Ignoring the
		// latter left bill.TipAmount, tips analytics, and the revenue
		// aggregate crediting a tip the cash drawer already logged going out
		// on refund — books vs drawer diverged forever (R3-BP-1). Crypto
		// RefundBillPayment already reverses payment.TipAmount; mirror it.
		refundTip := payment.TipAmountCents
		if splitShareForRefund != nil {
			refundTip = splitShareForRefund.TipCents
		}

		newPaid := bill.PaidAmount - payment.Amount
		if newPaid < 0 {
			newPaid = 0
		}
		newTip := bill.TipAmount - refundTip
		if newTip < 0 {
			newTip = 0
		}

		billUpdates, newStatus, err := settleBillTx(tx, &bill, newPaid, changeRefund)
		if err != nil {
			return err
		}

		now := time.Now()
		billUpdates["paid_amount"] = newPaid
		billUpdates["tip_amount"] = newTip
		billUpdates["updated_at"] = now
		if err := saveSettledBillTx(tx, &bill, billUpdates, newStatus); err != nil {
			return fmt.Errorf("failed to update bill after alternative refund: %w", err)
		}

		if err := tx.Model(&AlternativePayment{}).Where("id = ?", payment.ID).Updates(map[string]interface{}{
			"status":     AltPaymentStatusRefunded,
			"updated_at": now,
		}).Error; err != nil {
			return fmt.Errorf("failed to mark alternative payment refunded: %w", err)
		}
		if err := AttachCashRegisterMovementForAlternativePaymentTx(
			tx,
			bill.BusinessID,
			payment,
			CashRegisterMovementTypeCashRefund,
			alternativePaymentTotalCashCents(payment),
			CashRegisterActor{Label: "system:refund"},
			now,
		); err != nil {
			return fmt.Errorf("failed to attach cash register refund movement: %w", err)
		}

		if splitShareForRefund != nil {
			if err := tx.Model(&BillSplitShare{}).
				Where("id = ? AND status = ?", splitShareForRefund.ID, BillSplitShareStatusSettled).
				Updates(map[string]interface{}{
					"status":          BillSplitShareStatusReleased,
					"released_at":     &now,
					"hold_expires_at": nil,
					"updated_at":      now,
				}).Error; err != nil {
				return fmt.Errorf("failed to release split share after alternative refund: %w", err)
			}
			splitShareForRefund.Status = BillSplitShareStatusReleased
			splitShareForRefund.ReleasedAt = &now
			splitShareForRefund.HoldExpiresAt = nil
			splitShareForRefund.UpdatedAt = now
		}

		recognizedBillDelta := int64(0)
		if bill.PaidAmount > 0 && newPaid == 0 {
			recognizedBillDelta = -1
		}
		if _, _, err := incrementBusinessRevenueAggregateTx(tx, bill.BusinessID, -payment.Amount, -refundTip, recognizedBillDelta); err != nil {
			return fmt.Errorf("failed to update revenue aggregate for alternative refund: %w", err)
		}

		eventDetails := map[string]interface{}{
			"alternative_payment_id": payment.ID,
			"payment_method":         payment.PaymentMethod,
			// Dollars — BillHistoryEvent.Details has no MarshalJSON conversion.
			"amount":        float64(payment.Amount) / 100.0,
			"tip_amount":    float64(refundTip) / 100.0,
			"paid_before":   float64(bill.PaidAmount) / 100.0,
			"paid_after":    float64(newPaid) / 100.0,
			"status_before": string(bill.Status),
			"status_after":  string(newStatus),
		}
		if splitShareForRefund != nil {
			eventDetails["split_share_id"] = splitShareForRefund.ID
			eventDetails["split_share_status_after"] = string(BillSplitShareStatusReleased)
		}

		event := BillHistoryEvent{
			BillID:     bill.ID,
			BusinessID: bill.BusinessID,
			EventType:  BillHistoryEventPaymentRefunded,
			Actor:      actor,
			Reason:     trimmedReason,
			Details:    eventDetails,
		}
		if err := tx.Create(&event).Error; err != nil {
			return fmt.Errorf("failed to record alternative refund history: %w", err)
		}

		var refreshedBill Bill
		if err := tx.First(&refreshedBill, bill.ID).Error; err != nil {
			return fmt.Errorf("failed to reload bill after alternative refund: %w", err)
		}
		var refreshedPayment AlternativePayment
		if err := tx.First(&refreshedPayment, payment.ID).Error; err != nil {
			return fmt.Errorf("failed to reload alternative payment after refund: %w", err)
		}
		resultBill = &refreshedBill
		resultPayment = &refreshedPayment
		return nil
	})

	return resultBill, resultPayment, err
}

// ListCompVoidAuditForBill returns the void and refund audit rows of one bill,
// newest first. target_id holds the ID of whatever target_type names, so each
// type is matched by its own IDs: a refund is filed under its payment, and a
// payment can share its number with an unrelated bill, even at another venue.
//
// bill_item rows are left out. The route that writes them covers quantity
// changes as well as voids and files both as "void"; the bill history tells
// them apart.
func ListCompVoidAuditForBill(billID uint, limit int) ([]CompVoidAudit, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}

	// Literal ID lists, not subqueries: Postgres can then use the
	// (target_type, target_id) index for every branch of the OR.
	targets := db.Where("target_type = ? AND target_id = ?", "bill", strconv.FormatUint(uint64(billID), 10))
	for _, source := range []struct {
		targetType string
		model      any
	}{
		{"payment", &Payment{}},
		{"alternative_payment", &AlternativePayment{}},
	} {
		var ids []uint
		if err := db.Model(source.model).Where("bill_id = ?", billID).Pluck("id", &ids).Error; err != nil {
			return nil, fmt.Errorf("failed to list %s IDs for bill audit log: %w", source.targetType, err)
		}
		if len(ids) == 0 {
			continue
		}
		targetIDs := make([]string, len(ids))
		for i, id := range ids {
			targetIDs[i] = strconv.FormatUint(uint64(id), 10)
		}
		targets = targets.Or("target_type = ? AND target_id IN ?", source.targetType, targetIDs)
	}

	var rows []CompVoidAudit
	if err := db.
		Where(targets).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("failed to list bill audit log: %w", err)
	}
	return rows, nil
}

// SettledBillRefundCents returns how much of a paid or closed bill went back to
// the guests, by a refund or a dispute, or 0. It reads payments only when less
// than the total is left on the bill, so an ordinary paid bill costs no query. A
// bill that was closed before it was paid in full lacks money too, so no more
// counts than the refunded payments held.
func SettledBillRefundCents(db *gorm.DB, bill *Bill) (int64, error) {
	if bill.Status != BillStatusPaid && bill.Status != BillStatusClosed {
		return 0, nil
	}
	missing := bill.TotalAmount - max(bill.PaidAmount, 0)
	if missing <= billPaymentAmountTolerance {
		return 0, nil
	}
	// Refunds in steps and disputes lower the amount of a payment and add up in
	// their own columns. A refund by staff or a full reversal leaves on the
	// payment the amount it took. The bill never counted a double payment.
	var refunded int64
	err := db.Raw(`SELECT CAST(COALESCE((
			SELECT SUM(provider_refunded_cents + provider_disputed_cents + CASE WHEN status IN ? THEN amount ELSE 0 END)
			FROM payments WHERE bill_id = ? AND NOT EXISTS (
				SELECT 1 FROM alternative_payments trackers
				WHERE trackers.bill_id = payments.bill_id AND trackers.resolution_reason = ?
					AND payments.tx_hash = 'plugin_' || trackers.participant_addr)
		), 0) + COALESCE((
			SELECT SUM(amount) FROM alternative_payments WHERE bill_id = ? AND status = ?
		), 0) AS BIGINT)`, ReversedOrRefundedPaymentStatuses, bill.ID, SplitShareDoublePaidReason, bill.ID, AltPaymentStatusRefunded).Scan(&refunded).Error
	if err != nil {
		return 0, err
	}
	return min(missing, refunded), nil
}
