package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUnassignedCashListMatchesSummary_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Postgres container test in -short (repo container-test convention)")
	}
	pg := startGenesisPostgres(t)

	business := Business{
		BusinessId:   "unassigned-cash-pg",
		OwnerAddress: "0x1111111111111111111111111111111111111111",
		Name:         "Unassigned cash",
		IsActive:     true,
	}
	require.NoError(t, pg.DB.Create(&business).Error)
	bill := Bill{
		BusinessID: business.ID, BillNumber: "CASH-PG", Status: BillStatusOpen,
		Items: "[]", TotalAmount: 5_000,
	}
	require.NoError(t, pg.DB.Create(&bill).Error)
	paidAt := time.Now().UTC().Add(-time.Hour)
	for _, status := range []AlternativePaymentStatus{AltPaymentStatusConfirmed, AltPaymentStatusRefunded} {
		require.NoError(t, pg.DB.Create(&AlternativePayment{
			BillID: bill.ID, ParticipantAddr: "counter", Amount: 1_000, BillAmountCents: 1_000, TipAmountCents: 100,
			PaymentMethod: PaymentMethodCash, Status: status, ConfirmedAt: &paidAt, CreatedAt: paidAt,
		}).Error)
	}

	count, totalCents, err := UnassignedCashAlternativePaymentSummary(pg.DB, business.ID)
	require.NoError(t, err)
	require.Equal(t, int64(3), count)
	require.Equal(t, int64(1_100), totalCents)

	var listed int64
	for offset := 0; offset < 3; offset++ {
		items, total, err := ListUnassignedCashAlternativePayments(pg.DB, business.ID, 1, offset)
		require.NoError(t, err)
		require.Equal(t, count, total)
		require.Len(t, items, 1)
		listed += items[0].AmountCents
	}
	require.Equal(t, totalCents, listed)
}
