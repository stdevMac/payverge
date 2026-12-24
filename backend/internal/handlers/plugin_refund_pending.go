package handlers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/metrics"
	"github.com/stdevmac/payverge/backend/internal/plugins"
	"github.com/stdevmac/payverge/backend/internal/server"
	"github.com/stdevmac/payverge/backend/internal/services/operational_alerts"
)

// A card refund claims its payment (refund_pending), calls the provider and then
// writes the ledger. When the process stops or the database fails in between,
// the row stays refund_pending and nobody knows whether the money went back.
//
// The provider's idempotency key alone does not make a blind retry safe: the key
// is the same (it is built from the payment and the amount, which cannot change
// while the row is refund_pending), but Stripe and MercadoPago only promise to
// remember it for about a day, PayPal for up to 45. So the provider is asked
// first, and the same refund is sent again only when it says none was made.

const (
	interruptedRefundAlertAfter = 15 * time.Minute
	interruptedRefundAlertBatch = 100
)

// finishInterruptedPluginRefund completes a refund that stopped half way. It
// refuses while the first attempt may still be running.
func finishInterruptedPluginRefund(bill *database.Bill, paymentID uint, actor, reason string) (*database.Bill, *database.Payment, error) {
	payment, err := database.TakeOverStalePaymentRefund(bill.ID, paymentID)
	if err != nil {
		return nil, nil, err
	}
	refunded, err := providerMadeRefund(bill, payment)
	if err != nil {
		log.Printf("Interrupted refund of payment %d on bill %d left open: %v", payment.ID, bill.ID, err)
		alertInterruptedRefund(context.Background(), bill, payment, err.Error())
		return nil, nil, fmt.Errorf("%w: %v", errPluginRefundStateUnknown, err)
	}
	if !refunded {
		if err := refundClaimedPluginPayment(bill.BusinessID, payment); err != nil {
			return nil, nil, err
		}
	}
	updatedBill, refundedPayment, err := database.RefundBillPayment(bill.ID, payment.ID, actor, reason)
	if err != nil {
		return nil, nil, err
	}
	if err := operational_alerts.NewService(database.GetDB()).ResolveAlertForResource(context.Background(), bill.BusinessID,
		database.OperationalAlertResourceTypePayment, payment.ID, operational_alerts.Actor{Name: "payment"}, "refund finished"); err != nil {
		log.Printf("Failed to resolve interrupted-refund alert of payment %d: %v", payment.ID, err)
	}
	return updatedBill, refundedPayment, nil
}

// providerMadeRefund asks the provider whether the refund of everything left on
// payment was made. It returns an error unless the answer is a clear yes or no.
func providerMadeRefund(bill *database.Bill, payment *database.Payment) (bool, error) {
	paymentPlugin, providerPaymentID, err := refundPluginForPayment(payment)
	if err != nil {
		return false, err
	}
	reconciler, ok := paymentPlugin.(plugins.PaymentReconciler)
	if !ok {
		return false, errors.New("the provider cannot be asked about this payment")
	}
	response, err := reconciler.ReconcilePayment(bill.BusinessID, bill.ID, providerPaymentID)
	if err != nil {
		return false, fmt.Errorf("provider lookup failed: %w", err)
	}
	if response == nil || !response.Success {
		return false, errors.New("the provider did not find this payment")
	}
	if response.BillID != 0 && response.BillID != bill.ID {
		return false, fmt.Errorf("the provider links this payment to bill %d", response.BillID)
	}
	switch strings.ToLower(strings.TrimSpace(response.Status)) {
	case "refunded":
		return true, nil
	case "completed":
		// Refunds booked before this one are part of the provider's total.
		var unbooked int64
		if response.RefundedCumulativeCents != nil {
			unbooked = *response.RefundedCumulativeCents - payment.ProviderRefundedCents
		}
		if unbooked == 0 {
			return false, nil
		}
		if unbooked >= payment.Amount+payment.TipAmount {
			return true, nil
		}
		return false, fmt.Errorf("the provider reports another refund of %d cents", unbooked)
	default:
		return false, fmt.Errorf("the provider reports status %q", response.Status)
	}
}

// captureAlreadyRefunded reports whether the provider says the whole capture went
// back to the guest. Providers refuse to refund it again, and forget the
// idempotency key of the first refund after a while.
func captureAlreadyRefunded(paymentPlugin plugins.PaymentPlugin, businessID, billID uint, paymentID string) bool {
	reconciler, ok := paymentPlugin.(plugins.PaymentReconciler)
	if !ok {
		return false
	}
	response, err := reconciler.ReconcilePayment(businessID, billID, paymentID)
	return err == nil && response != nil && response.Success &&
		(response.BillID == 0 || response.BillID == billID) &&
		strings.EqualFold(strings.TrimSpace(response.Status), "refunded")
}

// holdNoticeDuringRefund handles a provider refund or dispute notice for a
// payment staff are refunding. The staff refund owns the books, so the notice is
// answered 503 and the provider sends it again: by then that refund is either
// booked (the notice is a no-op) or given up (the notice is booked). A claim
// past PaymentRefundStaleAfter was interrupted; it is ended so this notice can be
// booked, and interrupted is true. answered means the response was written.
func holdNoticeDuringRefund(c *gin.Context, pluginName string, payment *database.Payment, response *plugins.WebhookResponse) (interrupted, answered bool) {
	if payment == nil || payment.Status != database.PaymentStatusRefundPending || !noticeChangesPayment(payment, response) {
		return false, false
	}
	released, err := database.ReleaseStalePaymentRefund(payment.ID)
	if err != nil {
		log.Printf("Failed to end interrupted refund of payment %d: %v", payment.ID, err)
		server.RespondWithError(c, http.StatusInternalServerError, "", "Webhook processing failed")
		return false, true
	}
	if released {
		log.Printf("Refund of payment %d was interrupted; booking the %s notice instead", payment.ID, pluginName)
		return true, false
	}
	c.Set(pluginWebhookFailureReasonKey, metrics.WebhookFailureCapturePending)
	c.Header("Retry-After", strconv.Itoa(pluginCapturePendingRetryAfterSeconds))
	server.RespondWithError(c, http.StatusServiceUnavailable, "", "A refund of this payment is in progress; retry later")
	return false, true
}

// noticeChangesPayment reports whether a notice moves money that is not booked
// yet. A replayed total proves nothing about the refund in progress.
func noticeChangesPayment(payment *database.Payment, response *plugins.WebhookResponse) bool {
	newRefund := response.RefundedCumulativeCents != nil && *response.RefundedCumulativeCents > payment.ProviderRefundedCents
	switch {
	case response.DisputedCents != nil:
		return newRefund || *response.DisputedCents != payment.ProviderDisputedCents
	case response.Status == "dispute_reinstated":
		return false // carries no amount, so it is never booked
	case response.RefundedCumulativeCents != nil:
		return newRefund
	default:
		return true
	}
}

func alertInterruptedRefund(ctx context.Context, bill *database.Bill, payment *database.Payment, detail string) {
	metadata := map[string]any{
		"transaction_hash": payment.TxHash,
		"provider":         payment.PaymentMethod,
		"ledger_applied":   false,
	}
	if detail != "" {
		metadata["reconciliation_note"] = detail
	}
	if err := operational_alerts.NewService(database.GetDB()).CreateInterruptedRefundAlert(ctx, *bill, payment.ID, metadata); err != nil {
		log.Printf("Failed to raise interrupted-refund alert for payment %d: %v", payment.ID, err)
	}
}

// AlertInterruptedPluginRefunds raises one alert for every refund that stopped
// half way and that nobody has finished since. It returns how many it raised.
func AlertInterruptedPluginRefunds(ctx context.Context, now time.Time) (int, error) {
	payments, err := database.ListUnreportedInterruptedRefunds(ctx, now.Add(-interruptedRefundAlertAfter), interruptedRefundAlertBatch)
	if err != nil {
		return 0, err
	}
	for i := range payments {
		if ctx.Err() != nil {
			return i, ctx.Err()
		}
		bill, _, err := database.GetBillByIDLean(payments[i].BillID)
		if err != nil {
			return i, err
		}
		alertInterruptedRefund(ctx, bill, &payments[i], "")
	}
	return len(payments), nil
}
