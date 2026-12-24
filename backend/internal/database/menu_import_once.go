package database

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MaxMenuImportKeyLen matches the limit of the Idempotency middleware.
const MaxMenuImportKeyLen = 128

// ErrMenuAlreadyImported means the key already imported other dishes.
var ErrMenuAlreadyImported = errors.New("menu import key already used with different dishes")

// MenuImportReceipt is a row of idempotency_keys, the table behind the
// Idempotency middleware, whose janitor also removes these rows after their TTL.
// Unlike the middleware's rows, it is committed together with the menu: when the
// receipt exists the dishes are on the menu, and when it does not they are not.
type MenuImportReceipt struct {
	ID             uint   `gorm:"primaryKey"`
	Key            string `gorm:"not null;uniqueIndex:idempotency_keys_key_endpoint,priority:1"`
	Endpoint       string `gorm:"not null;uniqueIndex:idempotency_keys_key_endpoint,priority:2"`
	BusinessID     *uint
	RequestHash    string `gorm:"not null"`
	ResponseStatus int    `gorm:"not null;default:0"`
	ResponseBody   []byte
	CreatedAt      time.Time
	TTLAt          time.Time `gorm:"column:ttl_at"`
}

func (MenuImportReceipt) TableName() string { return "idempotency_keys" }

const menuImportReceiptTTL = 24 * time.Hour

type menuImportResult struct {
	Version uint `json:"version"`
}

// MenuImportContentHash identifies the dishes a client sent.
func MenuImportContentHash(categories []MenuCategory) (string, error) {
	content, err := json.Marshal(categories)
	if err != nil {
		return "", fmt.Errorf("failed to hash menu import: %w", err)
	}
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:]), nil
}

// ImportMenuCategoriesOnce appends categories to the venue's menu at most once
// per key. Repeating a key with the same content returns the first result with
// replayed set; with other content it returns ErrMenuAlreadyImported. Without a
// key it always appends.
func ImportMenuCategoriesOnce(businessID uint, categories []MenuCategory, key, contentHash string) (version uint, replayed bool, err error) {
	if key == "" {
		version, err = AppendMenuCategories(businessID, categories)
		return version, false, err
	}
	// The key is only unique within the venue.
	endpoint := fmt.Sprintf("menu-import:%d", businessID)
	version, err = retryMenuAppend(func() (uint, error) {
		var attemptVersion uint
		replayed = false
		err := db.Transaction(func(tx *gorm.DB) error {
			now := time.Now()
			receipt := MenuImportReceipt{
				Key: key, Endpoint: endpoint, BusinessID: &businessID, RequestHash: contentHash,
				CreatedAt: now, TTLAt: now.Add(menuImportReceiptTTL),
			}
			// A second request with the key waits here until the first one ends.
			claim := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "key"}, {Name: "endpoint"}},
				DoNothing: true,
			}).Create(&receipt)
			if claim.Error != nil {
				return fmt.Errorf("failed to claim menu import: %w", claim.Error)
			}
			if claim.RowsAffected == 0 {
				var first MenuImportReceipt
				if err := tx.Where("key = ? AND endpoint = ?", key, endpoint).Take(&first).Error; err != nil {
					return fmt.Errorf("failed to read menu import: %w", err)
				}
				if first.RequestHash != contentHash {
					return ErrMenuAlreadyImported
				}
				var result menuImportResult
				if err := json.Unmarshal(first.ResponseBody, &result); err != nil {
					return fmt.Errorf("failed to read menu import result: %w", err)
				}
				attemptVersion, replayed = result.Version, true
				return nil
			}

			newVersion, err := appendMenuCategoriesTx(tx, businessID, categories)
			if err != nil {
				return err
			}
			body, err := json.Marshal(menuImportResult{Version: newVersion})
			if err != nil {
				return fmt.Errorf("failed to store menu import result: %w", err)
			}
			attemptVersion = newVersion
			if err := tx.Model(&MenuImportReceipt{}).Where("id = ?", receipt.ID).Updates(map[string]interface{}{
				"response_status": http.StatusOK,
				"response_body":   body,
			}).Error; err != nil {
				return fmt.Errorf("failed to store menu import result: %w", err)
			}
			return nil
		})
		return attemptVersion, err
	})
	if err != nil {
		return 0, false, err
	}
	return version, replayed, nil
}
