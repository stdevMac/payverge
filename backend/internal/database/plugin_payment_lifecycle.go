package database

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GetBusinessIDByPluginPaymentTracker resolves bills.business_id for the newest
// alternative_payments row matching participant_addr + payment_method.
// Used by MercadoPago orders-topic webhooks when business_id is absent from the
// notification URL (application-level webhooks only carry data.id = order id).
func GetBusinessIDByPluginPaymentTracker(participantAddr, paymentMethod string) (uint, error) {
	participantAddr = strings.TrimSpace(participantAddr)
	paymentMethod = strings.TrimSpace(paymentMethod)
	if participantAddr == "" || paymentMethod == "" {
		return 0, gorm.ErrRecordNotFound
	}
	if db == nil {
		return 0, errors.New("database not initialized")
	}

	// P4: expired pending trackers must not resolve business (no settle path).
	// Confirmed trackers still resolve (refunds/lifecycle). Pending only when
	// expires_at is null (legacy) or still in the future.
	now := time.Now().UTC()
	var businessID uint
	err := db.Raw(`
		SELECT b.business_id
		FROM alternative_payments ap
		INNER JOIN bills b ON b.id = ap.bill_id
		WHERE ap.participant_addr = ? AND ap.payment_method = ?
		  AND (
		    ap.status = ?
		    OR (ap.status = ? AND (ap.expires_at IS NULL OR ap.expires_at > ?))
		  )
		ORDER BY ap.id DESC
		LIMIT 1
	`, participantAddr, paymentMethod, AltPaymentStatusConfirmed, AltPaymentStatusPending, now).Scan(&businessID).Error
	if err != nil {
		return 0, err
	}
	if businessID == 0 {
		return 0, gorm.ErrRecordNotFound
	}
	return businessID, nil
}

// GetBusinessIDByPluginPayment returns the business that recorded or started the
// provider payment, or 0 when it is not known (yet).
func GetBusinessIDByPluginPayment(providerPaymentID, paymentMethod string) (uint, error) {
	providerPaymentID = strings.TrimSpace(providerPaymentID)
	if providerPaymentID == "" {
		return 0, nil
	}
	if db == nil {
		return 0, errors.New("database not initialized")
	}
	var businessID uint
	if err := db.Raw(`
		SELECT b.business_id
		FROM payments p
		INNER JOIN bills b ON b.id = p.bill_id
		WHERE p.tx_hash = ?
		LIMIT 1
	`, "plugin_"+providerPaymentID).Scan(&businessID).Error; err != nil {
		return 0, err
	}
	if businessID != 0 {
		return businessID, nil
	}
	businessID, err := GetBusinessIDByPluginPaymentTracker(providerPaymentID, paymentMethod)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	return businessID, err
}

// FindMercadoPagoAccountVenues returns the businesses connected to a MercadoPago
// account, also those that have turned the provider off since.
func FindMercadoPagoAccountVenues(userID string) ([]uint, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, nil
	}
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var rows []struct {
		BusinessID uint
		Config     string
	}
	if err := db.Model(&BusinessPlugin{}).
		Select("business_plugins.business_id AS business_id, COALESCE(business_plugins.config, '{}') AS config").
		Joins("JOIN plugins ON plugins.id = business_plugins.plugin_id").
		Where("plugins.name = ?", "mercadopago").
		Order("business_plugins.business_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	var venues []uint
	for _, row := range rows {
		var cfg map[string]interface{}
		if json.Unmarshal([]byte(row.Config), &cfg) == nil && stripeConfigString(cfg, "mp_user_id") == userID {
			venues = append(venues, row.BusinessID)
		}
	}
	return venues, nil
}

// ListRecordedMercadoPagoOrders returns the ids of the Point and QR orders whose
// payment is recorded on the bill.
func ListRecordedMercadoPagoOrders(billID uint) ([]string, error) {
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var hashes []string
	if err := db.Model(&Payment{}).Where("bill_id = ? AND tx_hash LIKE ?", billID, "plugin_ORD%").
		Order("id DESC").Pluck("tx_hash", &hashes).Error; err != nil {
		return nil, err
	}
	for i := range hashes {
		hashes[i] = strings.TrimPrefix(hashes[i], "plugin_")
	}
	return hashes, nil
}

// ResolvePendingPluginPayment moves one provider-backed tracker out of pending
// and releases any split-share hold linked to it, unless the guest is paying the
// share another way by now. Confirmed and other terminal
// rows are left untouched so a late cancellation cannot regress captured money.
func ResolvePendingPluginPayment(billID uint, provider, providerPaymentID string, target AlternativePaymentStatus, now time.Time) (bool, error) {
	if billID == 0 || strings.TrimSpace(provider) == "" || strings.TrimSpace(providerPaymentID) == "" {
		return false, nil
	}
	if target != AltPaymentStatusCancelled && target != AltPaymentStatusExpired && target != AltPaymentStatusFailed {
		return false, ErrAlternativePaymentRequestNotPending
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	resolved := false
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockBillRowTx(tx, billID); err != nil {
			return err
		}
		var payment AlternativePayment
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("bill_id = ? AND payment_method = ? AND participant_addr = ?", billID, AlternativePaymentMethod(strings.TrimSpace(provider)), strings.TrimSpace(providerPaymentID)).
			First(&payment).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if payment.Status != AltPaymentStatusPending {
			return nil
		}
		switched, err := splitShareSwitchedFromCheckoutTx(tx, payment, now)
		if err != nil {
			return err
		}
		if !switched {
			// A share another payment settled, or that no longer exists, has no
			// hold to release; it must not keep this dead attempt pending.
			if err := releaseBillSplitShareForAlternativePaymentTx(tx, payment, now); err != nil &&
				!errors.Is(err, ErrSplitShareAlreadyFinal) && !errors.Is(err, ErrSplitShareNotFound) {
				return err
			}
		}
		result := tx.Model(&AlternativePayment{}).
			Where("id = ? AND status = ?", payment.ID, AltPaymentStatusPending).
			Updates(map[string]any{
				"status":            target,
				"resolved_by":       "plugin_webhook",
				"resolution_reason": "provider reported terminal status",
				"resolved_at":       &now,
				"updated_at":        now,
			})
		if result.Error != nil {
			return result.Error
		}
		resolved = result.RowsAffected == 1
		return nil
	})
	return resolved, err
}

// splitShareSwitchedFromCheckoutTx reports whether the guest is paying the split
// share of this provider checkout at the counter or in USDC instead. Closing the
// checkout must then leave the hold, which expires by itself: staff could not
// confirm the request, nor the server a transfer already sent, for a released
// share. The share is locked first, so a request made meanwhile is seen.
//
// A USDC quote does not name its share. One counts when it was issued for the
// bill after the checkout was opened and the share was used again since.
func splitShareSwitchedFromCheckoutTx(tx *gorm.DB, checkout AlternativePayment, now time.Time) (bool, error) {
	shareID, ok := splitShareIDFromAlternativePayment(checkout)
	if !ok {
		return false, nil
	}
	var share BillSplitShare
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "updated_at").
		Where("bill_id = ? AND status = ?", checkout.BillID, BillSplitShareStatusHeld).
		Take(&share, shareID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}

	var requests int64
	if err := tx.Model(&AlternativePayment{}).
		Where("bill_id = ? AND status = ? AND participant_addr = ? AND payment_method IN ?",
			checkout.BillID, AltPaymentStatusPending, BillSplitAlternativePaymentParticipantAddr(shareID), billManagedAlternativePaymentMethods).
		Where("created_at > ? AND (expires_at IS NULL OR expires_at > ?)", now.Add(-AlternativePaymentRequestMaxAge), now).
		Count(&requests).Error; err != nil || requests > 0 {
		return requests > 0, err
	}

	if !share.UpdatedAt.After(checkout.CreatedAt) ||
		(tx.Name() != "postgres" && !tx.Migrator().HasTable(&CryptoPaymentQuote{})) {
		return false, nil
	}
	var quotes int64
	err := tx.Model(&CryptoPaymentQuote{}).
		Where("bill_id = ? AND status = ? AND expires_at > ? AND issued_at >= ?",
			checkout.BillID, CryptoPaymentQuoteStatusActive, now, checkout.CreatedAt.UTC().Truncate(time.Second)).
		Count(&quotes).Error
	return quotes > 0, err
}
