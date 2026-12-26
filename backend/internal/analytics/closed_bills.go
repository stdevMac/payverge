package analytics

import (
	"fmt"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// ClosedBillCount counts the bills that were settled in [start, end). A bill
// that is still open, was voided or was refunded in full is not one of them.
// Bills from before settled_at was recorded are dated by closed_at.
func (s *AnalyticsService) ClosedBillCount(businessID uint, start, end time.Time) (int64, error) {
	start, end = start.UTC(), end.UTC()
	var count int64
	err := s.db.GetGorm().Model(&database.Bill{}).
		Where("business_id = ? AND status IN ?", businessID, []database.BillStatus{database.BillStatusPaid, database.BillStatusClosed}).
		// A bill covered by points or an offer is closed with nothing to pay.
		Where("(paid_amount > 0 OR total_amount = 0)").
		Where("((settled_at >= ? AND settled_at < ?) OR (settled_at IS NULL AND closed_at >= ? AND closed_at < ?))", start, end, start, end).
		Count(&count).Error
	if err != nil {
		return 0, fmt.Errorf("failed to count closed bills: %w", err)
	}
	return count, nil
}
