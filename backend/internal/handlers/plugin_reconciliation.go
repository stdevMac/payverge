package handlers

import (
	"context"
	"errors"
	"log"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/metrics"
	"github.com/stdevmac/payverge/backend/internal/plugins"
)

// pluginReconciliationMinAge is how long a pending plugin tracker must sit before
// the reconciliation sweep will poll the provider for it. It gives the normal
// webhook path time to settle first, so the sweep only picks up genuinely
// stranded (lost/dropped-webhook) captures.
const pluginReconciliationMinAge = 30 * time.Minute

// pluginReconciliationExpiredORDLookback is how long after a MercadoPago ORD
// tracker is marked expired we still poll the provider. Without this, the
// sweeper flips status=expired and the pending-only reconciler permanently
// drops captured-but-untracked money.
const pluginReconciliationExpiredORDLookback = 48 * time.Hour

// pluginReconciliationAbandonAfter closes a checkout that was never paid. It is
// longer than any provider keeps one payable (Stripe 24h, PayPal hours,
// MercadoPago offline vouchers days). A late capture still settles: webhooks do
// not require the tracker to be pending.
const pluginReconciliationAbandonAfter = 30 * 24 * time.Hour

// pluginTerminalCompletedStatuses are the provider status strings we treat as a
// confirmed, money-captured terminal state that should settle the bill.
// "approved" is deliberately absent: an approved PayPal order holds no money.
var pluginTerminalCompletedStatuses = map[string]struct{}{
	"completed": {},
	"confirmed": {},
	"succeeded": {},
	"success":   {},
	"paid":      {},
}

// pluginTerminalFailedStatuses are the provider status strings we treat as a
// terminal failure/expiry, so the pending tracker can be marked failed.
var pluginTerminalFailedStatuses = map[string]struct{}{
	"failed":    {},
	"cancelled": {},
	"canceled":  {},
	"expired":   {},
	"declined":  {},
	"voided":    {},
	"refunded":  {},
	"reversed":  {},
}

// ReconcilePendingPluginPayments is a conservative background sweep that finds
// long-pending plugin payment trackers (F9) and reconciles them against the
// provider's authoritative status, so a dropped/misconfigured webhook self-heals
// instead of stranding a captured payment off-ledger forever.
//
// It is bounded (limit rows per run), age-gated (only trackers older than
// pluginReconciliationMinAge), and errors on any single tracker are logged and
// skipped so one bad row cannot stall the batch. Every tracker left open is moved
// to the back of the queue (updated_at), so a backlog of abandoned checkouts
// delays a stranded payment by some sweeps instead of hiding it forever.
//
// Built-in providers resolve through plugins.PaymentReconciler: the capture is
// settled under the id and amounts its webhook would carry, so a webhook that
// lands before, during or after the sweep cannot double-credit.
//
// Q3: also inspects MercadoPago ORD trackers that the TTL sweeper marked
// expired within the last 48h, so a capture that landed after ExpiresAt is not
// permanently stranded.
//
// This method is intended to be armed on a cron (see cmd/app/main.go). It is a
// no-op when there are no eligible trackers.
func (ph *PluginHandlers) ReconcilePendingPluginPayments(ctx context.Context, limit int) {
	if limit <= 0 {
		limit = 50
	}
	// Clear stale gauges first so a successfully drained queue resolves the
	// backlog alert on the next sweep instead of preserving yesterday's age.
	for _, providerContract := range plugins.ProductionPaymentProviderContracts() {
		metrics.PaymentReconciliationOldestPendingSeconds.WithLabelValues(providerContract.Name).Set(0)
	}
	// Use wall-clock Now() (not UTC()) so SQLite datetime comparisons stay
	// consistent with GORM's default local-time storage for created_at/expires_at.
	trackers, err := loadPluginTrackersToReconcile(time.Now(), limit)
	if err != nil {
		log.Printf("Plugin reconciliation: failed to load pending trackers: %v", err)
		return
	}

	checked, settled, expired, errored := 0, 0, 0, 0
	oldestSeconds := make(map[string]float64)
	var stillOpen []uint
	defer func() {
		if err := requeuePluginTrackers(stillOpen); err != nil {
			log.Printf("Plugin reconciliation: failed to requeue %d trackers: %v", len(stillOpen), err)
		}
	}()
	for i := range trackers {
		select {
		case <-ctx.Done():
			log.Printf("Plugin reconciliation: context cancelled after %d checked", checked)
			return
		default:
		}

		tracker := trackers[i]
		pluginName := strings.TrimSpace(string(tracker.PaymentMethod))
		registered, exists := plugins.GetPluginByName(pluginName)
		if !exists {
			continue
		}
		paymentPlugin, ok := registered.(plugins.PaymentPlugin)
		if !ok {
			continue
		}
		checked++
		if age := time.Since(tracker.CreatedAt).Seconds(); age > oldestSeconds[pluginName] {
			oldestSeconds[pluginName] = age
			metrics.PaymentReconciliationOldestPendingSeconds.WithLabelValues(pluginName).Set(age)
		}

		outcome := ph.reconcilePluginTracker(paymentPlugin, pluginName, tracker)
		metrics.PaymentReconciliationOutcomes.WithLabelValues(pluginName, outcome).Inc()
		switch outcome {
		case reconcileOutcomeSettled:
			settled++
			continue
		case reconcileOutcomeExpired:
			expired++
			continue
		case reconcileOutcomePending:
		default:
			errored++
		}
		stillOpen = append(stillOpen, tracker.ID)
	}

	if checked > 0 {
		log.Printf("Plugin reconciliation: checked=%d settled=%d expired=%d errored=%d", checked, settled, expired, errored)
	}
}

// Outcomes of one tracker check, also the metric labels.
const (
	reconcileOutcomeSettled         = "settled"
	reconcileOutcomeExpired         = "expired"
	reconcileOutcomePending         = "pending"
	reconcileOutcomeBindingError    = "binding_error"
	reconcileOutcomeProviderError   = "provider_error"
	reconcileOutcomeSettlementError = "settlement_error"
	reconcileOutcomeExpirationError = "expiration_error"
)

// pluginTrackerReconcileColumns are the only tracker columns the sweep reads.
var pluginTrackerReconcileColumns = []string{
	"id", "bill_id", "participant_addr", "participant_name", "amount",
	"bill_amount_cents", "tip_amount_cents", "payment_method", "status",
	"created_at", "expires_at",
}

// loadPluginTrackersToReconcile returns the least recently checked trackers that
// a provider can answer for. Cash, card and other manual tenders and trackers
// past their provider lifetime never use up the batch, and a fifth of it is kept
// for recently expired MercadoPago orders.
func loadPluginTrackersToReconcile(now time.Time, limit int) ([]database.AlternativePayment, error) {
	var methods []string
	for name, plugin := range plugins.GlobalRegistry.GetAllPlugins() {
		if _, ok := plugin.(plugins.PaymentPlugin); ok {
			methods = append(methods, name)
		}
	}
	if len(methods) == 0 {
		return nil, nil
	}
	sort.Strings(methods)
	expiredSince := now.Add(-pluginReconciliationExpiredORDLookback)

	var trackers []database.AlternativePayment
	if err := database.GetDB().
		Select(pluginTrackerReconcileColumns).
		Where("status = ? AND payment_method IN ? AND participant_addr <> '' AND created_at < ?",
			database.AltPaymentStatusPending, methods, now.Add(-pluginReconciliationMinAge)).
		Where("expires_at IS NULL OR expires_at > ?", expiredSince).
		Order("updated_at ASC, id ASC").
		Limit(max(1, limit-limit/5)).
		Find(&trackers).Error; err != nil {
		return nil, err
	}

	// Q3 self-heal: recently-expired ORD trackers (status flipped by the TTL
	// sweeper) are otherwise permanently dropped from the pending-only filter.
	remaining := limit - len(trackers)
	if remaining <= 0 {
		return trackers, nil
	}
	var expiredORD []database.AlternativePayment
	if err := database.GetDB().
		Select(pluginTrackerReconcileColumns).
		Where(
			"status = ? AND payment_method = ? AND expires_at IS NOT NULL AND expires_at > ? AND expires_at <= ? AND UPPER(participant_addr) LIKE ?",
			database.AltPaymentStatusExpired,
			"mercadopago",
			expiredSince,
			now,
			"ORD%",
		).
		Order("updated_at ASC, id ASC").
		Limit(remaining).
		Find(&expiredORD).Error; err != nil {
		log.Printf("Plugin reconciliation: failed to load recently-expired ORD trackers: %v", err)
		return trackers, nil
	}
	for _, t := range expiredORD {
		log.Printf("Plugin reconciliation: including recently-expired ORD tracker %d payment %s (expired_at=%s) for self-heal",
			t.ID, t.ParticipantAddr, t.ExpiresAt.UTC().Format(time.RFC3339))
	}
	return append(trackers, expiredORD...), nil
}

// requeuePluginTrackers moves checked trackers behind the ones not checked yet.
// updated_at has no other meaning on a row that is still open.
func requeuePluginTrackers(trackerIDs []uint) error {
	if len(trackerIDs) == 0 {
		return nil
	}
	return database.GetDB().Model(&database.AlternativePayment{}).
		Where("id IN ? AND status IN ?", trackerIDs, []database.AlternativePaymentStatus{
			database.AltPaymentStatusPending, database.AltPaymentStatusExpired,
		}).
		UpdateColumn("updated_at", time.Now()).Error
}

// reconcilePluginTracker checks one tracker with its provider and applies the
// answer. It returns the outcome label.
func (ph *PluginHandlers) reconcilePluginTracker(paymentPlugin plugins.PaymentPlugin, pluginName string, tracker database.AlternativePayment) string {
	providerPaymentID := strings.TrimSpace(tracker.ParticipantAddr)
	businessID, err := database.GetBillBusinessIDByBillID(tracker.BillID)
	if err != nil || businessID == 0 {
		log.Printf("Plugin reconciliation: cannot resolve business for bill %d tracker %d: %v", tracker.BillID, tracker.ID, err)
		return reconcileOutcomeBindingError
	}

	reconciler, ok := paymentPlugin.(plugins.PaymentReconciler)
	if !ok {
		status, err := paymentPlugin.GetPaymentStatus(businessID, providerPaymentID)
		if err != nil {
			// Provider poll failed (network, unsupported, transient) — back off and
			// leave the tracker pending for a later sweep.
			log.Printf("Plugin reconciliation: GetPaymentStatus failed for %s payment %s (bill %d): %v", pluginName, providerPaymentID, tracker.BillID, err)
			return reconcileOutcomeProviderError
		}
		if isPluginTerminalCompletedStatus(strings.ToLower(strings.TrimSpace(status))) {
			billAmountCents, tipAmountCents := reconciliationTrackerBreakdown(tracker)
			currency := reconciliationTrackerCurrency(businessID)
			if _, _, settleErr := ph.updateBillPaymentStatus(tracker.BillID, providerPaymentID, billAmountCents, tipAmountCents, currency, pluginName, nil); settleErr != nil {
				log.Printf("Plugin reconciliation: settle failed for %s payment %s (bill %d): %v", pluginName, providerPaymentID, tracker.BillID, settleErr)
				return reconcileOutcomeSettlementError
			}
			log.Printf("Plugin reconciliation: settled stranded %s payment %s on bill %d", pluginName, providerPaymentID, tracker.BillID)
			return reconcileOutcomeSettled
		}
		return ph.closeUnpaidPluginTracker(pluginName, tracker, status)
	}

	// The provider only knows the checkout id. A tracker already renamed to its
	// capture by an attempt that then failed keeps the checkout id in its name.
	trackerID := providerPaymentID
	if original := providerTrackerIDFromPluginTrackerName(tracker.ParticipantName); original != "" {
		trackerID = original
	}
	response, err := reconciler.ReconcilePayment(businessID, tracker.BillID, trackerID)
	if err != nil || response == nil {
		log.Printf("Plugin reconciliation: %s lookup failed for payment %s (bill %d): %v", pluginName, trackerID, tracker.BillID, err)
		return reconcileOutcomeProviderError
	}
	if response.BillID != 0 && response.BillID != tracker.BillID {
		log.Printf("Plugin reconciliation: %s payment %s names bill %d, tracker %d is for bill %d", pluginName, trackerID, response.BillID, tracker.ID, tracker.BillID)
		return reconcileOutcomeBindingError
	}

	status := strings.ToLower(strings.TrimSpace(response.Status))
	if status == plugins.PaymentStatusApproved {
		capturable, err := pluginTrackerStillPayable(tracker)
		if err != nil {
			log.Printf("Plugin reconciliation: cannot check bill %d before capturing %s payment %s: %v", tracker.BillID, pluginName, trackerID, err)
			return reconcileOutcomeBindingError
		}
		if !capturable {
			// Never take money the bill cannot accept: the approval just lapses.
			return ph.closeUnpaidPluginTracker(pluginName, tracker, "cancelled")
		}
		capturer, ok := paymentPlugin.(plugins.PaymentReturnCapturer)
		if !ok {
			return reconcileOutcomePending
		}
		response, err = capturer.CapturePaymentReturn(businessID, tracker.BillID, trackerID)
		if err != nil || response == nil {
			log.Printf("Plugin reconciliation: capture failed for %s payment %s (bill %d): %v", pluginName, trackerID, tracker.BillID, err)
			return reconcileOutcomeProviderError
		}
		status = strings.ToLower(strings.TrimSpace(response.Status))
	}
	if status != "completed" {
		if !response.Success && !isPluginTerminalFailedStatus(status) {
			log.Printf("Plugin reconciliation: %s payment %s (bill %d) not usable: %s", pluginName, trackerID, tracker.BillID, response.Message)
			return reconcileOutcomeProviderError
		}
		return ph.closeUnpaidPluginTracker(pluginName, tracker, status)
	}
	if !response.Success || strings.TrimSpace(response.PaymentID) == "" {
		log.Printf("Plugin reconciliation: %s payment %s (bill %d) has no usable capture: %s", pluginName, trackerID, tracker.BillID, response.Message)
		return reconcileOutcomeProviderError
	}
	return ph.settleReconciledCapture(paymentPlugin, pluginName, tracker, response)
}

// closeUnpaidPluginTracker handles a provider answer that holds no money for us:
// a terminal status fails the tracker, and one still open long after the provider
// stopped accepting payment for it is expired.
func (ph *PluginHandlers) closeUnpaidPluginTracker(pluginName string, tracker database.AlternativePayment, status string) string {
	status = strings.ToLower(strings.TrimSpace(status))
	if isPluginTerminalFailedStatus(status) {
		if err := failUnpaidPluginTracker(pluginName, tracker); err != nil {
			log.Printf("Plugin reconciliation: failed to expire tracker %d (%s payment %s): %v", tracker.ID, pluginName, tracker.ParticipantAddr, err)
			return reconcileOutcomeExpirationError
		}
		log.Printf("Plugin reconciliation: expired terminal-failed %s payment %s on bill %d (status=%s)", pluginName, tracker.ParticipantAddr, tracker.BillID, status)
		return reconcileOutcomeExpired
	}
	if tracker.Status == database.AltPaymentStatusPending && time.Since(tracker.CreatedAt) > pluginReconciliationAbandonAfter {
		if _, err := database.ResolvePendingPluginPayment(tracker.BillID, pluginName, tracker.ParticipantAddr, database.AltPaymentStatusExpired, time.Now()); err != nil {
			log.Printf("Plugin reconciliation: failed to expire abandoned tracker %d (%s payment %s): %v", tracker.ID, pluginName, tracker.ParticipantAddr, err)
			return reconcileOutcomeExpirationError
		}
		log.Printf("Plugin reconciliation: expired abandoned %s payment %s on bill %d (status=%s)", pluginName, tracker.ParticipantAddr, tracker.BillID, status)
		return reconcileOutcomeExpired
	}
	return reconcileOutcomePending
}

// failUnpaidPluginTracker marks an open tracker failed and releases its split
// share. A tracker the webhook confirmed in the meantime is left alone.
func failUnpaidPluginTracker(pluginName string, tracker database.AlternativePayment) error {
	if tracker.Status == database.AltPaymentStatusPending {
		_, err := database.ResolvePendingPluginPayment(tracker.BillID, pluginName, tracker.ParticipantAddr, database.AltPaymentStatusFailed, time.Now())
		return err
	}
	return database.GetDB().Model(&database.AlternativePayment{}).
		Where("id = ? AND status = ?", tracker.ID, database.AltPaymentStatusExpired).
		Updates(map[string]interface{}{"status": database.AltPaymentStatusFailed, "updated_at": time.Now()}).Error
}

// pluginTrackerStillPayable reports whether the bill can take the tracker's full
// amount right now. Callers use it before capturing, never after.
func pluginTrackerStillPayable(tracker database.AlternativePayment) (bool, error) {
	bill, _, err := database.GetBillByIDLean(tracker.BillID)
	if err != nil {
		return false, err
	}
	if bill.Status != database.BillStatusOpen && bill.Status != database.BillStatusPartial {
		return false, nil
	}
	billAmountCents, _ := reconciliationTrackerBreakdown(tracker)
	if bill.TotalAmount-bill.PaidAmount < billAmountCents {
		return false, nil
	}
	shareID, ok := splitShareIDFromPluginTrackerName(tracker.ParticipantName)
	if !ok {
		return true, nil
	}
	var share database.BillSplitShare
	err = database.GetDB().Select("id", "status").
		Where("id = ? AND bill_id = ?", shareID, tracker.BillID).First(&share).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return share.Status != database.BillSplitShareStatusSettled, nil
}

// settleReconciledCapture books a capture the webhook never delivered, exactly as
// the webhook would have.
func (ph *PluginHandlers) settleReconciledCapture(paymentPlugin plugins.PaymentPlugin, pluginName string, tracker database.AlternativePayment, response *plugins.WebhookResponse) string {
	returned, err := pluginCaptureWasAutoRefunded(pluginName, response.PaymentID)
	if err != nil {
		log.Printf("Plugin reconciliation: cannot check earlier refund of %s payment %s: %v", pluginName, response.PaymentID, err)
		return reconcileOutcomeSettlementError
	}
	if returned {
		return ph.closeUnpaidPluginTracker(pluginName, tracker, "refunded")
	}
	bill, _, err := database.GetBillByIDLean(tracker.BillID)
	if err != nil {
		log.Printf("Plugin reconciliation: cannot load bill %d for %s payment %s: %v", tracker.BillID, pluginName, response.PaymentID, err)
		return reconcileOutcomeSettlementError
	}
	if err := rekeyTrackedPluginPayment(tracker.BillID, tracker.ParticipantAddr, response.PaymentID); err != nil {
		log.Printf("Plugin reconciliation: failed to re-key tracker %d to %s payment %s: %v", tracker.ID, pluginName, response.PaymentID, err)
		return reconcileOutcomeSettlementError
	}
	tracker.ParticipantAddr = response.PaymentID

	localBill, localTip := reconciliationTrackerBreakdown(tracker)
	switch ph.settleReturnCapture(paymentPlugin, pluginName, bill, response, localBill, localTip, true, nil, "plugin_reconciliation") {
	case returnCaptureSettled:
	case returnCaptureRefunded:
		return ph.closeUnpaidPluginTracker(pluginName, tracker, "refunded")
	default:
		return reconcileOutcomeSettlementError
	}

	if response.RefundedCumulativeCents != nil && *response.RefundedCumulativeCents > 0 {
		txHash := "plugin_" + response.PaymentID
		applied, err := database.ApplyPluginRefundCumulative(txHash, *response.RefundedCumulativeCents)
		if err != nil {
			log.Printf("Plugin reconciliation: failed to apply provider refund for %s payment %s: %v", pluginName, response.PaymentID, err)
			return reconcileOutcomeSettlementError
		}
		if applied > 0 {
			ph.alertPluginProviderAdjustment(bill.ID, txHash, response, map[string]any{
				"refunded_cents":            applied,
				"provider_cumulative_cents": *response.RefundedCumulativeCents,
				"original_payment_id":       response.PaymentID,
				"reconciliation_note":       "provider refund applied to ledger; review fiscal credit note if required",
			})
		}
	}
	log.Printf("Plugin reconciliation: settled stranded %s payment %s on bill %d", pluginName, response.PaymentID, tracker.BillID)
	return reconcileOutcomeSettled
}

func isPluginTerminalCompletedStatus(status string) bool {
	_, ok := pluginTerminalCompletedStatuses[status]
	return ok
}

func isPluginTerminalFailedStatus(status string) bool {
	_, ok := pluginTerminalFailedStatuses[status]
	return ok
}

// reconciliationTrackerBreakdown returns the bill/tip breakdown recorded on the
// tracker, falling back to Amount-as-bill when the breakdown columns were never
// populated (legacy rows).
func reconciliationTrackerBreakdown(tracker database.AlternativePayment) (billCents, tipCents int64) {
	if tracker.BillAmountCents > 0 || tracker.TipAmountCents > 0 {
		return tracker.BillAmountCents, tracker.TipAmountCents
	}
	return tracker.Amount, 0
}

func reconciliationTrackerCurrency(businessID uint) string {
	var business database.Business
	if err := database.GetDB().Select("id", "default_currency").First(&business, businessID).Error; err != nil {
		return "USD"
	}
	return authoritativeGuestPluginCurrency(&business)
}
