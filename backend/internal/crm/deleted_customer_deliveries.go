package crm

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/logger"
)

const (
	deletedDeliveryBatchSize         = 200
	deletedDeliveryMaxBatchesPerPass = 50

	// deletedDeliverySettle leaves a finished delivery alone long enough for
	// its last status email to be queued.
	deletedDeliverySettle = time.Hour
	// deletedDeliveryAbandoned bounds an order nobody ever closes: after this
	// long without a change it is not an active delivery any more.
	deletedDeliveryAbandoned = 30 * 24 * time.Hour
)

var terminalDeliveryStatuses = []database.DeliveryStatus{
	database.DeliveryStatusDelivered,
	database.DeliveryStatusCancelled,
	database.DeliveryStatusFailed,
}

// scrubDeliveryOrders anonymizes and detaches the given delivery orders and
// clears the location fixes and notes in their status history.
func scrubDeliveryOrders(tx *gorm.DB, orderIDs []uint) error {
	if len(orderIDs) == 0 {
		return nil
	}

	if err := tx.Model(&database.DeliveryOrder{}).
		Where("id IN ?", orderIDs).
		Updates(map[string]interface{}{
			// Precise drop-off and last driver fix locate the customer's
			// home as well as the street address does.
			"dropoff_latitude":           nil,
			"dropoff_longitude":          nil,
			"dropoff_timestamp":          nil,
			"current_latitude":           nil,
			"current_longitude":          nil,
			"current_timestamp":          nil,
			"customer_name":              "Deleted customer",
			"customer_phone":             "",
			"customer_email":             nil,
			"delivery_street":            nil,
			"delivery_apartment":         nil,
			"delivery_city":              nil,
			"delivery_state":             nil,
			"delivery_postal_code":       nil,
			"delivery_country":           nil,
			"delivery_formatted_address": nil,
			"delivery_instructions":      nil,
			"customer_id":                nil,
		}).Error; err != nil {
		return err
	}

	if err := tx.Model(&database.DeliveryStatusHistory{}).
		Where("delivery_order_id IN ?", orderIDs).
		Updates(map[string]interface{}{
			"latitude":  nil,
			"longitude": nil,
			"timestamp": nil,
			"notes":     "",
		}).Error; err != nil {
		return err
	}

	return nil
}

// ScrubDeletedCustomerDeliveries erases the personal data that
// DeleteCustomerAccount had to leave on deliveries still under way when the
// guest deleted the account: orders that have since finished, and orders
// untouched for 30 days. It handles at most limit orders and returns how many.
// A scrubbed order is detached from its customer, so it is never picked again.
func ScrubDeletedCustomerDeliveries(ctx context.Context, db *gorm.DB, now time.Time, limit int) (int, error) {
	if limit <= 0 {
		limit = deletedDeliveryBatchSize
	}
	var orderIDs []uint
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Table("delivery_orders").
			Joins("JOIN customers ON customers.id = delivery_orders.customer_id").
			Where("customers.is_active = ? AND customers.email LIKE ?", false, "deleted-%@deleted.invalid").
			Where("(delivery_orders.status IN ? AND delivery_orders.updated_at <= ?) OR delivery_orders.updated_at <= ?",
				terminalDeliveryStatuses, now.Add(-deletedDeliverySettle), now.Add(-deletedDeliveryAbandoned)).
			Order("delivery_orders.id").
			Limit(limit).
			Pluck("delivery_orders.id", &orderIDs).Error; err != nil {
			return err
		}
		return scrubDeliveryOrders(tx, orderIDs)
	})
	if err != nil {
		return 0, fmt.Errorf("scrub deliveries of deleted customers: %w", err)
	}
	return len(orderIDs), nil
}

// RunDeletedCustomerDeliveryJanitor runs ScrubDeletedCustomerDeliveries now and
// on every interval, in bounded batches, until ctx is cancelled.
func RunDeletedCustomerDeliveryJanitor(ctx context.Context, db *gorm.DB, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		logger.SafeTick("deleted-customer-deliveries-janitor", func() {
			total := 0
			for i := 0; i < deletedDeliveryMaxBatchesPerPass && ctx.Err() == nil; i++ {
				n, err := ScrubDeletedCustomerDeliveries(ctx, db, time.Now().UTC(), deletedDeliveryBatchSize)
				if err != nil {
					if ctx.Err() == nil {
						logger.Logger.Warnf("deleted-customer delivery scrub failed: %v", err)
					}
					return
				}
				total += n
				if n < deletedDeliveryBatchSize {
					break
				}
			}
			if total > 0 {
				logger.Logger.Infof("Erased guest data on %d deliveries of deleted accounts", total)
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
