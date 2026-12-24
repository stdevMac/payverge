package loyalty

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestRedeemPoints_WholeUnitCurrencyGrantsWholeUnits(t *testing.T) {
	for _, tc := range []struct {
		currency                    string
		points                      int
		wantDiscount                int64
		wantDeducted, wantRemaining int
		wantErr                     error
	}{
		{"JPY", 250, 200, 200, 300, nil}, // 2.5 yen: 2 off, 50 points kept
		{"JPY", 99, 0, 0, 500, ErrPointsTooSmall},
		{"USD", 250, 250, 250, 250, nil},
	} {
		db := setupLoyaltyTestDB(t)
		business := &database.Business{BusinessId: "whole", Name: "Whole", OwnerAddress: "0xo", DefaultCurrency: tc.currency}
		require.NoError(t, db.Create(business).Error)
		require.NoError(t, db.Create(&database.LoyaltyProgram{BusinessID: business.ID, Enabled: true, PointsPerDollar: 1, RedemptionPointsPerDollar: 100}).Error)
		require.NoError(t, db.Create(&database.CustomerBusiness{CustomerID: 1, BusinessID: business.ID, LoyaltyPoints: 500, IsActive: true}).Error)
		bill := &database.Bill{BusinessID: business.ID, TableID: 1, BillNumber: "W", Items: "[]", Status: database.BillStatusOpen, Subtotal: 100000, TotalAmount: 100000}
		require.NoError(t, db.Create(bill).Error)

		discount, deducted, _, err := RedeemPoints(db, 1, bill.ID, business.ID, tc.points)
		require.ErrorIs(t, err, tc.wantErr)
		require.Equal(t, tc.wantDiscount, discount)
		require.Equal(t, tc.wantDeducted, deducted)
		var member database.CustomerBusiness
		require.NoError(t, db.First(&member).Error)
		require.Equal(t, tc.wantRemaining, member.LoyaltyPoints)
		var stored database.Bill
		require.NoError(t, db.First(&stored, bill.ID).Error)
		require.Equal(t, 100000-tc.wantDiscount, stored.TotalAmount)
	}
}
