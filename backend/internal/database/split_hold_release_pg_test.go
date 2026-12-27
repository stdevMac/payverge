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

// Opening the wallet for a share and taking cash for it wait for each other, and
// the refused payment leaves its pause behind.
func TestStaffPaymentAndQuoteForOneShare_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Postgres")
	}
	gdb := startGenesisPostgres(t).DB
	prev := db
	SetTestDB(gdb)
	t.Cleanup(func() { SetTestDB(prev) })
	bizID := seedGenesisBusiness(t, gdb, "staff-quote")

	quoteWon, staffWon := 0, 0
	for round := range 12 {
		bill := &Bill{BusinessID: bizID, BillNumber: fmt.Sprintf("SQ-%d", round), Status: BillStatusOpen, Items: "[]", TotalAmount: 10000}
		require.NoError(t, gdb.Create(bill).Error)
		share, other := holdTestShare(t, bill.ID, "g1", 6000), holdTestShare(t, bill.ID, "g2", 4000)

		var wg sync.WaitGroup
		var quoteErr, staffErr error
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			var quote *CryptoPaymentQuote
			if quote, quoteErr = askForShare(bill, share); quoteErr == nil {
				quoteErr = SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, time.Now())
			}
		}()
		go func() {
			defer wg.Done()
			<-start
			if round%4 > 1 { // let the guest come first
				time.Sleep(20 * time.Millisecond)
			}
			if round%2 == 0 {
				_, _, staffErr = CreateConfirmedAlternativePaymentForShare(staffCash(bill.ID, 6000, 0, "s"), share.ID, nil)
			} else {
				_, _, staffErr = CreateConfirmedAlternativePaymentReleasingHolds(staffCash(bill.ID, 10000, 0, "s"), nil)
			}
		}()
		close(start)
		wg.Wait()

		require.False(t, staffErr == nil && quoteErr == nil, "the guest would pay a share that is paid")
		if staffErr != nil {
			quoteWon++
			require.NoError(t, quoteErr)
			require.ErrorIs(t, staffErr, ErrOnlineCheckoutInProgress)
			_, err := askForShare(bill, share)
			require.ErrorIs(t, err, ErrCryptoQuotesPaused)
			_, err = askForShare(bill, other)
			require.NoError(t, err)
		} else {
			staffWon++
		}
	}
	require.Positive(t, quoteWon)
	require.Positive(t, staffWon)
}
