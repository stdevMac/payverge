//go:build integration_postgres

package database

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/testperf"
)

// Several payments of one share arrive at the same moment, before any of them
// closed it. One counts. The others would fill the bill, so none of them may
// make it paid, and the last guest can still pay.
func TestDoublePaidShare_OneCounts_Postgres(t *testing.T) {
	ctx := context.Background()
	pg, err := testperf.StartIsolatedPostgres(ctx)
	require.NoError(t, err)
	prev := db
	paidHooks := 0
	SetBillPaidInTxHook(func(*gorm.DB, *Bill, *uint, *uint) error { paidHooks++; return nil })
	t.Cleanup(func() {
		SetBillPaidInTxHook(nil)
		SetTestDB(prev)
		_ = pg.Terminate(ctx)
	})
	require.NoError(t, BootstrapGenesisSchema(pg.DB))
	SetTestDB(pg.DB)

	business := &Business{Name: "Split", OwnerAddress: "0xsplit"}
	require.NoError(t, db.Create(business).Error)
	pay := func(bill *Bill, share *BillSplitShare, id string) error {
		_, _, err := ApplyConfirmedPayment(ConfirmedPaymentInput{
			BillID: bill.ID, PayerAddr: "plugin", Amount: 1000, TxHash: "plugin_" + id, Status: PaymentStatusConfirmed,
			PaymentMethod: "stripe", SplitShare: &SplitSharePayment{ShareID: share.ID, PaymentID: id},
		}, nil)
		return err
	}
	for round := range 5 {
		paidHooks = 0
		bill := &Bill{BusinessID: business.ID, BillNumber: fmt.Sprintf("S-%d", round), Status: BillStatusOpen, Items: "[]", Subtotal: 2000, TotalAmount: 2000}
		require.NoError(t, db.Create(bill).Error)
		var shares [2]*BillSplitShare
		for i := range shares {
			expires := time.Now().Add(time.Hour)
			shares[i] = &BillSplitShare{BillID: bill.ID, GuestSessionID: fmt.Sprintf("g%d", i), Mode: BillSplitModeCustom, AmountCents: 1000,
				Status: BillSplitShareStatusHeld, HoldExpiresAt: &expires, ClaimedItemIDs: []string{}, ClaimedFractions: map[string]string{}}
			require.NoError(t, db.Create(shares[i]).Error)
		}
		track := func(share *BillSplitShare, id string) {
			require.NoError(t, db.Create(&AlternativePayment{BillID: bill.ID, ParticipantAddr: id, ParticipantName: fmt.Sprintf("stripe|split_share_id=%d", share.ID),
				Amount: 1000, BillAmountCents: 1000, PaymentMethod: "stripe", Status: AltPaymentStatusPending}).Error)
		}
		const guests = 6
		results := make([]error, guests)
		for i := range guests {
			track(shares[0], fmt.Sprintf("p%d-%d", round, i))
		}
		var wg sync.WaitGroup
		for i := range guests {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i] = pay(bill, shares[0], fmt.Sprintf("p%d-%d", round, i))
			}()
		}
		wg.Wait()
		counted := 0
		for _, err := range results {
			if err == nil {
				counted++
			} else {
				require.True(t, errors.Is(err, ErrSplitShareDoublePaid), "%v", err)
			}
		}
		require.Equal(t, 1, counted)
		require.Zero(t, paidHooks, "a double payment made the bill paid")

		last := fmt.Sprintf("last-%d", round)
		track(shares[1], last)
		require.NoError(t, pay(bill, shares[1], last))
		require.Equal(t, 1, paidHooks)
		require.NoError(t, db.First(bill, bill.ID).Error)
		require.Equal(t, BillStatusPaid, bill.Status)
		require.Equal(t, int64(2000), bill.PaidAmount)
	}
	// The running totals equal what a rebuild from the payments gives.
	var aggregate BusinessRevenueAggregate
	require.NoError(t, db.Where("business_id = ?", business.ID).First(&aggregate).Error)
	rebuilt, err := recognizedPaymentAggregateTotalsTx(db, business.ID)
	require.NoError(t, err)
	require.Equal(t, int64(10000), aggregate.NetRevenueCents)
	require.Equal(t, rebuilt.NetRevenueCents, aggregate.NetRevenueCents)
	require.Equal(t, rebuilt.GrossRevenueCents, aggregate.GrossRevenueCents)
	require.Equal(t, rebuilt.PositiveEventCount, aggregate.PositiveEventCount)
}
