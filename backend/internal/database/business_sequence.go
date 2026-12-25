package database

import (
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// Names of the numbers a venue counts up on its own.
const (
	BusinessSequenceBill  = "bill"
	BusinessSequenceOrder = "order"
)

// BusinessSequence holds the last number a venue gave out. A missing row means
// none yet. Take the next one inside the transaction that uses it, as its last
// lock: the row serializes that venue's bills or orders until the commit.
type BusinessSequence struct {
	BusinessID uint   `gorm:"primaryKey;autoIncrement:false"`
	Name       string `gorm:"primaryKey;size:32"`
	LastValue  int64  `gorm:"not null;default:0"`
}

// nextBusinessNumberTx takes the venue's next number of that name. A
// transaction that needs both takes the bill number first.
func nextBusinessNumberTx(tx *gorm.DB, businessID uint, name string) (int64, error) {
	var next int64
	err := tx.Raw(`INSERT INTO business_sequences (business_id, name, last_value) VALUES (?, ?, 1)
ON CONFLICT (business_id, name) DO UPDATE SET last_value = business_sequences.last_value + 1
RETURNING last_value`, businessID, name).Scan(&next).Error
	if err != nil {
		// Tests on SQLite create only the tables they name. Postgres always has
		// this one, so a missing table there is an error.
		if tx.Dialector.Name() == "sqlite" && strings.Contains(err.Error(), "no such table") {
			return 0, nil
		}
		return 0, fmt.Errorf("next %s number of business %d: %w", name, businessID, err)
	}
	return next, nil
}

// AssignBillDisplayNumberTx gives a new bill the venue's next number. Whoever
// inserts a bill calls it right before the insert, in the same transaction.
func AssignBillDisplayNumberTx(tx *gorm.DB, bill *Bill) error {
	next, err := nextBusinessNumberTx(tx, bill.BusinessID, BusinessSequenceBill)
	if err != nil || next == 0 {
		return err
	}
	bill.DisplayNumber = &next
	return nil
}

// AssignOrderNumberTx gives a new order the venue's next number, unless the
// caller already named it. Call it right before the insert, in the same
// transaction.
func AssignOrderNumberTx(tx *gorm.DB, order *Order) error {
	if order.OrderNumber != "" {
		return nil
	}
	next, err := nextBusinessNumberTx(tx, order.BusinessID, BusinessSequenceOrder)
	if err != nil {
		return err
	}
	order.OrderNumber = strconv.FormatInt(next, 10)
	return nil
}

// BillLabel is the number of a bill as people see it, everywhere: on screens,
// on paper and in messages. bill_number is only the fallback for a bill
// without a number of its own.
func BillLabel(displayNumber *int64, billNumber string) string {
	if displayNumber != nil {
		return strconv.FormatInt(*displayNumber, 10)
	}
	return billNumber
}

// Label is the number of the bill as people see it. The row must be loaded
// with display_number and bill_number.
func (b *Bill) Label() string { return BillLabel(b.DisplayNumber, b.BillNumber) }

// BillIDByDisplayNumber finds the venue's bill by the number staff read on it.
func BillIDByDisplayNumber(businessID uint, number int64) (uint, error) {
	var bill Bill
	err := db.Select("id").Where("business_id = ? AND display_number = ?", businessID, number).Take(&bill).Error
	return bill.ID, err
}
