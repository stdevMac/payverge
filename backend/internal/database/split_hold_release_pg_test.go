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

	"github.com/stdevmac/payverge/backend/internal/testperf"
)

// Staff release the holds and take cash at the moment the guest pays that same
// share by card. Whoever comes first, no money is lost and nothing is overpaid:
// the bill total is exactly the payments that were accepted.
func TestReleaseHoldsRacesGuestPayingTheShare_Postgres(t *testing.T) {
	ctx := context.Background()
	pg, err := testperf.StartIsolatedPostgres(ctx)
	require.NoError(t, err)
	prev := db
	t.Cleanup(func() { SetTestDB(prev); _ = pg.Terminate(ctx) })
	require.NoError(t, BootstrapGenesisSchema(pg.DB))
	SetTestDB(pg.DB)

	business := &Business{Name: "Split", OwnerAddress: "0xrelease"}
	require.NoError(t, db.Create(business).Error)
	staffWon, guestWon, blocked := 0, 0, 0
	for round := range 24 {
		bill := &Bill{BusinessID: business.ID, BillNumber: fmt.Sprintf("R-%d", round), Status: BillStatusOpen, Items: "[]", Subtotal: 2000, TotalAmount: 2000}
		require.NoError(t, db.Create(bill).Error)
		shares := [2]*BillSplitShare{}
		for i := range shares {
			shares[i], _, err = HoldBillSplitShare(HoldBillSplitShareInput{BillID: bill.ID, GuestSessionID: fmt.Sprintf("g%d", i),
				Mode: BillSplitModeCustom, AmountCents: 1000, IdempotencyKey: fmt.Sprintf("h%d", i), HoldTTL: time.Hour, Now: time.Now().UTC()})
			require.NoError(t, err)
		}
		// Every third checkout is recent, so staff are refused instead.
		created := time.Now().Add(-time.Hour)
		if round%3 == 0 {
			created = time.Now()
		}
		id := fmt.Sprintf("pay-%d", round)
		require.NoError(t, db.Create(&AlternativePayment{BillID: bill.ID, ParticipantAddr: id, CreatedAt: created,
			ParticipantName: fmt.Sprintf("stripe|split_share_id=%d", shares[0].ID),
			Amount:          1000, BillAmountCents: 1000, PaymentMethod: "stripe", Status: AltPaymentStatusPending}).Error)

		var staffErr, guestErr error
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, _, staffErr = CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 1500, 0, "cash"), nil)
		}()
		go func() {
			defer wg.Done()
			<-start
			_, _, guestErr = ApplyConfirmedPayment(ConfirmedPaymentInput{BillID: bill.ID, PayerAddr: "plugin", Amount: 1000, TxHash: "plugin_" + id,
				Status: PaymentStatusConfirmed, PaymentMethod: "stripe", SplitShare: &SplitSharePayment{ShareID: shares[0].ID, PaymentID: id}}, nil)
		}()
		close(start)
		wg.Wait()

		require.NoError(t, db.First(bill, bill.ID).Error)
		var expected int64
		if staffErr == nil {
			expected += 1500
		}
		if guestErr == nil {
			expected += 1000
		}
		require.Equal(t, expected, bill.PaidAmount, "staff: %v, guest: %v", staffErr, guestErr)
		require.LessOrEqual(t, bill.PaidAmount, bill.TotalAmount)
		require.False(t, staffErr != nil && guestErr != nil, "one of them must get through: staff %v, guest %v", staffErr, guestErr)
		if round%3 == 0 {
			require.Error(t, staffErr, "cash must not be taken while the guest is paying online")
		}
		switch {
		case errors.Is(staffErr, ErrOnlineCheckoutInProgress):
			blocked++
		case staffErr == nil:
			staffWon++
			require.ErrorIs(t, guestErr, ErrPaymentExceedsRemaining, "the caller refunds it")
		default:
			guestWon++
			require.ErrorIs(t, staffErr, ErrPaymentExceedsRemaining)
		}
	}
	t.Logf("staff first %d, guest first %d, staff refused while the guest pays %d", staffWon, guestWon, blocked)
}
