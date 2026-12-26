package database

import (
	"fmt"
	"net/http"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// guestOrderReplacedTTL is far longer than a request can be on its way.
const guestOrderReplacedTTL = 24 * time.Hour

func guestOrderReplacedEndpoint(businessID uint) string {
	return fmt.Sprintf("guest-order-replaced:%d", businessID)
}

// MarkGuestOrdersReplacedTx makes later requests with these ids refusable: the
// order with the id `by` took their place. The rows live in idempotency_keys,
// whose janitor removes them after their TTL.
func MarkGuestOrdersReplacedTx(tx *gorm.DB, businessID uint, requestIDs []string, by string) error {
	if len(requestIDs) == 0 {
		return nil
	}
	now := time.Now()
	rows := make([]MenuImportReceipt, len(requestIDs))
	for i, id := range requestIDs {
		rows[i] = MenuImportReceipt{
			Key: id, Endpoint: guestOrderReplacedEndpoint(businessID), BusinessID: &businessID, RequestHash: by,
			ResponseStatus: http.StatusConflict, CreatedAt: now, TTLAt: now.Add(guestOrderReplacedTTL),
		}
	}
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}, {Name: "endpoint"}},
		DoNothing: true,
	}).Create(&rows).Error; err != nil {
		return fmt.Errorf("failed to mark guest orders as replaced: %w", err)
	}
	return nil
}

// GuestOrderReplacedTx reports whether a later order replaced the one with this
// request id.
func GuestOrderReplacedTx(tx *gorm.DB, businessID uint, requestID string) (bool, error) {
	var found []int
	if err := tx.Raw("SELECT 1 FROM idempotency_keys WHERE key = ? AND endpoint = ?",
		requestID, guestOrderReplacedEndpoint(businessID)).Scan(&found).Error; err != nil {
		return false, fmt.Errorf("failed to check for a later guest order: %w", err)
	}
	return len(found) > 0, nil
}
