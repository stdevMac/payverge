package database

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CreateTablesBulk adds one table per name in a single transaction. Names the
// venue already uses, and repeats within the list, are returned in skipped
// instead (ignoring case), so repeating a request adds nothing. Deactivated
// tables count too: they keep their name when they are switched back on.
func CreateTablesBulk(businessID uint, names []string, capacity int) (created []Table, skipped []string, err error) {
	err = db.Transaction(func(tx *gorm.DB) error {
		// Two requests at once would both read the names as free. The weaker
		// lock still lets orders and bills reference the venue meanwhile.
		var lockedID uint
		if err := tx.Model(&Business{}).Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).
			Select("id").Where("id = ?", businessID).Take(&lockedID).Error; err != nil {
			return fmt.Errorf("failed to lock business: %w", err)
		}

		var existing []string
		if err := tx.Model(&Table{}).Where("business_id = ?", businessID).
			Pluck("name", &existing).Error; err != nil {
			return fmt.Errorf("failed to read table names: %w", err)
		}
		taken := make(map[string]bool, len(existing)+len(names))
		for _, name := range existing {
			taken[tableNameKey(name)] = true
		}

		now := time.Now()
		for _, name := range names {
			name = strings.TrimSpace(name)
			key := tableNameKey(name)
			if taken[key] {
				skipped = append(skipped, name)
				continue
			}
			taken[key] = true
			created = append(created, Table{
				BusinessID: businessID,
				Name:       name,
				Capacity:   capacity,
				IsActive:   true,
				CreatedAt:  now,
				UpdatedAt:  now,
			})
		}
		if len(created) == 0 {
			return nil
		}

		codes, err := uniqueTableCodes(tx, len(created))
		if err != nil {
			return err
		}
		for i := range created {
			created[i].TableCode = codes[i]
		}
		if err := tx.Omit(clause.Associations).Create(&created).Error; err != nil {
			return fmt.Errorf("failed to create tables: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return created, skipped, nil
}

func tableNameKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// uniqueTableCodes returns n codes that differ from each other and from every
// stored code, checking the whole batch with one query.
func uniqueTableCodes(tx *gorm.DB, n int) ([]string, error) {
	for attempts := 0; attempts < 10; attempts++ {
		seen := make(map[string]bool, n)
		codes := make([]string, 0, n)
		for len(codes) < n {
			code, err := randomTableCode(10)
			if err != nil {
				return nil, err
			}
			if !seen[code] {
				seen[code] = true
				codes = append(codes, code)
			}
		}
		var clashes int64
		if err := tx.Model(&Table{}).Where("table_code IN ?", codes).Count(&clashes).Error; err != nil {
			return nil, fmt.Errorf("failed to check table codes: %w", err)
		}
		if clashes == 0 {
			return codes, nil
		}
	}
	return nil, fmt.Errorf("failed to generate unique table codes after 10 attempts")
}
