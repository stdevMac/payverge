package crm

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A visit recorded late is of a bill that may be refunded already, and a bill
// that is paid again gets its visit back.
func TestSettlementVisitFollowsWhatIsLeftPaid(t *testing.T) {
	db := setupCRMSettlementTestDB(t)
	service := NewService(db)
	business := createCRMSettlementBusiness(t, db, true)
	require.NoError(t, db.Create(&database.LoyaltyProgram{BusinessID: business.ID, Enabled: true, PointsPerDollar: 1}).Error)
	customer := createCRMSettlementCustomer(t, db)
	connection := createCRMSettlementConnection(t, db, customer.ID, business.ID, true) // 7 points, 12.25, 2 visits
	bill := createCRMSettlementBill(t, db, business.ID, &customer.ID, database.BillStatusPaid, 10000, "")

	for _, step := range []struct {
		paid   int64
		points int
		spent  float64
		visits int
	}{{2500, 32, 37.25, 3}, {0, 7, 12.25, 2}, {10000, 107, 112.25, 3}, {10000, 107, 112.25, 3}} {
		require.NoError(t, db.Model(bill).Update("paid_amount", step.paid).Error)
		require.NoError(t, service.RecordBillSettlementVisit(bill.ID))
		var guest database.CustomerBusiness
		require.NoError(t, db.First(&guest, connection.ID).Error)
		require.Equal(t, step.points, guest.LoyaltyPoints)
		require.InDelta(t, step.spent, guest.TotalSpent, 0.001)
		require.Equal(t, step.visits, guest.VisitCount)
	}
}
