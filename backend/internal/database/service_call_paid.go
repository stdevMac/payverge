package database

import (
	"encoding/json"
	"fmt"

	"gorm.io/gorm"
)

// ServiceCallClosedByPayment is the metadata closed_by of a "check, please"
// call that ended because the bill was paid, not because staff came over.
const ServiceCallClosedByPayment = "bill_paid"

// resolveCheckCallForPaidBillTx ends the table's open "check, please" call once
// its bill is paid, so neither the guest page nor the staff list keeps asking
// for a check. Calls for anything else stay: the guests may still want water.
func resolveCheckCallForPaidBillTx(tx *gorm.DB, bill *Bill) error {
	if bill.TableID == 0 {
		return nil
	}
	// Focused SQLite tests do not all own the alerts table.
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&OperationalAlert{}) {
		return nil
	}
	var calls []OperationalAlert
	if err := tx.Where("business_id = ? AND alert_type = ? AND resource_type = ? AND resource_id = ? AND status IN ?",
		bill.BusinessID, OperationalAlertTypeServiceCall, OperationalAlertResourceTypeTable, int64(bill.TableID),
		[]OperationalAlertStatus{OperationalAlertStatusOpen, OperationalAlertStatusClaimed}).
		Limit(1).Find(&calls).Error; err != nil {
		return fmt.Errorf("failed to load service call of paid bill: %w", err)
	}
	if len(calls) == 0 {
		return nil
	}
	var metadata map[string]any
	if err := json.Unmarshal(calls[0].Metadata, &metadata); err != nil || metadata["reason"] != "check" {
		return nil
	}
	metadata["closed_by"] = ServiceCallClosedByPayment
	raw, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("failed to encode service call: %w", err)
	}
	calls[0].Metadata = raw
	if err := tx.Model(&OperationalAlert{}).Where("id = ?", calls[0].ID).Update("metadata", calls[0].Metadata).Error; err != nil {
		return fmt.Errorf("failed to note why the service call ended: %w", err)
	}
	return resolveAlertsTx(tx, calls, "system", ServiceCallClosedByPayment)
}
