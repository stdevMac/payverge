package database

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const AlternativePaymentRequestTTL = 5 * time.Minute

// AlternativePaymentRequestMaxAge is the outer confirmability window for a
// pending request, derived from created_at so rows with a NULL expires_at
// (legacy guest/operator requests) cannot stay confirmable for days.
const AlternativePaymentRequestMaxAge = 24 * time.Hour

// AlternativePaymentRequestExpiresAt is the earlier of stored expires_at and
// created_at + 24h. Missing expires_at does not mean "never expires".
func AlternativePaymentRequestExpiresAt(payment AlternativePayment) time.Time {
	created := payment.CreatedAt.UTC()
	if created.IsZero() {
		created = payment.UpdatedAt.UTC()
	}
	derived := created.Add(AlternativePaymentRequestMaxAge)
	if payment.ExpiresAt == nil {
		return derived
	}
	stored := payment.ExpiresAt.UTC()
	if stored.Before(derived) {
		return stored
	}
	return derived
}

func AlternativePaymentRequestExpired(payment AlternativePayment, now time.Time) bool {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	return !AlternativePaymentRequestExpiresAt(payment).After(now)
}

var ErrAlternativePaymentRequestConflict = errors.New("alternative payment idempotency key payload conflict")

const maxAlternativePaymentResolutionReasonLength = 500

type PendingAlternativePaymentCreatedHook func(tx *gorm.DB, payment *AlternativePayment, bill *Bill) error

func expirePendingAlternativePaymentRequestsTx(tx *gorm.DB, billID uint, now time.Time) error {
	// Focused SQLite lifecycle tests intentionally own only bills/orders. The
	// production PostgreSQL schema always has this table; fail closed there.
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&AlternativePayment{}) {
		return nil
	}
	return tx.Model(&AlternativePayment{}).
		Where("bill_id = ? AND status = ?", billID, AltPaymentStatusPending).
		Updates(map[string]any{"status": AltPaymentStatusExpired, "updated_at": now}).Error
}

// expireShareCounterRequestsTx ends the requests to pay a share at the counter
// once the share is paid: confirming one could only fail. Without a shareID it
// ends those of every share of the bill but keep. An online checkout is left alone,
// because the provider may still take the money.
func expireShareCounterRequestsTx(tx *gorm.DB, billID, shareID uint, now time.Time, keep ...uint) error {
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&AlternativePayment{}) {
		return nil
	}
	requests := tx.Model(&AlternativePayment{}).
		Where("bill_id = ? AND status = ? AND payment_method IN ?", billID, AltPaymentStatusPending, billManagedAlternativePaymentMethods)
	if shareID != 0 {
		requests = requests.Where("participant_addr = ?", BillSplitAlternativePaymentParticipantAddr(shareID))
	} else {
		requests = requests.Where("participant_addr LIKE ?", billSplitAlternativePaymentParticipantAddrPrefix+"%")
		for _, id := range keep {
			requests = requests.Where("participant_addr <> ?", BillSplitAlternativePaymentParticipantAddr(id))
		}
	}
	if err := requests.Updates(map[string]any{"status": AltPaymentStatusExpired, "updated_at": now}).Error; err != nil {
		return fmt.Errorf("failed to expire payment requests of split shares: %w", err)
	}
	return nil
}

// WaitingShareRequestID returns the request to pay this share at the counter
// that staff can see, or 0.
func WaitingShareRequestID(billID, shareID uint) (uint, error) {
	var ids []uint
	err := db.Model(&AlternativePayment{}).
		Where("bill_id = ? AND status = ? AND participant_addr = ? AND payment_method IN ?",
			billID, AltPaymentStatusPending, BillSplitAlternativePaymentParticipantAddr(shareID), billManagedAlternativePaymentMethods).
		Order("id DESC").Limit(1).Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	return ids[0], nil
}

// renewShareCounterRequestTx answers a repeated "pay at the counter" for a held
// share with the request staff already have, brought up to date. It returns nil
// when there is none. The caller holds the bill row lock.
func renewShareCounterRequestTx(tx *gorm.DB, payment *AlternativePayment, now time.Time) (*AlternativePayment, error) {
	var waiting AlternativePayment
	err := tx.Where("bill_id = ? AND status = ? AND participant_addr = ? AND payment_method IN ?",
		payment.BillID, AltPaymentStatusPending, payment.ParticipantAddr, billManagedAlternativePaymentMethods).
		Order("id DESC").First(&waiting).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	waiting.TipAmountCents = payment.TipAmountCents
	waiting.PaymentMethod = payment.PaymentMethod
	waiting.ExpiresAt = payment.ExpiresAt
	waiting.UpdatedAt = now
	if err := tx.Model(&AlternativePayment{}).Where("id = ?", waiting.ID).Updates(map[string]any{
		"tip_amount_cents": waiting.TipAmountCents,
		"payment_method":   waiting.PaymentMethod,
		"expires_at":       waiting.ExpiresAt,
		"updated_at":       now,
	}).Error; err != nil {
		return nil, err
	}
	return &waiting, nil
}

// releaseBillReservationsTx expires the waiting payment requests of a bill that
// takes no more payments and releases its held split shares.
func releaseBillReservationsTx(tx *gorm.DB, billID uint, now time.Time) error {
	if err := expirePendingAlternativePaymentRequestsTx(tx, billID, now); err != nil {
		return fmt.Errorf("failed to expire pending alternative payments: %w", err)
	}
	if tx.Name() == "postgres" || tx.Migrator().HasTable(&BillSplitShare{}) {
		if err := releaseActiveBillSplitSharesTx(tx, now, billID); err != nil {
			return fmt.Errorf("failed to release bill split holds: %w", err)
		}
	}
	return nil
}

// CryptoQuoteExceedsRemaining is the quote-issuance check for #529.
// excludeHeldCents is the caller's already-held split share, which
// CreatePendingRequest does not reserve a second time. payer is the caller's
// guest session fingerprint, whose own open provider checkouts do not count.
func CryptoQuoteExceedsRemaining(bill Bill, amountCents, excludeHeldCents int64, payer *string, now time.Time) (bool, error) {
	if excludeHeldCents < 0 {
		excludeHeldCents = 0
	}
	available, err := payableRemainingAfterReservations(bill, excludeHeldCents, payer, now)
	if err != nil {
		return false, err
	}
	return amountCents > available, nil
}

func openBillRemainingCents(bill Bill) int64 {
	remaining := bill.TotalAmount - bill.PaidAmount
	if remaining < 0 {
		return 0
	}
	return remaining
}

func payableRemainingAfterReservations(bill Bill, excludeHeldCents int64, payer *string, now time.Time) (int64, error) {
	remaining := openBillRemainingCents(bill)
	if bill.ID == 0 {
		return remaining + excludeHeldCents, nil
	}
	db := GetDB()
	if db == nil {
		return 0, errors.New("database is unavailable")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if db.Dialector.Name() != "postgres" && !db.Migrator().HasTable(&AlternativePayment{}) {
		return remaining + excludeHeldCents, nil
	}
	pending, held, err := billReservationCentsTx(db, bill.ID, payer, now)
	if err != nil {
		return 0, err
	}
	return remaining - pending - held + excludeHeldCents, nil
}

func billReservationCentsTx(tx *gorm.DB, billID uint, payer *string, now time.Time) (pending, held int64, err error) {
	if tx == nil {
		return 0, 0, errors.New("database is unavailable")
	}
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&AlternativePayment{}) {
		return 0, 0, nil
	}
	pending, err = activeOrdinaryPendingAlternativePaymentCentsTx(tx, billID, payer, now)
	if err != nil {
		return 0, 0, err
	}
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&BillSplitShare{}) {
		return pending, 0, nil
	}
	held, err = activeHeldSplitCentsTx(tx, billID, now)
	if err != nil {
		return 0, 0, err
	}
	return pending, held, nil
}

// FullBalancePaymentInProgressTx reports whether guests are paying everything
// still owed on a bill right now: held split shares plus payment requests cover
// the remainder. The caller holds the bill row lock, which every hold and
// request also takes, so the answer stays true until the caller commits.
//
// A provider checkout stays pending for hours when the guest walks away from
// it, and starting a payment for a share extends its hold to 30 minutes. So
// only requests made, and shares held or extended, in the last
// AlternativePaymentRequestTTL count. A request for a held share is not counted
// on top of the share.
func FullBalancePaymentInProgressTx(tx *gorm.DB, bill Bill, now time.Time) (bool, error) {
	remaining := openBillRemainingCents(bill)
	if bill.ID == 0 || remaining == 0 {
		return false, nil
	}
	claimed, err := RecentPaymentClaimsTx(tx, bill.ID, nil, now)
	return claimed >= remaining, err
}

// RecentPaymentClaimsTx sums what guests are paying on a bill right now, as
// FullBalancePaymentInProgressTx counts it. payer, when known, is a guest whose
// own provider checkouts do not count (guestsession.Fingerprint); requests to
// pay at the counter and held shares always do.
func RecentPaymentClaimsTx(tx *gorm.DB, billID uint, payer *string, now time.Time) (int64, error) {
	if tx.Name() != "postgres" &&
		(!tx.Migrator().HasTable(&AlternativePayment{}) || !tx.Migrator().HasTable(&BillSplitShare{})) {
		return 0, nil
	}
	now = now.UTC()
	since := now.Add(-AlternativePaymentRequestTTL)
	pendingSQL, pendingArgs := pendingPaymentCentsSQL(billID, payer, AlternativePaymentRequestTTL, now)
	var claimed int64
	err := tx.Raw(`SELECT
		COALESCE((SELECT SUM(amount_cents) FROM bill_split_shares
			WHERE bill_id = ? AND status = ? AND updated_at > ? AND (hold_expires_at IS NULL OR hold_expires_at > ?)), 0)
		+ (`+pendingSQL+`)`,
		append([]any{billID, BillSplitShareStatusHeld, since, now}, pendingArgs...)...,
	).Scan(&claimed).Error
	return claimed, err
}

// pendingPaymentCentsSQL sums how much of a bill's balance pending payments
// claim, tips excluded, next to its held split shares.
//
//   - A payment for a held share is left out: the share already claims it.
//   - A request to pay at the counter counts until it expires, at most
//     requestWindow after it was made.
//   - A provider checkout (PayPal, Stripe, ...) counts for
//     AlternativePaymentRequestTTL. It stays pending for hours or days when the
//     guest walks away, because the provider may still take the money. One paid
//     after that settles if it fits and is refunded with an alert if not.
//   - payer (guestsession.Fingerprint, nil for nobody in particular) is the guest
//     about to pay: switching to another method replaces their own checkout.
func pendingPaymentCentsSQL(billID uint, payer *string, requestWindow time.Duration, now time.Time) (string, []any) {
	query := `SELECT COALESCE(SUM(CASE WHEN bill_amount_cents > 0 THEN bill_amount_cents ELSE amount END), 0)
		FROM alternative_payments
		WHERE bill_id = ? AND status = ? AND (expires_at IS NULL OR expires_at > ?) AND participant_addr NOT LIKE ?
			AND CASE WHEN payment_method IN ? THEN created_at > ?
				ELSE created_at > ? AND COALESCE(participant_name, '') NOT LIKE ?`
	args := []any{
		billID, AltPaymentStatusPending, now, billSplitAlternativePaymentParticipantAddrPrefix + "%",
		billManagedAlternativePaymentMethods, now.Add(-requestWindow),
		now.Add(-AlternativePaymentRequestTTL), "%split_share_id=%",
	}
	if payer != nil && *payer != "" {
		query += ` AND COALESCE(payer_guest_session, '') <> ?`
		args = append(args, *payer)
	}
	return query + ` END`, args
}

// activeOrdinaryPendingAlternativePaymentCentsTx is what pending payments keep
// from payer, on top of the held split shares.
func activeOrdinaryPendingAlternativePaymentCentsTx(tx *gorm.DB, billID uint, payer *string, now time.Time) (int64, error) {
	query, args := pendingPaymentCentsSQL(billID, payer, AlternativePaymentRequestMaxAge, now)
	var pending int64
	err := tx.Raw(query, args...).Scan(&pending).Error
	return pending, err
}

// refusedPendingRequestReasonTx says why payment does not fit next to the
// pending payments of a bill, given what is open besides held split shares.
func refusedPendingRequestReasonTx(tx *gorm.DB, payment *AlternativePayment, open, pending int64, now time.Time) error {
	if pending == 0 {
		return ErrPaymentExceedsRemaining
	}
	query, args := pendingPaymentCentsSQL(payment.BillID, payment.PayerGuestSession, AlternativePaymentRequestMaxAge, now)
	var atCounter int64
	if err := tx.Raw(query+` AND payment_method IN ?`, append(args, billManagedAlternativePaymentMethods)...).
		Scan(&atCounter).Error; err != nil {
		return err
	}
	free := open - atCounter // once the online checkouts are over
	switch {
	case atCounter > 0 && free <= 0:
		// Staff already have requests for the whole open balance: this is a
		// repeat "pay at the counter", not a stale amount.
		return ErrPaymentRequestAlreadyPending
	case pending > atCounter && free > 0 && (open <= pending || payment.Amount <= free):
		return ErrOnlineCheckoutInProgress
	default:
		return ErrPaymentExceedsRemaining
	}
}

// CreatePendingRequest serializes guest payment-request reservations on the
// bill row. An exact idempotent retry returns the original durable row; a key
// reused for a different canonical payload conflicts.
func (s *AlternativePaymentService) CreatePendingRequest(payment *AlternativePayment, now time.Time, splitGuestSessionID string, splitHoldTTL time.Duration, afterCreate PendingAlternativePaymentCreatedHook) (*AlternativePayment, bool, error) {
	if s == nil || s.repo == nil || s.repo.db == nil || payment == nil {
		return nil, false, errors.New("alternative payment service is unavailable")
	}
	if payment.BillID == 0 || payment.Amount <= 0 || payment.IdempotencyKeyHash == "" || payment.PayloadHash == "" {
		return nil, false, ErrInvalidPaymentAmount
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	var created AlternativePayment
	var replayed bool
	err := s.repo.db.Transaction(func(tx *gorm.DB) error {
		var bill Bill
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&bill, payment.BillID).Error; err != nil {
			return err
		}
		if bill.Status == BillStatusPaid || bill.Status == BillStatusClosed || bill.Status == BillStatusVoided {
			return ErrBillNotPayable
		}

		var existing AlternativePayment
		err := tx.Where("bill_id = ? AND idempotency_key_hash = ?", payment.BillID, payment.IdempotencyKeyHash).
			First(&existing).Error
		switch {
		case err == nil:
			if existing.PayloadHash != payment.PayloadHash {
				return ErrAlternativePaymentRequestConflict
			}
			created = existing
			replayed = true
			return nil
		case !errors.Is(err, gorm.ErrRecordNotFound):
			return err
		}

		// A provider checkout keeps its own lifetime: once expired here, the
		// reconciliation sweep would no longer ask whether it was paid.
		if err := tx.Model(&AlternativePayment{}).
			Where(
				"bill_id = ? AND status = ? AND ((expires_at IS NOT NULL AND expires_at <= ?) OR (created_at <= ? AND payment_method IN ?))",
				payment.BillID, AltPaymentStatusPending, now, now.Add(-AlternativePaymentRequestMaxAge), billManagedAlternativePaymentMethods,
			).
			Updates(map[string]any{"status": AltPaymentStatusExpired, "updated_at": now}).Error; err != nil {
			return err
		}
		if _, err := releaseExpiredBillSplitSharesTx(tx, now, &payment.BillID); err != nil {
			return err
		}

		remaining := openBillRemainingCents(bill)
		if remaining <= 0 {
			return ErrPaymentExceedsRemaining
		}

		ordinaryPending, heldSplit, err := billReservationCentsTx(tx, payment.BillID, payment.PayerGuestSession, now)
		if err != nil {
			return err
		}

		if shareID, isSplit := splitShareIDFromAlternativePayment(*payment); isSplit {
			var share BillSplitShare
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&share, shareID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrSplitShareNotFound
				}
				return err
			}
			if share.BillID != payment.BillID {
				return ErrAlternativePaymentBillMismatch
			}
			if strings.TrimSpace(splitGuestSessionID) == "" || share.GuestSessionID != strings.TrimSpace(splitGuestSessionID) {
				return ErrSplitGuestMismatch
			}
			if share.Status != BillSplitShareStatusHeld || (share.HoldExpiresAt != nil && !share.HoldExpiresAt.After(now)) {
				return ErrSplitHoldExpired
			}
			if share.AmountCents != payment.Amount {
				return ErrSplitAmountUnavailable
			}
			// The share already reserves its amount; the request references that
			// reservation and must not reserve it a second time.
			if ordinaryPending+heldSplit > remaining {
				return ErrPaymentExceedsRemaining
			}
			if splitHoldTTL <= 0 {
				splitHoldTTL = defaultBillSplitHoldTTL
			}
			holdExpiresAt := now.Add(splitHoldTTL)
			updates := map[string]any{
				"tip_cents":  payment.TipAmountCents,
				"updated_at": now,
			}
			// Also for a share from before holds had an end: none is held forever.
			if share.HoldExpiresAt == nil || share.HoldExpiresAt.Before(holdExpiresAt) {
				updates["hold_expires_at"] = holdExpiresAt
			} else {
				holdExpiresAt = *share.HoldExpiresAt
			}
			if err := tx.Model(&BillSplitShare{}).Where("id = ? AND status = ?", share.ID, BillSplitShareStatusHeld).Updates(updates).Error; err != nil {
				return err
			}
			if slices.Contains(billManagedAlternativePaymentMethods, payment.PaymentMethod) {
				// The guest walks to the counter: staff see the request for as
				// long as the share waits for it.
				payment.ExpiresAt = &holdExpiresAt
				waiting, err := renewShareCounterRequestTx(tx, payment, now)
				if err != nil {
					return err
				}
				if waiting != nil {
					created = *waiting
					replayed = true
					return nil
				}
			}
		} else if payment.Amount > remaining-ordinaryPending-heldSplit {
			return refusedPendingRequestReasonTx(tx, payment, remaining-heldSplit, ordinaryPending, now)
		} else if err := requireChargeableAmountsTx(tx, &bill, payment.Amount, payment.TipAmountCents); err != nil {
			return err
		}

		payment.IdempotencyKey = ""
		payment.Status = AltPaymentStatusPending
		payment.CreatedAt = now
		payment.UpdatedAt = now
		if payment.ExpiresAt == nil {
			expiresAt := now.Add(AlternativePaymentRequestTTL)
			payment.ExpiresAt = &expiresAt
		}
		if err := tx.Create(payment).Error; err != nil {
			return err
		}
		if afterCreate != nil {
			if err := afterCreate(tx, payment, &bill); err != nil {
				return err
			}
		}
		created = *payment
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	created.IdempotencyKey = ""
	created.IdempotencyKeyHash = strings.TrimSpace(created.IdempotencyKeyHash)
	return &created, replayed, nil
}

func CancelPendingAlternativePayment(billID, requestID uint, resolvedBy, reason string, now time.Time) (*AlternativePayment, error) {
	return resolvePendingAlternativePayment(billID, requestID, resolvedBy, reason, AltPaymentStatusCancelled, now)
}

func RejectPendingAlternativePayment(billID, requestID uint, resolvedBy, reason string, now time.Time) (*AlternativePayment, error) {
	return resolvePendingAlternativePayment(billID, requestID, resolvedBy, reason, AltPaymentStatusRejected, now)
}

func resolvePendingAlternativePayment(billID, requestID uint, resolvedBy, reason string, targetStatus AlternativePaymentStatus, now time.Time) (*AlternativePayment, error) {
	if billID == 0 || requestID == 0 {
		return nil, ErrAlternativePaymentBillMismatch
	}
	if targetStatus != AltPaymentStatusCancelled && targetStatus != AltPaymentStatusRejected {
		return nil, ErrAlternativePaymentRequestNotPending
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	resolvedBy = strings.TrimSpace(resolvedBy)
	if resolvedBy == "" {
		resolvedBy = "system"
	}
	reason = strings.TrimSpace(reason)
	reasonRunes := []rune(reason)
	if len(reasonRunes) > maxAlternativePaymentResolutionReasonLength {
		reason = string(reasonRunes[:maxAlternativePaymentResolutionReasonLength])
	}

	var payment AlternativePayment
	var terminalErr error
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockBillRowTx(tx, billID); err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&payment, requestID).Error; err != nil {
			return fmt.Errorf("failed to get alternative payment request: %w", err)
		}
		if payment.BillID != billID {
			return ErrAlternativePaymentBillMismatch
		}
		if payment.Status == targetStatus {
			return nil
		}
		if payment.Status == AltPaymentStatusExpired {
			terminalErr = ErrAlternativePaymentRequestExpired
			return nil
		}
		if payment.Status != AltPaymentStatusPending {
			return ErrAlternativePaymentRequestNotPending
		}

		// The guest may have paid the share another way since (or it is gone):
		// there is no hold to give back, and staff must still be able to close
		// the request.
		if err := releaseBillSplitShareForAlternativePaymentTx(tx, payment, now); err != nil &&
			!errors.Is(err, ErrSplitShareAlreadyFinal) && !errors.Is(err, ErrSplitShareNotFound) {
			return err
		}
		if payment.ExpiresAt != nil && !payment.ExpiresAt.After(now) {
			payment.Status = AltPaymentStatusExpired
			payment.UpdatedAt = now
			if err := tx.Model(&AlternativePayment{}).
				Where("id = ? AND status = ?", payment.ID, AltPaymentStatusPending).
				Updates(map[string]any{"status": payment.Status, "updated_at": now}).Error; err != nil {
				return fmt.Errorf("expire alternative payment request: %w", err)
			}
			terminalErr = ErrAlternativePaymentRequestExpired
			return nil
		}

		payment.Status = targetStatus
		payment.ResolvedBy = resolvedBy
		payment.ResolutionReason = reason
		payment.ResolvedAt = &now
		payment.UpdatedAt = now
		result := tx.Model(&AlternativePayment{}).
			Where("id = ? AND status = ?", payment.ID, AltPaymentStatusPending).
			Updates(map[string]any{
				"status":            payment.Status,
				"resolved_by":       payment.ResolvedBy,
				"resolution_reason": payment.ResolutionReason,
				"resolved_at":       payment.ResolvedAt,
				"updated_at":        payment.UpdatedAt,
			})
		if result.Error != nil {
			return fmt.Errorf("resolve alternative payment request: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return ErrAlternativePaymentRequestNotPending
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if terminalErr != nil {
		return nil, terminalErr
	}
	return &payment, nil
}

// GetActiveBillSplitShareForGuest validates a guest-owned held share without
// extending or otherwise mutating it. RequestAlternativePayment uses this for
// request parsing; the authoritative extension and tip write occur only after
// idempotency and capacity checks inside CreatePendingRequest.
func GetActiveBillSplitShareForGuest(shareID, billID uint, guestSessionID string, now time.Time) (*BillSplitShare, error) {
	if shareID == 0 || billID == 0 {
		return nil, ErrSplitShareNotFound
	}
	guestSessionID = strings.TrimSpace(guestSessionID)
	if guestSessionID == "" {
		return nil, ErrSplitGuestMismatch
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var share BillSplitShare
	if err := db.Select("id", "bill_id", "guest_session_id", "display_name", "amount_cents", "tip_cents", "status", "hold_expires_at").First(&share, shareID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSplitShareNotFound
		}
		return nil, err
	}
	if share.BillID != billID {
		return nil, ErrSplitShareNotFound
	}
	if share.GuestSessionID != guestSessionID {
		return nil, ErrSplitGuestMismatch
	}
	if share.Status != BillSplitShareStatusHeld {
		return nil, ErrSplitShareAlreadyFinal
	}
	if share.HoldExpiresAt != nil && !share.HoldExpiresAt.After(now) {
		return nil, ErrSplitHoldExpired
	}
	return &share, nil
}
