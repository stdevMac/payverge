package emails

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// A marketing opt-out is one email_delivery_events row per address, keyed by a
// hash of it. The address may belong to no account (a venue's contact email), so
// users.email_enabled alone cannot hold it. The suppression list cannot either:
// it also blocks receipts and account mail.
const (
	optOutProvider  = "payverge"
	optOutEventType = "marketing.unsubscribed"
	optOutBatch     = 1000
)

func marketingOptOutKey(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return "unsubscribe:" + hex.EncodeToString(sum[:])
}

// RecordMarketingOptOut remembers that an address unsubscribed. Idempotent.
func RecordMarketingOptOut(db *gorm.DB, email string) error {
	now := time.Now().UTC()
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "provider"}, {Name: "webhook_id"}},
		DoNothing: true,
	}).Create(&EmailDeliveryEvent{
		Provider:   optOutProvider,
		WebhookID:  marketingOptOutKey(email),
		EventType:  optOutEventType,
		OccurredAt: &now,
		ReceivedAt: now,
	}).Error
}

// ClearMarketingOptOut forgets an unsubscribe, for a person who turned email
// back on.
func ClearMarketingOptOut(db *gorm.DB, email string) error {
	return db.Where("provider = ? AND webhook_id = ?", optOutProvider, marketingOptOutKey(email)).
		Delete(&EmailDeliveryEvent{}).Error
}

// MarketingOptOuts returns which of the addresses unsubscribed, lower-cased.
func MarketingOptOuts(ctx context.Context, db *gorm.DB, addresses []string) (map[string]bool, error) {
	byKey := make(map[string]string, len(addresses))
	keys := make([]string, 0, len(addresses))
	for _, address := range addresses {
		address = strings.ToLower(strings.TrimSpace(address))
		key := marketingOptOutKey(address)
		if _, seen := byKey[key]; address == "" || seen {
			continue
		}
		byKey[key] = address
		keys = append(keys, key)
	}
	out := make(map[string]bool)
	for start := 0; start < len(keys); start += optOutBatch {
		var found []string
		if err := db.WithContext(ctx).Model(&EmailDeliveryEvent{}).
			Where("provider = ? AND webhook_id IN ?", optOutProvider, keys[start:min(start+optOutBatch, len(keys))]).
			Pluck("webhook_id", &found).Error; err != nil {
			return nil, fmt.Errorf("load marketing opt-outs: %w", err)
		}
		for _, key := range found {
			out[byKey[key]] = true
		}
	}
	return out, nil
}
