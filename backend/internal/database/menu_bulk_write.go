package database

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// ApplyMenuCategoriesTx writes the whole categories tree for a business's active
// menu under optimistic-concurrency control, inside the caller's transaction.
// It only writes when the stored version still equals expectedVersion and bumps
// the version by one atomically. Returns ErrMenuVersionConflict on mismatch.
// Mirrors updateMenuWithVersionCheck but is tx-aware so apply can bundle the
// menu write, audit insert, and proposal status update atomically.
func ApplyMenuCategoriesTx(tx *gorm.DB, businessID uint, categories []MenuCategory, expectedVersion uint) (newVersion uint, err error) {
	var menu Menu
	if err := tx.Where("business_id = ? AND is_active = ?", businessID, true).First(&menu).Error; err != nil {
		return 0, fmt.Errorf("failed to load menu: %w", err)
	}
	ensureMenuEntityIDs(categories)
	categoriesJSON, err := json.Marshal(categories)
	if err != nil {
		return 0, fmt.Errorf("failed to marshal categories: %w", err)
	}
	result := tx.Model(&Menu{}).
		Where("id = ? AND version = ?", menu.ID, expectedVersion).
		Updates(map[string]interface{}{
			"categories": string(categoriesJSON),
			"version":    expectedVersion + 1,
			"updated_at": time.Now(),
		})
	if result.Error != nil {
		return 0, fmt.Errorf("failed to update menu: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return 0, ErrMenuVersionConflict
	}
	return expectedVersion + 1, nil
}

// ApplyMenuCategories is the non-transactional convenience wrapper.
func ApplyMenuCategories(businessID uint, categories []MenuCategory, expectedVersion uint) (uint, error) {
	return ApplyMenuCategoriesTx(db, businessID, categories, expectedVersion)
}

// AppendMenuCategories merges newCategories into a business's active menu under
// optimistic concurrency, retrying on a concurrent version bump, and creates the
// menu when none exists. Used by the AI import + wizard rails, which hold no
// client version. Never surfaces ErrMenuVersionConflict to the caller.
func AppendMenuCategories(businessID uint, newCategories []MenuCategory) (uint, error) {
	return retryMenuAppend(func() (uint, error) {
		return appendMenuCategoriesTx(db, businessID, newCategories)
	})
}

// errMenuCreate marks a failed first-menu insert: another request may have just
// created the menu, so the append is tried again on top of it.
var errMenuCreate = errors.New("failed to create menu")

func retryMenuAppend(attempt func() (uint, error)) (uint, error) {
	const maxAttempts = 5
	var lastErr error
	for i := 0; i < maxAttempts; i++ {
		version, err := attempt()
		if err == nil {
			return version, nil
		}
		if !errors.Is(err, ErrMenuVersionConflict) && !errors.Is(err, errMenuCreate) {
			return 0, err
		}
		lastErr = err
	}
	return 0, lastErr
}

func appendMenuCategoriesTx(tx *gorm.DB, businessID uint, newCategories []MenuCategory) (uint, error) {
	menu, existing, err := getMenuByBusinessIDTx(tx, businessID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		newMenu := &Menu{BusinessID: businessID, IsActive: true, Version: 1}
		if err := createMenuTx(tx, newMenu, newCategories); err != nil {
			return 0, fmt.Errorf("%w: %w", errMenuCreate, err)
		}
		return newMenu.Version, nil
	}
	if err != nil {
		return 0, err
	}
	merged := append(append([]MenuCategory{}, existing...), newCategories...)
	return ApplyMenuCategoriesTx(tx, businessID, merged, menu.Version)
}
