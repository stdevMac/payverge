package analytics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestClosedBillCount(t *testing.T) {
	db := setupAnalyticsTestDB(t)
	venue := createAnalyticsBusiness(t, db, "Closed Bills")
	other := &database.Business{BusinessId: "next-door", Name: "Next Door", OwnerAddress: "0xnextdoor"}
	require.NoError(t, db.GetGorm().Create(other).Error)
	start := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	at := start.Add(12 * time.Hour)
	add := func(businessID uint, number string, total, paid int64, status database.BillStatus, settledAt, closedAt *time.Time) {
		bill := createAnalyticsBill(t, db, businessID, number, total, paid, 0, status, at, at)
		require.NoError(t, db.GetGorm().Model(&database.Bill{}).Where("id = ?", bill.ID).
			Updates(map[string]interface{}{"settled_at": settledAt, "closed_at": closedAt}).Error)
	}
	yesterday, end := start.Add(-time.Minute), start.AddDate(0, 0, 1)

	add(venue.ID, "PAID", 1000, 1000, database.BillStatusPaid, &at, &at)
	add(venue.ID, "OLD-ROW", 1000, 1000, database.BillStatusClosed, nil, &at)
	add(venue.ID, "PART-REFUNDED", 1000, 400, database.BillStatusClosed, &start, &at)
	add(venue.ID, "POINTS", 0, 0, database.BillStatusClosed, &at, &at)

	add(venue.ID, "PART-PAID", 1000, 500, database.BillStatusPartial, nil, nil)
	add(venue.ID, "REOPENED", 1000, 500, database.BillStatusPartial, &at, nil)
	add(venue.ID, "REFUNDED", 1000, 0, database.BillStatusClosed, &at, &at)
	add(venue.ID, "VOIDED", 1000, 0, database.BillStatusVoided, nil, &at)
	add(venue.ID, "YESTERDAY", 1000, 1000, database.BillStatusClosed, &yesterday, &at)
	add(venue.ID, "TOMORROW", 1000, 1000, database.BillStatusPaid, &end, &end)
	add(other.ID, "OTHER", 1000, 1000, database.BillStatusPaid, &at, &at)

	count, err := NewAnalyticsService(db).ClosedBillCount(venue.ID, start, end)
	require.NoError(t, err)
	require.EqualValues(t, 4, count)
}
