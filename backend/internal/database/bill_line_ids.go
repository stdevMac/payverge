package database

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/money"
)

// A bill keeps each line twice: in the bills.items snapshot and as a bill_items
// row, under one id. Up to 1.0.3 a bill created by staff kept the pricing run's
// text ids ("item-burger-17...") in the snapshot while its rows got UUIDs. The
// API returns the rows, so everything that edits the snapshot has to give those
// lines their row's id first.

// parseBillSnapshotTx reads the snapshot of a bill whose row the caller has
// locked, with every line under the id of its bill_items row. Only a bill that
// still has text ids costs the extra query.
func parseBillSnapshotTx(tx *gorm.DB, billID uint, raw string) ([]BillItem, error) {
	var snapshot []BillItem
	if strings.TrimSpace(raw) == "" {
		return snapshot, nil
	}
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		return nil, fmt.Errorf("failed to unmarshal items: %w", err)
	}
	if !hasTextLineID(snapshot) {
		return snapshot, nil
	}
	var rows []BillItem
	if err := tx.Where("bill_id = ?", billID).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		if isMissingBillItemsRelationError(err) {
			return snapshot, nil
		}
		return nil, fmt.Errorf("failed to query bill items: %w", err)
	}
	adoptBillRowIDs(snapshot, rows)
	return snapshot, nil
}

func hasTextLineID(items []BillItem) bool {
	return slices.ContainsFunc(items, func(item BillItem) bool {
		_, err := uuid.Parse(item.ID)
		return err != nil
	})
}

// adoptBillRowIDs gives each snapshot line with a text id the id and time of
// the row it was saved with: a row no other line has, for the same dish on the
// same order. Lines that are equal in all of that are interchangeable. A line
// without such a row keeps its id.
func adoptBillRowIDs(snapshot, rows []BillItem) {
	if !hasTextLineID(snapshot) {
		return
	}
	paired := make(map[string]bool, len(snapshot))
	for _, line := range snapshot {
		paired[line.ID] = true
	}
	// Price separates lines of one dish; the second pass accepts a row whose
	// price was filled in later (bundle components once had none).
	for _, comparePrice := range []bool{true, false} {
		for i := range snapshot {
			line := &snapshot[i]
			if _, err := uuid.Parse(line.ID); err == nil {
				continue
			}
			match := slices.IndexFunc(rows, func(row BillItem) bool {
				return !paired[row.ID] && sameBillLine(*line, row, comparePrice)
			})
			if match < 0 {
				continue
			}
			line.ID = rows[match].ID
			line.CreatedAt = rows[match].CreatedAt
			paired[line.ID] = true
		}
	}
}

func sameBillLine(line, row BillItem, comparePrice bool) bool {
	itemType := func(item BillItem) string {
		if value := strings.TrimSpace(item.ItemType); value != "" {
			return value
		}
		return "menu_item"
	}
	return line.MenuItemID == row.MenuItemID && line.Name == row.Name &&
		line.Quantity == row.Quantity && itemType(line) == itemType(row) &&
		sameOptionalID(line.OrderID, row.OrderID) &&
		sameOptionalID(line.BundleID, row.BundleID) &&
		sameOptionalID(line.ParentBundleID, row.ParentBundleID) &&
		sameOptionalID(line.SourceOfferID, row.SourceOfferID) &&
		slices.EqualFunc(line.Options, row.Options, func(a, b MenuItemOption) bool { return a.Name == b.Name }) &&
		(!comparePrice || money.CentsFromMajor(line.Price) == money.CentsFromMajor(row.Price) &&
			money.CentsFromMajor(line.Subtotal) == money.CentsFromMajor(row.Subtotal))
}
