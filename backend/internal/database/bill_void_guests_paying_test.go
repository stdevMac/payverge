package database

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupVoidWithGuestsPaying(t *testing.T) (*DB, *Bill) {
	t.Helper()
	wrapper := setupCryptoQuoteTestDB(t)
	require.NoError(t, wrapper.GetGorm().AutoMigrate(&Order{}, &CustomerBusiness{}, &OperationalAlert{}, &OperationalAlertEvent{}))
	return wrapper, createBillSplitBill(t, wrapper, "void-paying", 5000)
}

// USDC on its way cannot be stopped, so it would reach a voided bill.
func TestVoidBillWaitsForAUSDCPayment(t *testing.T) {
	now := time.Now().UTC()
	at := func(d time.Duration) *time.Time { v := now.Add(d); return &v }
	for _, tc := range []struct {
		name      string
		issued    time.Duration
		submitted *time.Time
		status    CryptoPaymentQuoteStatus
		waits     bool
	}{
		{"fresh quote", -time.Minute, nil, CryptoPaymentQuoteStatusActive, true},
		{"the guest walked away before the wallet", -6 * time.Minute, nil, CryptoPaymentQuoteStatusActive, false},
		{"wallet opened 20 minutes ago", -20 * time.Minute, at(-20 * time.Minute), CryptoPaymentQuoteStatusActive, true},
		{"wallet opened, just expired and swept", -31 * time.Minute, at(-30 * time.Minute), CryptoPaymentQuoteStatusExpired, true},
		{"wallet opened, past the grace", -33 * time.Minute, at(-32 * time.Minute), CryptoPaymentQuoteStatusExpired, false},
		{"already used", -time.Minute, at(-time.Minute), CryptoPaymentQuoteStatusConsumed, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, bill := setupVoidWithGuestsPaying(t)
			id := insertCryptoQuote(t, bill, now.Add(tc.issued))
			require.NoError(t, db.Model(&CryptoPaymentQuote{}).Where("id = ?", id).
				Updates(map[string]any{"submitted_at": tc.submitted, "status": tc.status}).Error)

			_, err := VoidBill(bill.ID, "s", "guest left")
			var stored Bill
			require.NoError(t, db.First(&stored, bill.ID).Error)
			if tc.waits {
				require.ErrorIs(t, err, ErrBillVoidPaymentOnItsWay)
				require.Equal(t, BillStatusOpen, stored.Status)
				return
			}
			require.NoError(t, err)
			require.Equal(t, BillStatusVoided, stored.Status)
		})
	}
}

func TestMergeWaitsWhileTheWalletIsOpen(t *testing.T) {
	_, _, err := mergeTwoSeatedTables(t, func(source, _ *Bill) {
		id := insertCryptoQuote(t, source, time.Now().Add(-20*time.Minute))
		require.NoError(t, db.Model(&CryptoPaymentQuote{}).Where("id = ?", id).Update("submitted_at", time.Now().Add(-20*time.Minute)).Error)
	})
	require.ErrorIs(t, err, ErrFloorMergePaymentOnItsWay)
}

func TestVoidBillEndsPaymentRequestsAndSplitHolds(t *testing.T) {
	_, bill := setupVoidWithGuestsPaying(t)
	share, _, err := HoldBillSplitShare(HoldBillSplitShareInput{
		BillID: bill.ID, GuestSessionID: "g1", Mode: BillSplitModeCustom, AmountCents: 2000, HoldTTL: time.Hour, Now: time.Now().UTC(),
	})
	require.NoError(t, err)
	request := &AlternativePayment{BillID: bill.ID, ParticipantAddr: "guest", Amount: 3000, PaymentMethod: PaymentMethodCash, Status: AltPaymentStatusPending}
	require.NoError(t, db.Create(request).Error)

	_, err = VoidBill(bill.ID, "s", "guest left")
	require.NoError(t, err)
	require.NoError(t, db.First(request, request.ID).Error)
	require.Equal(t, AltPaymentStatusExpired, request.Status)
	require.NoError(t, db.First(share, share.ID).Error)
	require.Equal(t, BillSplitShareStatusReleased, share.Status)
}

func TestSetCryptoPaymentQuoteSubmitted(t *testing.T) {
	_, bill := setupVoidWithGuestsPaying(t)
	now := time.Now().UTC().Truncate(time.Second)
	quote, err := IssueCryptoPaymentQuote(quoteInput(bill, quoteTestWallet, 50_000_000, now))
	require.NoError(t, err)
	submittedAt := func() *time.Time {
		stored, err := GetCryptoPaymentQuote(quote.ID)
		require.NoError(t, err)
		return stored.SubmittedAt
	}

	require.NoError(t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, now))
	require.NoError(t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, now.Add(time.Minute)))
	require.True(t, submittedAt().Equal(now), "the first opening counts")
	require.NoError(t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, false, now))
	require.Nil(t, submittedAt())

	require.ErrorIs(t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, now.Add(time.Hour)), ErrCryptoQuoteUnavailable)
	other := createBillSplitBill(t, &DB{conn: db}, "other-bill", 5000)
	require.ErrorIs(t, SetCryptoPaymentQuoteSubmitted(quote.ID, other.ID, true, now), ErrCryptoQuoteUnavailable)
	require.NoError(t, db.Model(bill).Update("status", BillStatusVoided).Error)
	require.ErrorIs(t, SetCryptoPaymentQuoteSubmitted(quote.ID, bill.ID, true, now), ErrBillNotPayable)
	require.Nil(t, submittedAt())
}

func TestIssueCryptoPaymentQuoteChecksTheBill(t *testing.T) {
	_, bill := setupVoidWithGuestsPaying(t)
	in := quoteInput(bill, quoteTestWallet, 50_000_000, time.Now())
	in.AmountCents = 5000
	require.NoError(t, db.Model(bill).Update("total_amount", 4000).Error)
	_, err := IssueCryptoPaymentQuote(in)
	require.ErrorIs(t, err, ErrPaymentExceedsRemaining)
	for _, status := range []BillStatus{BillStatusPaid, BillStatusClosed, BillStatusVoided} {
		require.NoError(t, db.Model(bill).Update("status", status).Error)
		_, err := IssueCryptoPaymentQuote(quoteInput(bill, quoteTestWallet, 40_000_000, time.Now()))
		require.ErrorIs(t, err, ErrBillNotPayable, status)
	}
	var quotes int64
	require.NoError(t, db.Model(&CryptoPaymentQuote{}).Count(&quotes).Error)
	require.Zero(t, quotes)
}

// A void looks for quotes and then ends the bill. A guest asking for one in
// between waits for the void and is refused.
func TestCryptoQuoteWaitsForAVoid_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Postgres")
	}
	gdb := startGenesisPostgres(t).DB
	prev := db
	SetTestDB(gdb)
	t.Cleanup(func() { SetTestDB(prev) })
	bill := &Bill{BusinessID: seedGenesisBusiness(t, gdb, "quote-void"), BillNumber: "QV-1", Status: BillStatusOpen, Items: "[]", TotalAmount: 5000}
	require.NoError(t, gdb.Create(bill).Error)

	asked := make(chan error, 1)
	require.NoError(t, gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT id FROM bills WHERE id = ? FOR UPDATE", bill.ID).Error; err != nil {
			return err
		}
		go func() {
			_, err := IssueCryptoPaymentQuote(quoteInput(bill, quoteTestWallet, 50_000_000, time.Now()))
			asked <- err
		}()
		select {
		case err := <-asked:
			t.Errorf("the quote did not wait for the bill: %v", err)
		case <-time.After(500 * time.Millisecond):
		}
		return tx.Exec("UPDATE bills SET status = 'voided' WHERE id = ?", bill.ID).Error
	}))
	require.ErrorIs(t, <-asked, ErrBillNotPayable)
}

// passMinutes moves everything written about a bill's quotes back in time.
func passMinutes(t *testing.T, billID uint, minutes int) {
	t.Helper()
	back := func(at time.Time) time.Time { return at.Add(-time.Duration(minutes) * time.Minute).UTC() }
	var quotes []CryptoPaymentQuote
	require.NoError(t, db.Where("bill_id = ?", billID).Find(&quotes).Error)
	for _, quote := range quotes {
		changes := map[string]any{"issued_at": back(quote.IssuedAt), "expires_at": back(quote.ExpiresAt)}
		if quote.SubmittedAt != nil {
			changes["submitted_at"] = back(*quote.SubmittedAt)
		}
		require.NoError(t, db.Model(&CryptoPaymentQuote{}).Where("id = ?", quote.ID).Updates(changes).Error)
	}
	var events []BillHistoryEvent
	require.NoError(t, db.Where("bill_id = ?", billID).Find(&events).Error)
	for _, event := range events {
		require.NoError(t, db.Model(&BillHistoryEvent{}).Where("id = ?", event.ID).Update("created_at", back(event.CreatedAt)).Error)
	}
}

// A guest who opens the wallet for one USDC quote after another must not keep
// the bill from staff for good.
func TestVoidBillGoesThroughHoweverOftenAGuestAsksForAQuote(t *testing.T) {
	_, bill := setupVoidWithGuestsPaying(t)
	ask := func() (*CryptoPaymentQuote, error) {
		return IssueCryptoPaymentQuote(quoteInput(bill, "0x1111111111111111111111111111111111111111", 20_000_000, time.Now()))
	}
	opened, err := ask()
	require.NoError(t, err)
	waiting, err := ask()
	require.NoError(t, err)
	require.NoError(t, SetCryptoPaymentQuoteSubmitted(opened.ID, bill.ID, true, time.Now()))

	refusals := 0
	for minute := 0; ; minute += 4 {
		require.Less(t, minute, 45, "staff never get the bill")
		_, err := VoidBill(bill.ID, "staff:1", "guest left")
		if err == nil {
			break
		}
		require.ErrorIs(t, err, ErrBillVoidPaymentOnItsWay)
		refusals++

		// The guest keeps asking. The transfer that may be under way is the only
		// thing left to wait for.
		_, err = ask()
		require.ErrorIs(t, err, ErrCryptoQuotesPaused)
		require.ErrorIs(t, SetCryptoPaymentQuoteSubmitted(waiting.ID, bill.ID, true, time.Now()), ErrCryptoQuotesPaused)
		passMinutes(t, bill.ID, 4)
	}
	require.Equal(t, 8, refusals, "a transfer for the first quote may arrive for 32 minutes")

	var pauses []BillHistoryEvent
	require.NoError(t, db.Where("bill_id = ? AND event_type = ?", bill.ID, BillHistoryEventCryptoPaused).Find(&pauses).Error)
	require.Len(t, pauses, 1)
	require.Equal(t, "staff:1", pauses[0].Actor)
}

func TestCryptoQuotePauseEndsByItself(t *testing.T) {
	_, bill := setupVoidWithGuestsPaying(t)
	ask := func() error {
		_, err := IssueCryptoPaymentQuote(quoteInput(bill, "0x1111111111111111111111111111111111111111", 20_000_000, time.Now()))
		return err
	}
	require.NoError(t, ask())
	_, err := VoidBill(bill.ID, "staff:1", "guest left")
	require.ErrorIs(t, err, ErrBillVoidPaymentOnItsWay)
	passMinutes(t, bill.ID, 44)
	require.ErrorIs(t, ask(), ErrCryptoQuotesPaused)
	passMinutes(t, bill.ID, 2)
	require.NoError(t, ask())
}

func TestRefusedMergePausesQuotesOfTheCheckThatGoesAway(t *testing.T) {
	var source, target *Bill
	_, _, err := mergeTwoSeatedTables(t, func(src, tgt *Bill) {
		source, target = src, tgt
		insertCryptoQuote(t, src, time.Now())
	})
	require.ErrorIs(t, err, ErrFloorMergePaymentOnItsWay)
	_, err = IssueCryptoPaymentQuote(quoteInput(source, "0x1111111111111111111111111111111111111111", 20_000_000, time.Now()))
	require.ErrorIs(t, err, ErrCryptoQuotesPaused)
	_, err = IssueCryptoPaymentQuote(quoteInput(target, "0x1111111111111111111111111111111111111111", 20_000_000, time.Now()))
	require.NoError(t, err)
}
