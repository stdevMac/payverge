package jobs

import (
	"github.com/stdevmac/payverge/backend/internal/crm"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/logger"

	"gorm.io/gorm"
)

const defaultCRMSettlementReconciliationLimit = 100

// ReconcileCRMSettlementVisits backfills missing CRM visits for already-paid bills.
func ReconcileCRMSettlementVisits(db *gorm.DB, limit int) {
	if db == nil {
		logger.Logger.Warn("CRM settlement reconciliation skipped: database is nil")
		return
	}
	if limit <= 0 {
		limit = defaultCRMSettlementReconciliationLimit
	}

	// RecordBillSettlementVisit ignores bills of venues with the CRM off, so
	// they stay unrecorded. Leave them out here, or the oldest of them fill the
	// limit on every run and no other venue gets its visits.
	var billIDs []uint
	if err := db.Model(&database.Bill{}).
		Joins("JOIN businesses b ON b.id = bills.business_id AND b.crm_enabled = ?", true).
		Joins("JOIN customer_businesses cb ON cb.customer_id = bills.crm_customer_id AND cb.business_id = bills.business_id AND cb.is_active = ?", true).
		Joins("LEFT JOIN customer_visits cv ON cv.bill_id = bills.id").
		Where("bills.status = ? AND bills.crm_customer_id IS NOT NULL AND cv.id IS NULL", database.BillStatusPaid).
		Order("bills.updated_at ASC, bills.id ASC").
		Limit(limit).
		Pluck("bills.id", &billIDs).Error; err != nil {
		logger.Logger.Warnf("Failed to query CRM settlement reconciliation bills: %v", err)
		return
	}

	service := crm.NewService(db)
	for _, billID := range billIDs {
		if err := service.RecordBillSettlementVisit(billID); err != nil {
			logger.Logger.Warnf("Failed to reconcile CRM settlement visit for bill %d: %v", billID, err)
		}
	}
}
