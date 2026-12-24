package crm

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Rows with equal sort values must keep one order across page requests, or a
// customer shows on two pages while another shows on none. The id decides ties.
func TestCustomerListOrdersTiesByID(t *testing.T) {
	db := setupCRMHandlerTestDB(t)
	svc := NewService(db)
	business := createCRMTestBusiness(t, db, "sort-ties", "0xSortTies", "Sort Ties")
	sameTime := time.Now().UTC().Truncate(time.Second)
	for i := 0; i < 7; i++ {
		customer := createCRMTestCustomer(t, db, fmt.Sprintf("tie-%d@example.com", i))
		require.NoError(t, db.Create(&database.CustomerBusiness{
			CustomerID: customer.ID, BusinessID: business.ID, IsActive: true,
			VisitCount: 1, LoyaltyTier: "Bronze", TotalSpent: 10,
			LastVisitAt: &sameTime, FirstVisitAt: sameTime, CreatedAt: sameTime,
		}).Error)
	}

	for _, sortBy := range []string{"", "visit_count", "loyalty_tier", "total_spent", "last_visit_at"} {
		for _, dir := range []string{"asc", "desc"} {
			var ids []uint
			for page := 1; page <= 3; page++ {
				rows, _, err := svc.GetBusinessCustomersSorted(business.ID, page, 3, "", "", sortBy, dir)
				require.NoError(t, err)
				for _, row := range rows {
					ids = append(ids, row.ID)
				}
			}
			require.Len(t, ids, 7)
			for i := 1; i < len(ids); i++ {
				require.Greater(t, ids[i-1], ids[i], "sort=%q dir=%s", sortBy, dir)
			}
		}
	}

	for sortBy := range customerSortColumns {
		clause, _ := resolveCustomerOrderClause(sortBy, "asc")
		require.Contains(t, clause, "customer_businesses.id DESC", sortBy)
	}
}
